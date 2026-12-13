package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"DubMan/internal/download"
	"DubMan/internal/engine"
	"DubMan/internal/jobs"
	"DubMan/internal/media"
	"DubMan/internal/model"
	"DubMan/internal/transcribe"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// asrModelAvailable 报告自动识别模型是否已经下载完成。
func (a *app) asrModelAvailable() bool {
	id := a.asrModelID.Peek()
	return id != "" && a.modelIsAvailable(id)
}

// asrModelAvailableGet 同 asrModelAvailable，但用被追踪的读取，
// 供渲染条件（ui.Show / 文案函数）使用——信号变化才会重算界面。
func (a *app) asrModelAvailableGet() bool {
	id := a.asrModelID.Get()
	return id != "" && a.modelIsAvailable(id)
}

// recognizeHeaderButton 是面板标题栏里的紧凑识别入口。
func (a *app) recognizeHeaderButton() ui.Element {
	return ui.Button("").
		Label("自动识别").
		OnClick(a.recognizeLines).
		Tooltip("从视频音轨转写台词、时间戳与说话人").
		Style(
			s.PaddingX(8), s.PaddingY(4), s.Radius(7), s.Gap(5),
			s.FontSize(fsMicro), s.FontWeight(s.Medium), s.NoShrink(true),
			s.Background(accentSoft), s.BorderWidth(0), s.TextColor(accentInk),
		).
		Children(func() {
			ui.Icon(icoSpark).Style(s.Width(12), s.Height(12), s.TextColor(accentInk))
			ui.Text("自动识别").Style(s.NoWrap(true))
		})
}

// fullAnalysisRunning 报告「自动分析」是否正在执行（原声分析或识别任一）。
func (a *app) fullAnalysisRunning() bool {
	return a.audioAnalysisWorking.Get() || a.recognizing.Get()
}

// fullAnalysisStage 返回当前阶段文案：分析原声 → 识别台词，供按钮和
// 旁边的小字显示。空闲时返回空。
func (a *app) fullAnalysisStage() string {
	if a.audioAnalysisWorking.Get() {
		if stage := a.audioAnalysisStage.Get(); stage != "" {
			return stage
		}
		return "正在分析原声…"
	}
	if a.recognizing.Get() {
		if stage := a.recognizeStage.Get(); stage != "" {
			return stage
		}
		return "正在识别台词…"
	}
	return ""
}

// autoAnalyzeButton 是标题栏唯一的分析入口：点击重新分析所有需要
// 分析/识别的内容（原声分析 → 识别台词）。执行中显示阶段并禁用。
func (a *app) autoAnalyzeButton() ui.Element {
	return ui.Button("").
		Tooltip("重新分析原声并识别台词；已识别的台词会被替换，已绑定的声音尽量保留").
		Disabled(a.fullAnalysisRunning).
		Style(
			s.PaddingX(8), s.PaddingY(4), s.Radius(7), s.Gap(5),
			s.FontSize(fsMicro), s.FontWeight(s.Medium), s.NoShrink(true),
			s.Background(accentSoft), s.BorderWidth(0), s.TextColor(accentInk),
		).
		Children(func() {
			ui.Show(func() bool { return !a.fullAnalysisRunning() }, func() {
				ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
					ui.Icon(icoSpark).Style(s.Width(12), s.Height(12), s.TextColor(accentInk))
					ui.Text("自动分析").Style(s.NoWrap(true))
				})
			}, func() {
				ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
					ui.Text(func() string { return a.fullAnalysisStage() }).Style(s.NoWrap(true), s.TextColor(accentInk))
				})
			})
		}).
		OnClick(func() { a.runFullAnalysis() })
}

// runFullAnalysis 串联全部分析步骤：原声分析完成后自动开始识别台词。
// 已在执行时直接打开识别弹窗（展示进度/取消），不重复提交。
func (a *app) runFullAnalysis() {
	if a.fullAnalysisRunning() {
		if a.recognizing.Peek() {
			a.recognizeOpen.Set(true)
		}
		return
	}
	cur := a.currentPeek()
	// 原声分析需要探测完成的音轨；没有就跳过直接识别。
	if cur.MediaProbeStatus == "ready" && len(cur.Timebase.AudioAssetIDs) > 0 {
		a.analyzeSourceAudio(true)
		return
	}
	a.recognizeLines()
}

// recognizeActionButton 是台词面板里的自动识别入口。
func (a *app) recognizeActionButton() ui.Element {
	return ui.Button("").
		Label("自动识别台词").
		OnClick(a.recognizeLines).
		Style(
			s.PaddingX(9), s.PaddingY(5), s.Radius(7), s.Gap(5),
			s.FontSize(fsMicro), s.FontWeight(s.Medium), s.NoShrink(true),
			s.Background(accentSoft), s.BorderWidth(0), s.TextColor(accentInk),
		).
		Children(func() {
			ui.Icon(icoSpark).Style(s.Width(12), s.Height(12), s.TextColor(accentInk))
			ui.Text("自动识别台词").Style(s.NoWrap(true))
		})
}

// asrModel 返回当前选中的自动识别模型。
func (a *app) asrModel() (download.Model, bool) {
	id := a.asrModelID.Peek()
	for _, model := range download.ModelsByTask("asr") {
		if model.ID == id {
			return model, true
		}
	}
	return download.Model{}, false
}

// asrModelLabel 返回识别模型的展示名，供对话框文案使用。
func (a *app) asrModelLabel() string {
	if model, ok := a.asrModel(); ok {
		return model.Name
	}
	return "语音识别模型"
}

// syncASRModel 把当前识别模型注册进引擎。文件不存在时 buildConfig 会跳过它。
func (a *app) syncASRModel() {
	if a.engine == nil {
		return
	}
	id := a.asrModelID.Peek()
	if id == "" {
		return
	}
	path := a.asrModelPath.Peek()
	if path == "" && a.downloader != nil {
		path = a.downloader.Path(id)
		a.asrModelPath.Set(path)
	}
	if path == "" {
		return
	}
	if family, ok := download.ModelFamily(id); ok {
		a.engine.SetTranscribeModel(path, family)
	}
}

// selectASRModel 选中自动识别模型；它不影响转语音模型与改音色模型。
func (a *app) selectASRModel(id string) {
	a.asrModelID.Set(id)
	if a.downloader != nil {
		a.asrModelPath.Set(a.downloader.Path(id))
	}
	a.syncASRModel()
	if a.store != nil {
		_ = a.store.SetSetting("asr_model_id", id)
	}
}

// recognizeLines 是「自动识别台词」入口：模型缺失或已有台词时先打开确认框，
// 没有冲突就直接开始识别。
func (a *app) recognizeLines() {
	if a.currentPeek().VideoPath == "" {
		ui.Current().Toast("当前项目没有可识别的视频")
		return
	}
	if a.recognizing.Peek() {
		a.recognizeOpen.Set(true)
		return
	}
	cur := a.currentPeek()
	if !a.asrModelAvailable() || len(cur.Lines) > 0 || len(cur.Speakers) > 0 {
		a.recognizeError.Set("")
		a.recognizeStage.Set("")
		a.recognizeOpen.Set(true)
		return
	}
	a.startRecognition()
}

// confirmRecognition 处理对话框主按钮：缺模型时先下载，下载完成自动开始识别。
func (a *app) confirmRecognition() {
	if a.recognizing.Peek() {
		return
	}
	if !a.asrModelAvailable() {
		if a.modelProgress.Peek() != "" {
			return
		}
		id := a.asrModelID.Peek()
		if id == "" {
			a.recognizeError.Set("模型清单里没有可用的自动识别模型")
			return
		}
		a.recognizeAfterDownload = true
		a.recognizeError.Set("")
		a.downloadModelFor(id)
		return
	}
	a.startRecognition()
}

// startRecognition 提取视频音轨并调用本地引擎转写。
func (a *app) startRecognition() {
	if a.recognizing.Peek() {
		return
	}
	cur := a.currentPeek()
	if cur.VideoPath == "" {
		ui.Current().Toast("当前项目没有可识别的视频")
		return
	}
	if a.generating.Peek() || a.ttsWorking.Peek() || a.dubStage.Peek() != "" {
		a.recognizeError.Set("正在生成语音，请等当前任务结束后再识别")
		a.recognizeOpen.Set(true)
		return
	}
	if a.media == nil || a.engine == nil {
		a.recognizeError.Set("语音引擎尚未初始化")
		a.recognizeOpen.Set(true)
		return
	}
	if !a.asrModelAvailable() {
		a.recognizeError.Set("")
		a.recognizeOpen.Set(true)
		return
	}

	a.syncASRModel()
	a.recognizeOpen.Set(true)
	a.recognizeError.Set("")
	a.recognizeStage.Set("正在提取音轨…")
	a.recognizing.Set(true)
	ctx, cancel := context.WithCancel(context.Background())
	a.recognizeCancel = cancel
	a.recognizeJob++
	job := a.recognizeJob
	c := ui.Current()
	projectID, videoPath, duration := cur.ID, cur.VideoPath, cur.Duration
	audioStreamIndex, audioOffsetNS, hasAudioAsset := recognitionAudioSource(cur, a.recognizeAudioAssetID.Peek())

	go func() {
		tempDir, err := a.tempDir("asr")
		if err != nil {
			a.postRecognitionError(c, job, err)
			return
		}
		defer os.RemoveAll(tempDir)
		wav := filepath.Join(tempDir, "audio.wav")
		if hasAudioAsset {
			if _, err := media.ExtractAudioStream(ctx, media.ResolveFFmpegPath(), videoPath, audioStreamIndex, wav, 16000); err != nil {
				a.postRecognitionError(c, job, fmt.Errorf("提取指定原声音轨失败：%w", err))
				return
			}
		} else {
			if _, err := a.media.ExtractAudio(videoPath, wav, 16000); err != nil {
				a.postRecognitionError(c, job, fmt.Errorf("提取音轨失败：%w", err))
				return
			}
		}
		if ctx.Err() != nil {
			a.postRecognitionCancelled(c, job)
			return
		}
		c.Post(func() {
			if a.recognizeJob == job {
				a.recognizeStage.Set("正在识别台词与说话人…")
			}
		})
		tr, err := a.transcribeTask(ctx, engine.Transcription{AudioPath: wav}, "", jobs.PriorityBackground)
		if ctx.Err() != nil {
			a.postRecognitionCancelled(c, job)
			return
		}
		if err != nil {
			a.postRecognitionError(c, job, fmt.Errorf("自动识别失败：%w", err))
			return
		}
		segments, turns := engineSegments(tr), engineTurns(tr)
		if hasAudioAsset && audioOffsetNS != 0 {
			offset := model.NStoSeconds(audioOffsetNS)
			for i := range segments {
				segments[i].Start += offset
				segments[i].End += offset
			}
			for i := range turns {
				turns[i].Start += offset
				turns[i].End += offset
			}
		}
		result := transcribe.Build(segments, turns, tr.Text, duration)
		if len(result.Lines) == 0 {
			a.postRecognitionError(c, job, errors.New("没有识别到台词；视频里可能没有人声"))
			return
		}
		c.Post(func() {
			if a.recognizeJob != job {
				return
			}
			a.applyRecognition(projectID, result)
			a.recognizing.Set(false)
			a.recognizeCancel = nil
			a.recognizeStage.Set("")
			a.recognizeError.Set("")
			a.recognizeOpen.Set(false)
			ui.Current().Toast(fmt.Sprintf("已识别 %d 句台词、%d 位说话人", len(result.Lines), len(result.Speakers)))
		})
	}()
}

// recognitionAudioSource selects the audio stream for recognition:
// explicitly chosen asset first, then the default stream, then the first.
// The returned offset maps decoded sample zero to project time zero.
func recognitionAudioSource(p project, chosenAssetID string) (streamIndex int, offsetNS int64, ok bool) {
	if chosenAssetID != "" {
		if asset, found := p.AssetByID(chosenAssetID); found && asset.Type == model.AssetAudio {
			return asset.Stream.Index, asset.Stream.StartTimeNS - p.Timebase.OriginNS, true
		}
	}
	var first *model.Asset
	for _, id := range p.Timebase.AudioAssetIDs {
		asset, found := p.AssetByID(id)
		if !found || asset.Type != model.AssetAudio {
			continue
		}
		if first == nil {
			copy := asset
			first = &copy
		}
		if asset.Stream.Default {
			return asset.Stream.Index, asset.Stream.StartTimeNS - p.Timebase.OriginNS, true
		}
	}
	if first != nil {
		return first.Stream.Index, first.Stream.StartTimeNS - p.Timebase.OriginNS, true
	}
	return -1, 0, false
}

func engineSegments(tr engine.Transcript) []transcribe.Segment {
	out := make([]transcribe.Segment, 0, len(tr.Segments))
	for _, seg := range tr.Segments {
		out = append(out, transcribe.Segment{Start: seg.Start, End: seg.End, Text: seg.Text, Confidence: seg.Confidence})
	}
	return out
}

func engineTurns(tr engine.Transcript) []transcribe.Turn {
	out := make([]transcribe.Turn, 0, len(tr.Turns))
	for _, turn := range tr.Turns {
		out = append(out, transcribe.Turn{
			Start: turn.Start, End: turn.End, SpeakerID: turn.SpeakerID, Text: turn.Text, Confidence: turn.Confidence,
		})
	}
	return out
}

// applyRecognition 用识别结果替换项目的台词与角色。已有角色按顺序保留，
// 这样重新识别时之前绑定的声音不会全部丢失。
func (a *app) applyRecognition(projectID string, result transcribe.Result) {
	list := append([]project(nil), a.projects.Peek()...)
	for i := range list {
		if list[i].ID != projectID {
			continue
		}
		p := &list[i]
		usedIDs := map[string]bool{}
		for _, sp := range p.Speakers {
			usedIDs[sp.ID] = true
		}
		nextID := 1
		speakers := make([]speaker, len(result.Speakers))
		for idx := range result.Speakers {
			if idx < len(p.Speakers) {
				speakers[idx] = p.Speakers[idx]
				continue
			}
			for usedIDs[fmt.Sprintf("s%d", nextID)] {
				nextID++
			}
			id := fmt.Sprintf("s%d", nextID)
			usedIDs[id] = true
			nextID++
			speakers[idx] = speaker{
				ID:    id,
				Name:  fmt.Sprintf("说话人%d", idx+1),
				Color: idx % len(speakerColors),
			}
		}
		p.Speakers = speakers
		// 识别会整体替换台词：旧台词的配音文件全部作废，目录一并清掉。
		_ = os.RemoveAll(filepath.Join(a.userData, "takes", p.ID))
		lines := make([]line, 0, len(result.Lines))
		for _, got := range result.Lines {
			if got.Speaker < 0 || got.Speaker >= len(speakers) {
				continue
			}
			lines = append(lines, line{
				ID:         len(lines) + 1,
				SpeakerID:  speakers[got.Speaker].ID,
				Text:       got.Text,
				Start:      got.Start,
				End:        got.End,
				Status:     takePending,
				Confidence: got.Confidence,
				Overlapped: got.Overlapped,
			})
		}
		p.Lines = lines
		break
	}
	a.projects.Set(list)
	a.persist()
	a.scriptRole.Set("all")
	a.selSpeaker.Set("")
	a.selLine.Set(0)
	a.nowLine.Set(0)
	if a.scriptScroll != nil {
		a.scriptScroll.ScrollTo(0, 0)
	}
}

func (a *app) postRecognitionError(c *ui.Context, job int, err error) {
	c.Post(func() {
		if a.recognizeJob != job {
			return
		}
		a.recognizing.Set(false)
		a.recognizeCancel = nil
		a.recognizeStage.Set("")
		a.recognizeError.Set(err.Error())
		a.recognizeOpen.Set(true)
	})
}

func (a *app) postRecognitionCancelled(c *ui.Context, job int) {
	c.Post(func() {
		if a.recognizeJob != job {
			return
		}
		a.recognizing.Set(false)
		a.recognizeCancel = nil
		a.recognizeStage.Set("")
	})
}

// cancelRecognition 取消提取/识别；后台 goroutine 的迟到结果会因 job 变化被丢弃。
func (a *app) cancelRecognition() {
	if !a.recognizing.Peek() {
		return
	}
	a.recognizeJob++
	if a.recognizeCancel != nil {
		a.recognizeCancel()
		a.recognizeCancel = nil
	}
	a.recognizing.Set(false)
	a.recognizeStage.Set("")
}

// closeRecognitionDialog 关闭弹窗并取消正在进行的识别；模型下载继续，
// 避免用户刚点下载就被一次误关打断。
func (a *app) closeRecognitionDialog() {
	a.recognizeAfterDownload = false
	if a.recognizing.Peek() {
		a.cancelRecognition()
	}
	a.recognizeError.Set("")
	a.recognizeStage.Set("")
	a.recognizeOpen.Set(false)
}

func (a *app) recognitionDownloading() bool {
	id := a.asrModelID.Peek()
	return id != "" && a.modelProgress.Peek() != "" && a.downloadModelID.Peek() == id
}

// recognitionDownloadingGet 同 recognitionDownloading，但用被追踪的读取，
// 供渲染条件使用：下载开始/结束时弹窗内容才会切换。
func (a *app) recognitionDownloadingGet() bool {
	id := a.asrModelID.Get()
	return id != "" && a.modelProgress.Get() != "" && a.downloadModelID.Get() == id
}
