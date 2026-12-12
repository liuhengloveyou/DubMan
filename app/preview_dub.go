package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"DubMan/internal/model"
	"DubMan/internal/render"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"
)

// 多音轨：每次生成完成，都会把当时的配音合成一条新的音轨版本，保留下来。
// 播放视频时可以选「原声」或任何一条配音音轨；不需要的版本可以删除。

const audioTrackOriginal = "original"

type audioTrack struct {
	ID    string // original 或 model.AudioTrack.ID
	Name  string
	Model *model.AudioTrack
}

// audioTrackPillsGet 返回当前项目的配音音轨（不含原声——原声就是上面的台词行），
// 用被追踪的读取，供 ui.For 的数据源使用。
func (a *app) audioTrackPillsGet() []audioTrack {
	tracks := []audioTrack{}
	for i := range a.currentGet().AudioTracks {
		tracks = append(tracks, audioTrack{
			ID:    a.currentGet().AudioTracks[i].ID,
			Name:  a.currentGet().AudioTracks[i].Name,
			Model: &a.currentGet().AudioTracks[i],
		})
	}
	return tracks
}

// toggleAudioTrack 勾选/取消勾选一条配音音轨：再点一次已选中的就取消，回到原声。
// audioVersionTrackID 将新式逐句版本轨道和旧项目迁移的整轨映射回 AudioTrack.ID。
func audioVersionTrackID(p *project, trackID string) string {
	for _, at := range p.AudioTracks {
		if trackID == "track_version_"+at.ID || trackID == "track_"+at.ID { return at.ID }
	}
	return ""
}

// normalizeAudioVersionTracks 修复旧版本已迁移项目中「逐句工作轨 + 旧整轨」同时启用的问题。
// 保留当前第一个启用的版本；若有整轨版本，则逐句工作轨不再参与最终混音。
func normalizeAudioVersionTracks(p *project) bool {
	if len(p.AudioTracks) == 0 { return false }
	selected := audioTrackOriginal
	for _, tr := range p.Timeline.Tracks {
		if !tr.Enabled { continue }
		if id := audioVersionTrackID(p, tr.ID); id != "" { selected = id; break }
	}
	changed := false
	for i := range p.Timeline.Tracks {
		tr := &p.Timeline.Tracks[i]
		if strings.HasPrefix(tr.ID, "track_dub_") && (tr.Enabled || !tr.Muted) { tr.Enabled, tr.Muted = false, true; changed = true }
	}
	before := append([]model.Track(nil), p.Timeline.Tracks...)
	setSelectedAudioVersion(p, selected)
	for i := range p.Timeline.Tracks {
		if p.Timeline.Tracks[i].Enabled != before[i].Enabled || p.Timeline.Tracks[i].Muted != before[i].Muted { changed = true }
	}
	return changed
}

func setSelectedAudioVersion(p *project, selected string) {
	for i := range p.Timeline.Tracks {
		tr := &p.Timeline.Tracks[i]
		versionID := audioVersionTrackID(p, tr.ID)
		if versionID == "" { continue }
		active := selected != audioTrackOriginal && versionID == selected
		tr.Enabled = active
		tr.Muted = !active
	}
}

// selectAudioTrack 明确选择一条播放版本。原声也是一个真实可选项。
// 选择状态同时写入 Timeline，保证后续预览和导出使用同一份项目状态。
func (a *app) selectAudioTrack(id string) {
	if id != audioTrackOriginal {
		found := false
		for _, track := range a.currentPeek().AudioTracks {
			if track.ID == id { found = true; break }
		}
		if !found { return }
	}
	a.update(func(p *project) {
		setSelectedAudioVersion(p, id)
		p.Timeline.Version++
	})
	a.audioTrackSel.Set(id)
	a.refreshTimelinePreview()
}

// toggleAudioTrack 保留片段点击时“再次点击取消选择”的交互。
func (a *app) toggleAudioTrack(id string) {
	if a.audioTrackSel.Peek() == id {
		a.selectAudioTrack(audioTrackOriginal)
		return
	}
	a.selectAudioTrack(id)
}

// refreshTimelinePreview 将当前 Timeline 版本编译为临时 MP4，并由单个系统 VideoPlayer 播放。
// 选中原声时直接播放源视频；选中配音版本时，视频画面与时间轴混音进入同一个媒体会话。
func (a *app) refreshTimelinePreview() {
	if a.openID.Peek() == "" { return }
	p := a.currentPeek()
	if p.VideoPath == "" { return }

	if a.previewCancel != nil {
		a.previewCancel()
		a.previewCancel = nil
	}
	a.previewJob++
	job := a.previewJob

	selected := a.audioTrackSel.Peek()
	if selected == audioTrackOriginal {
		if a.playerPath == p.VideoPath {
			if player := a.player.Peek(); player != nil { player.SetMuted(false) }
			return
		}
		position, playing := a.positionPeek(), false
		if player := a.player.Peek(); player != nil { playing = player.Playing() }
		if err := a.switchVideoSource(p.VideoPath, position, playing, ""); err != nil {
			ui.Current().Toast("切回原声失败：" + err.Error())
		}
		return
	}

	selectedTrack := false
	for _, tr := range p.Timeline.Tracks {
		if audioVersionTrackID(&p, tr.ID) == selected && tr.Enabled && !tr.Muted {
			selectedTrack = true
			break
		}
	}
	if !selectedTrack {
		ui.Current().Toast("所选配音版本没有对应的启用时间轴轨道")
		return
	}
	if a.renderer == nil { return }

	position, playing := a.positionPeek(), false
	if player := a.player.Peek(); player != nil {
		playing = player.Playing()
		// 预览编译期间不允许旧视频/旧版本继续发声；画面可继续播放。
		player.SetMuted(true)
	}
	dir, err := a.tempDir("timeline-preview")
	if err != nil {
		ui.Current().Toast("创建预览目录失败：" + err.Error())
		return
	}
	output := filepath.Join(dir, "preview.mp4")
	ctx, cancel := context.WithCancel(context.Background())
	a.previewCancel = cancel
	uiContext := ui.Current()
	projectSnapshot := p
	go func() {
		err := a.renderer.Render(ctx, render.Config{
			Project: projectSnapshot, OutputPath: output, DurationNS: projectSnapshot.Timeline.DurationNS,
		}, nil)
		uiContext.Post(func() {
			if job != a.previewJob || ctx.Err() != nil {
				_ = os.RemoveAll(dir)
				return
			}
			a.previewCancel = nil
			if err != nil {
				_ = os.RemoveAll(dir)
				ui.Current().Toast("生成时间轴预览失败：" + err.Error())
				return
			}
			// 编译期间用户仍可播放、暂停或拖动播放头；以切换源时的实时位置和状态为准。
			latestPosition, latestPlaying := a.positionPeek(), false
			if player := a.player.Peek(); player != nil { latestPlaying = player.Playing() }
			if err := a.switchVideoSource(output, latestPosition, latestPlaying, dir); err != nil {
				_ = os.RemoveAll(dir)
				ui.Current().Toast("打开时间轴预览失败：" + err.Error())
			}
		})
	}()
}

// switchVideoSource 以原子方式切换系统视频播放器，保留播放位置和播放/暂停状态。
// 只有新播放器打开成功后才关闭旧播放器；旧预览目录在旧播放器关闭后清理。
func (a *app) switchVideoSource(path string, position float64, playing bool, previewDir string) error {
	next, err := video.Open(path)
	if err != nil { return err }
	next.Pause()
	next.SetMuted(false)
	if position > 0 { next.Seek(time.Duration(position * float64(time.Second))) }

	old := a.player.Peek()
	oldDir := a.previewDir
	a.player.Set(next)
	a.playerPath = path
	a.previewDir = previewDir
	if old != nil {
		old.Pause()
		old.Close()
	}
	if oldDir != "" && oldDir != previewDir { _ = os.RemoveAll(oldDir) }
	if playing { next.Play() }
	return nil
}

// selectedTrackFile 返回选中音轨的 WAV 路径；仅用于无 Timeline 的旧项目兼容导出/试听。

func (a *app) selectedTrackFile() string {
	id := a.audioTrackSel.Peek()
	if id == audioTrackOriginal {
		return ""
	}
	for _, t := range a.currentPeek().AudioTracks {
		if t.ID != id {
			continue
		}
		if _, err := os.Stat(t.File); err != nil {
			return ""
		}
		return t.File
	}
	return ""
}

// buildTrackFromTakes 把已生成的配音按角色合成音轨，追加到项目。
// 每次生成都产生新版本；onlySpeaker 非空时只为该角色出音轨。
// 音轨命名为「说话人x-[声音名]」，声音名是生成时该角色绑定的声音。
func (a *app) buildTrackFromTakes(projectID, onlySpeaker string) {
	cur, ok := findProject(a.projects.Peek(), projectID)
	if !ok {
		return
	}
	voices := a.voices.Peek()
	mix := a.timelineMixer
	if mix == nil { ui.Current().Toast("时间轴混音器未初始化"); return }
	build := func(sp speaker) {
		voiceName := "未命名声音"
		if v, ok := findVoiceIn(voices, sp.VoiceID); ok {
			voiceName = v.Name
		}
		// 同一个声音可以配不同模型反复生成，名字带序号区分先后：
		// 说话人1-[大气女声]-1、说话人1-[大气女声]-2 …
		base := fmt.Sprintf("%s-[%s]", sp.Name, voiceName)
		seq := 0
		for _, t := range cur.AudioTracks {
			if t.Name == base || strings.HasPrefix(t.Name, base+"-") {
				seq++
			}
		}
		name := fmt.Sprintf("%s-%d", base, seq+1)
		id := fmt.Sprintf("t%d", time.Now().UnixNano())
		file := filepath.Join(a.userData, "tracks", cur.ID, id+".wav")
		// 每个配音版本保存一份逐句素材快照，后续重新生成不会改变旧版本。
		versionLines := make([]line, 0, len(cur.Lines))
		for _, ln := range cur.Lines {
			if ln.Status == takeReady && ln.TakePath != "" && ln.SpeakerID == sp.ID { versionLines = append(versionLines, ln) }
		}
		if len(versionLines) == 0 { ui.Current().Toast("没有可保存到该版本的逐句配音"); return }
		c := ui.Current()
		go func() {
			versionDir := filepath.Join(a.userData, "takes", cur.ID, "versions", id)
			versionAssets := make([]model.Asset, 0, len(versionLines))
			versionClips := make([]model.Clip, 0, len(versionLines))
			versionFiles := make([]string, 0, len(versionLines))
			if err := os.MkdirAll(versionDir, 0o700); err != nil {
				c.Post(func() { ui.Current().Toast("创建版本素材目录失败：" + err.Error()) })
				return
			}
			for _, ln := range versionLines {
				data, readErr := os.ReadFile(ln.TakePath)
				if readErr != nil {
					for _, path := range versionFiles { _ = os.Remove(path) }
					c.Post(func() { ui.Current().Toast("读取配音素材失败：" + readErr.Error()) })
					return
				}
				dst := filepath.Join(versionDir, fmt.Sprintf("%d.wav", ln.ID))
				if writeErr := os.WriteFile(dst, data, 0o600); writeErr != nil {
					for _, path := range versionFiles { _ = os.Remove(path) }
					c.Post(func() { ui.Current().Toast("保存版本素材失败：" + writeErr.Error()) })
					return
				}
				versionFiles = append(versionFiles, dst)
				// 不能信任 TTS/VC 返回的 TakeDuration 作为裁剪依据：它可能是
				// 估算值或经过四舍五入。以落盘音频解码器报告的真实帧数为准，
				// 否则 SourceOutNS 偏短会在混音时静默截掉句尾。
				durNS, durationErr := probeAudioDuration(dst)
				if durationErr != nil || durNS <= 0 {
					for _, path := range versionFiles { _ = os.Remove(path) }
					if durationErr == nil { durationErr = fmt.Errorf("音频时长为 0") }
					c.Post(func() { ui.Current().Toast(fmt.Sprintf("无法读取台词 %d 的真实音频时长：%v", ln.ID, durationErr)) })
					return
				}
				assetID := fmt.Sprintf("asset_%s_%d", id, ln.ID)
				versionAssets = append(versionAssets, model.Asset{ID: assetID, Type: model.AssetAudio, Name: fmt.Sprintf("%s·台词%d", name, ln.ID), Path: dst, DurationNS: durNS, Audio: audioFormatOf(dst)})
				versionClips = append(versionClips, model.Clip{ID: fmt.Sprintf("clip_%s_%d", id, ln.ID), AssetID: assetID, LineID: fmt.Sprint(ln.ID), StartNS: model.SecondsToNS(ln.Start), SourceOutNS: durNS, Volume: 1, Enabled: true})
			}
			versionTrack := model.Track{ID: "track_version_" + id, Name: name, Type: model.TrackAudio, Enabled: true, Volume: 1, Clips: versionClips}
			if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
				for _, path := range versionFiles { _ = os.Remove(path) }
				c.Post(func() { ui.Current().Toast("创建配音版本目录失败：" + err.Error()) })
				return
			}
			if err := mixTimelineTrackSnapshot(mix, cur.ID, cur.Duration, versionAssets, versionTrack, file); err != nil {
				for _, path := range versionFiles { _ = os.Remove(path) }
				c.Post(func() { ui.Current().Toast("配音音轨合成失败：" + err.Error()) })
				return
			}
			c.Post(func() {
				a.update(func(p *project) {
					p.AudioTracks = append(p.AudioTracks, model.AudioTrack{ID: id, Name: name, File: file, Created: time.Now().Format("15:04"), SpeakerID: sp.ID})
				p.Assets = append(p.Assets, versionAssets...)
				p.Timeline.Tracks = append(p.Timeline.Tracks, versionTrack)
				setSelectedAudioVersion(p, id)
				p.Timeline.Version++
				})
			})
			c.Post(func() { a.audioTrackSel.Set(id); a.syncDubPlayback(a.positionPeek()) })
		}()
	}
	for _, sp := range cur.Speakers {
		if onlySpeaker != "" && sp.ID != onlySpeaker {
			continue
		}
		build(sp)
	}
}

// deleteAudioTrack 删除一条配音音轨：从项目移除并删掉混音文件；
// 如果删的是正在播放的那条，切回原声。
func (a *app) deleteAudioTrack(id string) {
	var removed model.AudioTrack
	var removedAssets []model.Asset
	fileReferenced := false
	found := false
	a.update(func(p *project) {
		for i, t := range p.AudioTracks {
			if t.ID == id {
				removed = t
				p.AudioTracks = append(p.AudioTracks[:i], p.AudioTracks[i+1:]...)
				found = true
				break
			}
		}
		if !found { return }
		legacyTrackID, versionTrackID := "track_"+id, "track_version_"+id
		for i := 0; i < len(p.Timeline.Tracks); {
			tr := p.Timeline.Tracks[i]
			if tr.ID == legacyTrackID || tr.ID == versionTrackID {
				p.Timeline.Tracks = append(p.Timeline.Tracks[:i], p.Timeline.Tracks[i+1:]...)
				p.Timeline.Version++
				continue
			}
			i++
		}
		referenced := make(map[string]bool)
		for _, tr := range p.Timeline.Tracks { for _, cl := range tr.Clips { referenced[cl.AssetID] = true } }
		kept := p.Assets[:0]
		for _, asset := range p.Assets {
			owned := strings.HasPrefix(asset.ID, "asset_"+id+"_") || asset.ID == "track_asset_"+id
			if owned && !referenced[asset.ID] { removedAssets = append(removedAssets, asset); continue }
			if asset.Path == removed.File { fileReferenced = true }
			kept = append(kept, asset)
		}
		p.Assets = kept
	})
	if !found { return }
	paths := make(map[string]bool)
	if removed.File != "" && !fileReferenced { paths[removed.File] = true }
	for _, asset := range removedAssets { if asset.Path != "" { paths[asset.Path] = true } }
	for path := range paths { _ = os.Remove(path) }
	if a.audioTrackSel.Peek() == id {
		a.audioTrackSel.Set(audioTrackOriginal)
		a.syncDubPlayback(a.positionPeek())
	}
	ui.Current().Toast("已删除 " + removed.Name)
}

// dubDriftNS 是配音与视频允许的最大偏差（80ms）。超过它才校正，
// 避免每帧 Seek 造成卡顿；0.3 秒的偏差人耳已能明显听出叠句。
const dubDriftNS = int64(80 * time.Millisecond)

// syncDubPlayback 让选中的配音轨与视频保持同步，所有音频输出都由统一
// 的 PlaybackController 承载。视频是主时钟，pos 来自视频当前位置。
//   - 选中配音轨时静音视频原声（暂停时也保持静音，避免恢复瞬间原声冒出）；
//   - 播放中只在偏差超过 dubDriftNS 时校正 Seek，不每帧重建播放器；
//   - 暂停时暂停会话，恢复时先对齐到视频位置再 Resume；
//   - 换轨（key 变化）由 Controller 重建会话，切回原声则停止会话。
func (a *app) syncDubPlayback(pos float64) {
	if a.playback == nil {
		return
	}
	p := a.player.Peek()
	playing := p != nil && p.Playing()
	sel := a.audioTrackSel.Peek()
	file := a.selectedTrackFile()

	// 选中配音轨就静音原声；暂停时也保持，避免恢复播放的瞬间原声冒出来。
	if p != nil {
		p.SetMuted(file != "")
	}

	// 原声或音轨文件缺失：停止跟随会话。
	if file == "" {
		// 切回原声或选中版本文件缺失时，必须恢复视频原速。
		if p != nil { p.SetRate(1) }
		a.stopDubPlayer()
		return
	}

	snap := a.playback.Snapshot()
	inSession := a.playback.InSession(sel)
	posNS := int64(pos * float64(time.Second))

	if !playing {
		// 视频暂停：暂停音频时钟，避免后台音频继续跑；视频恢复原速。
		if p != nil { p.SetRate(1) }
		if inSession && snap.State == playback.StatePlaying { _ = a.playback.Pause() }
		return
	}

	// 从暂停恢复：先对齐到视频位置，再恢复播放。
	if inSession && snap.State == playback.StatePaused {
		_ = a.playback.SeekNS(posNS)
		_ = a.playback.Resume()
		if p != nil { p.SetRate(1) }
		return
	}

	if inSession && snap.State == playback.StatePlaying {
		// 音频设备时钟推进更稳定；视频按它的时间轻微变速跟随，
		// 只有超出容差才 Seek，避免反复跳画面。
		correction := playback.FollowClock(snap.PositionNS, posNS, dubDriftNS)
		if p != nil {
			if correction.Seek {
				p.SetRate(1)
				p.Seek(time.Duration(correction.SeekNS))
			} else {
				p.SetRate(correction.Rate)
			}
		}
		return
	}

	// 首次播放或换轨：先把配音音频定位到当前视频位置，再由音频时钟主导。
	if p != nil { p.SetRate(1) }
	src := playback.Source{AudioPath: file}
	_ = a.playback.SyncTimeline(context.Background(), sel, src, posNS, dubDriftNS)
}

// positionPeek 读取当前播放位置，不做被追踪的信号读取（事件回调里用）。
func (a *app) positionPeek() float64 {
	if p := a.player.Peek(); p != nil {
		return p.Position().Seconds()
	}
	return a.playhead.Peek()
}

// tempDir 在数据目录的 runtime 子目录里建临时目录：
// 绿色软件，临时文件也不出数据目录。调用方负责用完删除。
func (a *app) tempDir(prefix string) (string, error) {
	dir := filepath.Join(a.userData, "runtime", prefix+"-"+time.Now().Format("150405.000000000"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// stopDubPlayer 停止视频跟随的配音会话。统一由 Controller 管理，
// 不再单独持有播放器实例。
func (a *app) stopDubPlayer() {
	if a.playback != nil && a.playback.Snapshot().Mode == playback.ModeTimeline {
		a.playback.Stop()
	}
}
