package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"DubMan/internal/download"
	"DubMan/internal/engine"
	"DubMan/internal/jobs"
	"DubMan/internal/media"
	"DubMan/internal/model"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// dubSegmentSeconds 是换声切段的目标时长；也是单段重试的粒度。
const dubSegmentSeconds = 30.0

// dubInvalidStates 换声段复用台词的 pending/working/ready/failed 状态。

// defaultDubModel 返回默认改音色模型：优先已下载的，其次清单里第一个 vc 模型。
func defaultDubModel(installed []string) string {
	for _, model := range download.ModelsByTask("vc") {
		for _, id := range installed {
			if id == model.ID {
				return model.ID
			}
		}
	}
	if vcs := download.ModelsByTask("vc"); len(vcs) > 0 {
		return vcs[0].ID
	}
	return ""
}

// dubModelAvailable 报告当前改音色模型是否已下载。
func (a *app) dubModelAvailable() bool {
	return a.modelIsAvailable(a.dubModelID.Get())
}

// syncDubModel 把当前改音色模型注册进引擎；文件不存在时不注册。
func (a *app) syncDubModel() {
	if a.engine == nil {
		return
	}
	id := a.dubModelID.Peek()
	if id == "" {
		return
	}
	path := a.downloader.Path(id)
	if family, ok := download.ModelFamily(id); ok {
		a.engine.SetConversionModel(path, family, "DubMan")
	}
}

// currentDub 返回当前改音色任务（可为 nil）。
func (a *app) currentDub() *model.Dub { return a.dub.Get() }

// updateDub 修改当前任务并持久化；没有任务时不做任何事。
// 注意发布副本：原地改结构体再 Set 同一个指针不会触发界面刷新；
// Segments 也要深拷贝——后台 goroutine 持有旧快照在读同一个数组。
func (a *app) updateDub(fn func(*model.Dub)) {
	dub := a.dub.Peek()
	if dub == nil {
		return
	}
	clone := *dub
	clone.Segments = append([]model.DubSegment(nil), dub.Segments...)
	fn(&clone)
	clone.Updated = "刚刚"
	a.dub.Set(&clone)
	a.persistDub(&clone)
}

func (a *app) persistDub(dub *model.Dub) {
	if a.store == nil || dub == nil {
		return
	}
	if err := a.store.SaveDubs([]model.Dub{*dub}); err != nil {
		a.engineError.Set("保存改音色任务失败：" + err.Error())
	}
}

// chooseDubVideo 选一个视频并创建新的改音色任务；旧任务的换声文件一并清掉。
func (a *app) chooseDubVideo() {
	c := ui.Current()
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title:       "选择视频",
			ButtonLabel: "选择",
			Filters: []mygo.FileFilter{{
				Name:       "视频",
				Extensions: []string{"mp4", "mov", "m4v"},
				MIMETypes:  []string{"video/*"},
			}},
		})
		if err != nil {
			c.Post(func() { c.Toast("选择视频失败：" + err.Error()) })
			return
		}
		if len(paths) == 0 {
			return
		}
		c.Post(func() { a.setupDub(paths[0]) })
	}()
}

func (a *app) setupDub(path string) {
	if a.media == nil {
		ui.Current().Toast("音频处理服务未初始化")
		return
	}
	duration, err := a.media.Duration(path)
	if err != nil {
		ui.Current().Toast("无法读取视频时长：" + err.Error())
		return
	}
	seconds := duration.Seconds()
	if seconds <= 0 {
		ui.Current().Toast("这个视频没有可用的时长信息")
		return
	}
	if !media.IsSupported(path) {
		ui.Current().Toast("暂不支持该视频格式，请用 MP4 或 MOV")
		return
	}
	if old := a.dub.Peek(); old != nil && old.ID != "" {
		// 旧任务可能有正在播放的段/整轨：先停掉所有播放器再删文件。
		a.stopDubPlayer()
		a.closeAudioPlayer()
		_ = os.RemoveAll(filepath.Join(a.dubDir(), old.ID))
	}
	voiceID := a.dubVoiceID.Peek()
	if v, ok := findVoiceIn(a.voices.Peek(), voiceID); !ok || v.SamplePath == "" {
		voiceID = ""
	}
	dub := model.Dub{
		ID:        fmt.Sprintf("d%d", time.Now().UnixNano()),
		Video:     filepath.Base(path),
		VideoPath: path,
		Duration:  seconds,
		VoiceID:   voiceID,
		ModelID:   a.dubModelID.Peek(),
		Updated:   "刚刚",
	}
	a.dub.Set(&dub)
	a.persistDub(&dub)
	a.clearDubError()
}

// dubDir 是换声工作文件的根目录（与模型一样放在共用数据目录）。
func (a *app) dubDir() string {
	return filepath.Join(a.userData, "dubs")
}

// clearDubError 清掉错误状态。
func (a *app) clearDubError() {
	a.dubError.Set("")
	a.dubErrorIndex = 0
}

// watchDub 声音库变化时补默认声音；声音改变时作废旧结果。
func (a *app) watchDub() {
	ui.Watch(func() string {
		vs := a.voices.Get()
		if len(vs) == 0 {
			return ""
		}
		return fmt.Sprintf("%d:%s", len(vs), vs[0].ID)
	}, func(_, _ string) {
		if a.dubVoiceID.Peek() == "" {
			if vs := a.voices.Peek(); len(vs) > 0 {
				a.dubVoiceID.Set(vs[0].ID)
			}
		}
	})
	// 换声音意味着所有段都要重来：结果不再对应新声音。
	ui.Watch(func() string { return a.dubVoiceID.Get() }, func(_, prev string) {
		if prev == "" {
			return
		}
		dub := a.dub.Peek()
		if dub == nil || a.dubWorking.Peek() {
			return
		}
		for i := range dub.Segments {
			if dub.Segments[i].Status != takePending {
				a.removeSegmentFile(dub.Segments[i].TakePath)
				dub.Segments[i].Status, dub.Segments[i].TakePath, dub.Segments[i].TakeDuration, dub.Segments[i].TakeError = takePending, "", 0, ""
			}
		}
		if dub.TrackPath != "" {
			a.removeSegmentFile(dub.TrackPath)
			dub.TrackPath = ""
		}
		a.clearDubError()
		clone := *dub
		clone.VoiceID = a.dubVoiceID.Peek()
		a.dub.Set(&clone)
		a.persistDub(&clone)
	})
}

func (a *app) removeSegmentFile(path string) {
	if path == "" {
		return
	}
	_ = os.Remove(path)
}

// startDub 换声主流程：切段 → 逐段转换 → 拼回整轨。
func (a *app) startDub() {
	if a.dubWorking.Peek() {
		return
	}
	// 未接入源分离时必须先显式确认会丢背景（方案 §8.1）。
	if reason := a.dubBlockReason(); reason != "" {
		ui.Current().Toast(reason)
		return
	}
	retryOnly := a.dubRetryOnly
	a.dubRetryOnly = 0
	dub := a.dub.Peek()
	if dub == nil || dub.VideoPath == "" {
		ui.Current().Toast("请先选择视频")
		return
	}
	v, ok := findVoiceIn(a.voices.Peek(), a.dubVoiceID.Peek())
	if !ok || v.SamplePath == "" {
		ui.Current().Toast("请先在声音库克隆一个声音")
		return
	}
	modelID := a.dubModelID.Peek()
	if modelID == "" || !a.modelIsAvailable(modelID) {
		ui.Current().Toast("请先下载改音色模型")
		return
	}
	family, ok := download.ModelFamily(modelID)
	if !ok {
		ui.Current().Toast("改音色模型无效，请重新选择")
		return
	}
	if a.engine == nil {
		ui.Current().Toast("语音引擎尚未初始化")
		return
	}
	a.syncDubModel()
	a.stopTTSSample()
	a.clearDubError()
	a.dubWorking.Set(true)
	a.dubJob++
	job := a.dubJob
	ctx, cancel := context.WithCancel(context.Background())
	a.dubCancel = cancel

	refPath := v.SamplePath
	dubID := dub.ID
	dir := filepath.Join(a.dubDir(), dubID)
	c := ui.Current()

	go func() {
		// 1) 还没有段就先切段。
		snapshot := *dub
		// 深拷贝段列表：UI 线程的 updateDub 会写自己的副本，
		// 这里只读快照，两边不能共享底层数组。
		snapshot.Segments = append([]model.DubSegment(nil), dub.Segments...)
		if len(dub.Segments) == 0 {
			c.Post(func() {
				a.dubStage.Set("splitting")
				a.dubProgress.Set("正在读取视频音轨…")
				a.dubRatio.Set(0)
			})
			segments, err := a.media.SplitTrack(dub.VideoPath, dir, dubSegmentSeconds, func(done, total float64) {
				c.Post(func() {
					a.dubProgress.Set(fmt.Sprintf("正在切段 %.0f / %.0f 秒", done, total))
					if total > 0 {
						a.dubRatio.Set(done / total * 0.05)
					}
				})
			})
			if err != nil {
				c.Post(func() { a.finishDub(job, fmt.Errorf("读取音轨失败：%w", err)) })
				return
			}
			if len(segments) == 0 {
				c.Post(func() { a.finishDub(job, errors.New("这个视频没有可处理的音轨")) })
				return
			}
			snapshot.Segments = make([]model.DubSegment, len(segments))
			for i, seg := range segments {
				snapshot.Segments[i] = model.DubSegment{
					ID: i + 1, Start: seg.Start, End: seg.End, Status: takePending,
				}
			}
			snapshot.ModelID = modelID
			c.Post(func() {
				a.dub.Set(&snapshot)
				a.persistDub(&snapshot)
			})
		}

		// 2) 逐段转换；已完成的段跳过（重试场景）。
		// 拼接时要把之前已完成段的音轨一起带上，否则重试后整轨会缺段。
		total := 0
		doneCount := 0
		var convParts []media.TrackPart
		for _, seg := range snapshot.Segments {
			if seg.Status == takeReady && seg.TakePath != "" {
				convParts = append(convParts, media.TrackPart{Start: seg.Start, Path: seg.TakePath})
			}
			if retryOnly != 0 && seg.ID != retryOnly {
				continue
			}
			total++
			if seg.Status == takeReady {
				doneCount++
			}
		}
		var firstErr error
		for _, seg := range snapshot.Segments {
			if retryOnly != 0 && seg.ID != retryOnly {
				continue
			}
			if seg.Status == takeReady {
				continue
			}
			if err := ctx.Err(); err != nil {
				c.Post(func() { a.finishDub(job, nil) })
				return
			}
			index, segID := seg.ID, seg.ID
			c.Post(func() {
				a.dubStage.Set("converting")
				a.dubErrorIndex = 0
				a.updateDub(func(d *model.Dub) {
					for i := range d.Segments {
						if d.Segments[i].ID == segID {
							d.Segments[i].Status = takeWorking
							d.Segments[i].TakeError = ""
						}
					}
				})
				a.dubProgress.Set(fmt.Sprintf("正在换声第 %d / %d 段", index, total))
				a.dubRatio.Set(0.05 + 0.85*float64(doneCount)/float64(total))
			})
			convPath := filepath.Join(dir, fmt.Sprintf("conv-%03d.wav", seg.ID))
			data, err := a.convertTask(ctx, engine.Conversion{
				AudioPath:     segPathOf(dir, seg.ID),
				ReferencePath: refPath,
				ModelFamily:   family,
			}, taskKey(a.openID.Peek(), "vc", seg.ID), jobs.PriorityBatch)
			if ctx.Err() != nil {
				c.Post(func() { a.finishDub(job, nil) })
				return
			}
			if err == nil {
				err = writeSegmentFile(convPath, data)
			}
			if err != nil {
				_ = os.Remove(convPath)
				if firstErr == nil {
					firstErr = fmt.Errorf("第 %d 段换声失败：%w", seg.ID, err)
				}
				// doneCount 只在 goroutine 里累加；进度随发布闭包带上快照值。
				doneCount++
				done := doneCount
				c.Post(func() {
					a.dubErrorIndex = segID
					a.updateDub(func(d *model.Dub) {
						for i := range d.Segments {
							if d.Segments[i].ID == segID {
								d.Segments[i].Status = takeFailed
								d.Segments[i].TakeError = err.Error()
							}
						}
					})
					a.dubProgress.Set(fmt.Sprintf("已换声 %d / %d 段", done, total))
					a.dubRatio.Set(0.05 + 0.85*float64(done)/float64(total))
				})
				continue
			}
			doneCount++
			convParts = append(convParts, media.TrackPart{Start: seg.Start, Path: convPath})
			done := doneCount
			c.Post(func() {
				a.updateDub(func(d *model.Dub) {
					for i := range d.Segments {
						if d.Segments[i].ID == segID {
							d.Segments[i].Status = takeReady
							d.Segments[i].TakePath = convPath
							d.Segments[i].TakeError = ""
						}
					}
				})
				a.dubProgress.Set(fmt.Sprintf("已换声 %d / %d 段", done, total))
				a.dubRatio.Set(0.05 + 0.85*float64(done)/float64(total))
			})
		}
		if firstErr != nil {
			c.Post(func() { a.finishDub(job, firstErr) })
			return
		}

		// 3) 全部完成：按原时间戳拼回整条音轨。
		c.Post(func() {
			a.dubStage.Set("assembling")
			a.dubProgress.Set("正在拼接换声后的音轨…")
			a.dubRatio.Set(0.92)
		})
		out := filepath.Join(dir, "track.wav")
		// 只用本地 snapshot：信号只能从 UI 线程读写。
		duration, _, err := a.media.AssembleTrack(out, snapshot.Duration, convParts, nil)
		if err != nil {
			c.Post(func() { a.finishDub(job, fmt.Errorf("拼接音轨失败：%w", err)) })
			return
		}
		c.Post(func() {
			a.updateDub(func(d *model.Dub) { d.TrackPath = out })
			a.finishDub(job, nil)
			a.dubProgress.Set(fmt.Sprintf("换声完成，整轨 %.1f 秒", duration.Seconds()))
			a.dubRatio.Set(1)
			a.dubStage.Set("")
			a.playAudio(out, "换声音轨")
			a.dubPlaying.Set(true)
		})
	}()
}

// segPathOf 返回切段时生成的切片路径（与 media.SplitTrack 的命名一致）。
func segPathOf(dir string, id int) string {
	return filepath.Join(dir, fmt.Sprintf("seg-%03d.wav", id-1))
}

func writeSegmentFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".partial"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// finishDub 收尾：清理运行状态并展示结果或错误。
func (a *app) finishDub(job int, runErr error) {
	if a.dubJob != job {
		return
	}
	a.dubCancel = nil
	a.dubWorking.Set(false)
	a.dubStage.Set("")
	if runErr != nil {
		a.dubError.Set(runErr.Error())
		a.engineState.Set("failed")
		a.engineError.Set(runErr.Error())
		ui.Current().Toast("换声失败：" + runErr.Error())
		return
	}
	a.engineState.Set("ready")
	a.engineError.Set("")
}

// cancelDub 取消换声：未完成段回到待换声。
func (a *app) cancelDub() {
	if a.dubCancel != nil {
		a.dubCancel()
		a.dubCancel = nil
	}
	a.dubJob++
	if a.dubWorking.Peek() {
		a.dubWorking.Set(false)
		a.dubStage.Set("")
		a.updateDub(func(d *model.Dub) {
			for i := range d.Segments {
				if d.Segments[i].Status == takeWorking {
					d.Segments[i].Status, d.Segments[i].TakeError = takePending, ""
				}
			}
		})
	}
}

// stemSeparationAvailable 探测引擎是否接入了人声/伴奏分离。
// 当前引擎只注册 TTS/VC/ASR 三个入口，没有分离接口；未来引擎实现
// SeparationAvailable() bool 后即可自动启用完整链路，无需改 UI。
func (a *app) stemSeparationAvailable() bool {
	if a.engine == nil {
		return false
	}
	if capable, ok := a.engine.(interface{ SeparationAvailable() bool }); ok {
		return capable.SeparationAvailable()
	}
	return false
}

// dubBlockReason 按优先级返回「开始换声」的禁用原因，空串表示可以开始。
func (a *app) dubBlockReason() string {
	if a.dub.Get() == nil {
		return "先选择一个视频"
	}
	if len(a.voices.Get()) == 0 {
		return "声音库是空的，先克隆一个音色"
	}
	v, ok := findVoiceIn(a.voices.Get(), a.dubVoiceID.Get())
	if !ok {
		return "从声音库选择一个音色"
	}
	if v.SamplePath == "" {
		return "所选声音缺少样本，请重新克隆后再生成"
	}
	if a.dubModelID.Get() == "" {
		return "还没有可选的改音色模型"
	}
	if !a.dubModelAvailable() {
		return "这个模型还没下载，去模型窗口下载后即可开始"
	}
	if !a.stemSeparationAvailable() && !a.dubStemAck.Get() {
		return "当前引擎未接入人声/伴奏分离：换声会替换整条音轨（含背景音乐），请先勾选知悉确认"
	}
	return ""
}

// retryDub 重试：从失败的段继续（已完成的段不重复转换）。
func (a *app) retryDub() { a.startDub() }

// retryDubSegment 只重试指定的一段；已完成的段保持不动。
func (a *app) retryDubSegment(id int) {
	if a.dubWorking.Peek() {
		return
	}
	dub := a.dub.Peek()
	if dub == nil {
		return
	}
	for i := range dub.Segments {
		if dub.Segments[i].ID == id {
			a.removeSegmentFile(dub.Segments[i].TakePath)
			a.updateDub(func(d *model.Dub) {
				for j := range d.Segments {
					if d.Segments[j].ID == id {
						d.Segments[j].Status = takePending
						d.Segments[j].TakePath = ""
						d.Segments[j].TakeDuration = 0
						d.Segments[j].TakeError = ""
					}
				}
			})
			break
		}
	}
	a.dubRetryOnly = id
	a.startDub()
}

// toggleDubTrack 播放/停止整条换声音轨。播放与结束状态都由统一控制器管理。
func (a *app) toggleDubTrack() {
	dub := a.dub.Peek()
	if dub == nil {
		return
	}
	if a.dubPlaying.Peek() {
		a.closeAudioPlayer()
		return
	}
	if dub.TrackPath == "" {
		return
	}
	a.playAudio(dub.TrackPath, "换声音轨")
	a.dubPlaying.Set(true)
}

// exportDubVideo 选导出位置并封装成片。
func (a *app) exportDubVideo() {
	dub := a.dub.Peek()
	if dub == nil || dub.TrackPath == "" || a.dubExporting.Peek() {
		return
	}
	name := strings.TrimSuffix(dub.Video, filepath.Ext(dub.Video)) + "_改音色.mp4"
	defaultPath := filepath.Join(expandHome(a.exportDir.Peek()), name)
	c := ui.Current()
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Title:       "导出成片",
			DefaultPath: defaultPath,
			Filters:     []mygo.FileFilter{{Name: "视频", Extensions: []string{"mp4"}}},
		})
		if err != nil || path == "" {
			return
		}
		c.Post(func() { a.exportDubTo(path, ui.Current().Post) })
	}()
}

// exportDubTo 把成片封装到指定位置；post 用来把进度与结果送回 UI 线程
// （正常路径是 ui.Current().Post，测试传同步执行）。
func (a *app) exportDubTo(path string, post func(func())) {
	dub := a.dub.Peek()
	if dub == nil {
		return
	}
	if a.muxer == nil {
		a.dubExportError.Set("封装工具未初始化")
		return
	}
	a.dubExporting.Set(true)
	a.dubExportError.Set("")
	a.dubExportRatio.Set(0)
	a.dubExportText.Set("准备封装…")
	a.dubExportJob++
	job := a.dubExportJob
	ctx, cancel := context.WithCancel(context.Background())
	a.dubExportCancel = cancel
	videoPath := dub.VideoPath
	trackPath := dub.TrackPath
	total := dub.Duration
	go func() {
		err := a.muxer.Mux(ctx, videoPath, trackPath, path, total, func(ratio float64) {
			post(func() {
				if a.dubExportJob != job {
					return
				}
				a.dubExportRatio.Set(ratio)
				a.dubExportText.Set(fmt.Sprintf("正在封装 %d%%", int(ratio*100)))
			})
		})
		post(func() {
			if a.dubExportJob != job {
				return
			}
			a.dubExportCancel = nil
			a.dubExporting.Set(false)
			if err != nil {
				if ctx.Err() != nil {
					a.dubExportText.Set("已取消封装")
					return
				}
				a.dubExportError.Set(err.Error())
				return
			}
			a.dubExportRatio.Set(1)
			a.dubExportText.Set("已导出：" + filepath.Base(path))
			a.updateDub(func(d *model.Dub) {
				d.Exported = true
				d.ExportPath = path
			})
		})
	}()
}

func (a *app) cancelDubExport() {
	if a.dubExportCancel != nil {
		a.dubExportCancel()
	}
}
