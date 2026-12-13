package app

import (
	"context"
	"time"

	"DubMan/internal/playback"

	"github.com/egoist/mygo/ui"
)

func (a *app) openProject(id string) {
	a.cancelGeneration()
	a.closeAudioPlayer()
	if a.engine != nil {
		a.engine.Close()
	}
	a.closePlayer()
	a.openID.Set(id)
	a.selSpeaker.Set("")
	a.selLine.Set(0)
	a.scriptRole.Set("all")
	a.nowLine.Set(0)
	a.setPlayhead(0)
	a.scriptScroll.ScrollTo(0, 0)
	if p, ok := findProject(a.projects.Peek(), id); ok && p.VideoPath != "" {
		a.loadVideo(p.VideoPath)
	}
	// 有已生成配音时，清掉上一个项目的音轨选择并停止跟随。
	a.audioTrackSel.Set(audioTrackOriginal)
	// 旧版本轨可能带着上一个对齐算法留下的重叠片段（例如升级前全部 L3
	// 溢出）；打开项目时按当前算法重排并重建受影响版本的试听音频。
	a.healOpenProject()
	// 恢复该项目上次使用的识别音轨；没有记录时清空（回落到 Default 流）。
	if p, ok := findProject(a.projects.Peek(), id); ok {
		a.recognizeAudioAssetID.Set(p.Settings.RecognizeAudioAssetID)
	} else {
		a.recognizeAudioAssetID.Set("")
	}
}

func (a *app) closeProject() {
	a.cancelGeneration()
	a.ttsSampleID.Set("")
	a.closeAudioPlayer()
	if a.engine != nil {
		a.engine.Close()
	}
	a.closePlayer()
	a.openID.Set("")
	a.selSpeaker.Set("")
	a.selLine.Set(0)
	a.scriptRole.Set("all")
	a.nowLine.Set(0)
	a.setPlayhead(0)
}

// 页面标识：数值保持不变（测试与旧持久化数据仍用数字），但代码只引用常量。
const (
	pageProjects = iota
	pageVoices
	pageSettings
	pageTTS
	pageDub
)

func (a *app) goPage(p int) {
	a.closeProject()
	a.page.Set(p)
}

// runPrimaryAction 是 Cmd/Ctrl+Enter 对应的当前页主任务。
func (a *app) runPrimaryAction() {
	if a.cloneOpen.Peek() || a.modelDialogOpen.Peek() || a.voiceDetail.Peek() != nil {
		return
	}
	if a.openID.Peek() != "" {
		return // 项目工作区的主任务由工作区自己控制，避免误触生成
	}
	switch a.page.Peek() {
	case pageVoices:
		a.startClone("")
	case pageTTS:
		a.generateTTS()
	case pageDub:
		a.startDub()
	}
}

// registerShortcuts 注册窗口级快捷键；模态克隆向导不会被 Esc 误关。
func (a *app) registerShortcuts() {
	ui.Shortcut(ui.Cmd, ui.KeyEnter, a.runPrimaryAction)
	ui.Shortcut(ui.Cmd, ui.KeyComma, func() { a.goPage(pageSettings) })
	ui.Shortcut(ui.Cmd, ui.Key1, func() { a.goPage(pageVoices) })
	ui.Shortcut(ui.Cmd, ui.Key2, func() { a.goPage(pageTTS) })
	ui.Shortcut(ui.Cmd, ui.Key3, func() { a.goPage(pageDub) })
	ui.Shortcut(ui.Cmd, ui.Key4, func() { a.goPage(pageProjects) })
	ui.Shortcut(0, ui.KeyEscape, func() {
		if a.cloneOpen.Peek() {
			return
		}
		if a.modelDialogOpen.Peek() {
			a.modelDialogOpen.Set(false)
			return
		}
		if a.voiceDetail.Peek() != nil {
			a.cancelCloneASR()
			a.voiceDetail.Set(nil)
		}
	})
}

// cancelGeneration 取消当前合成，并将未完成台词恢复为待生成。

func (a *app) cancelGeneration() {
	if !a.generating.Peek() {
		return
	}
	if a.generationCancel != nil {
		a.generationCancel()
		a.generationCancel = nil
	}
	a.generating.Set(false)
	list := append([]project(nil), a.projects.Peek()...)
	for i := range list {
		for j := range list[i].Lines {
			if list[i].Lines[j].Status == takeWorking {
				list[i].Lines[j].Status = takePending
			}
		}
	}
	a.projects.Set(list)
	a.persist()
}

func (a *app) closePlayer() {
	a.closeAudioPlayer()
	a.closePlayerForSwitch()
	a.videoPlaying.Set(false)
	a.setPlayhead(0)
}

// playAudio 是应用内所有独立样本试听（TTS、VC、样本、整轨、单句配音）的唯一入口。
// 它使用独立的 libmpv Player 会话；视频 Player 保持打开，试听期间暂停并在结束后按原状态恢复。
func (a *app) playAudio(path, label string) {
	if a.audition == nil {
		ui.Current().Toast("音频试听服务未初始化")
		return
	}
	if path == "" {
		ui.Current().Toast(label + "音频文件不存在")
		return
	}

	// 结束上一次试听；如果它曾暂停视频，这里会先恢复视频，再按当前状态处理。
	if a.audition.Snapshot().Mode == playback.ModeAudioPreview {
		a.audition.Stop()
	}
	a.audioPlayer.Set(nil)
	a.audioPlayingLabel.Set("")
	a.finishAudioAudition(false)
	video := a.playback.Snapshot()
	a.resumeVideoAfterAudition = video.Mode == playback.ModeVideo && video.State == playback.StatePlaying
	if a.resumeVideoAfterAudition {
		if err := a.playback.Pause(); err != nil {
			a.resumeVideoAfterAudition = false
			ui.Current().Toast("暂停视频失败：" + err.Error())
			return
		}
		// onChange 是异步 post 的；先落本地状态，播放按钮不等下一帧。
		a.videoPlaying.Set(false)
		a.setPlayhead(float64(video.PositionNS) / float64(time.Second))
	}

	ctx := ui.Current()
	a.audition.SetOnChange(func(s playback.Snapshot) {
		ctx.Post(func() { a.syncAuditionUI(s) })
	})
	if err := a.audition.PlayAudio(context.Background(), path); err != nil {
		a.finishAudioAudition(true)
		ui.Current().Toast("无法播放" + label + "：" + err.Error())
		return
	}
	a.audioPlayer.Set(a.audition.ActiveMediaPlayer())
	a.audioPlayingLabel.Set(label)
}

func (a *app) closeAudioPlayer() {
	if a.audition != nil && a.audition.Snapshot().Mode == playback.ModeAudioPreview {
		a.audition.Stop()
	}
	a.finishAudioAudition(true)
}

func (a *app) finishAudioAudition(clearUI bool) {
	if clearUI {
		a.clearPreviewUI()
	}
	if !a.resumeVideoAfterAudition {
		return
	}
	a.resumeVideoAfterAudition = false
	if a.playback == nil {
		return
	}
	s := a.playback.Snapshot()
	if s.Mode == playback.ModeVideo && s.State == playback.StatePaused {
		if err := a.playback.Resume(); err == nil {
			a.videoPlaying.Set(true)
			a.anchorPlayhead(time.Duration(s.PositionNS))
		}
	}
}

func (a *app) clearPreviewUI() {
	a.audioPlayer.Set(nil)
	a.audioPlayingLabel.Set("")
	a.dubPlaying.Set(false)
	a.ttsSampleID.Set("")
	a.clonePreview.Set(false)
}

// syncAuditionUI 只同步独立样本试听状态，不触碰视频 Player。
func (a *app) syncAuditionUI(s playback.Snapshot) {
	if a.audition != nil && s.Generation != a.audition.Snapshot().Generation {
		return
	}
	switch s.State {
	case playback.StatePlaying, playback.StatePaused:
		a.audioPlayer.Set(a.audition.ActiveMediaPlayer())
	case playback.StateIdle, playback.StateError, playback.StateStopping:
		a.finishAudioAudition(true)
	}
}

// syncPlaybackUI 只同步项目视频会话；原声与配音轨始终由同一个 Player 管理。
func (a *app) syncPlaybackUI(s playback.Snapshot) {
	if a.playback != nil && s.Generation != a.playback.Snapshot().Generation {
		return
	}
	// 播放状态只认 Controller：它是所有播放/暂停动作的唯一入口。
	// 播放按钮和播放头都从这里取状态，避免按钮读 libmpv 原始状态、时间轴
	// 读 Controller 状态而两边不一致。
	playing := s.Mode == playback.ModeVideo && s.State == playback.StatePlaying
	a.videoPlaying.Set(playing)
	if s.Mode == playback.ModeVideo && (s.State == playback.StatePlaying || s.State == playback.StatePaused) {
		if a.player.Peek() == nil {
			a.player.Set(a.playback.ActiveMediaPlayer())
		}
		position := time.Duration(s.PositionNS)
		a.playhead.Set(position.Seconds())
		if playing {
			a.anchorPlayhead(position)
		}
		return
	}
	if s.State == playback.StateIdle || s.State == playback.StateError || s.State == playback.StateStopping {
		a.player.Set(nil)
		a.playerPath = ""
		a.playerSourceIdentity = ""
		a.setPlayhead(0)
	}
}

func (a *app) loadVideo(path string) {
	a.openVideoSource(path, false)
	if p := a.player.Peek(); p != nil {
		if duration := p.Snapshot().Duration.Seconds(); duration > 0 {
			a.update(func(project *project) { project.Duration = duration })
		}
	}
}

// exportDisabled / exportTooltip 是导出入口的状态：选了配音音轨、不在导出中才能点。
// 全部用被追踪的读取——勾选/取消音轨、切项目都会让按钮状态重算。
func (a *app) exportDisabled() bool {
	if a.exportWorking.Get() || a.exportCancel != nil {
		return true
	}
	if a.currentGet().VideoPath == "" {
		return true
	}
	sel := a.audioTrackSel.Get()
	if sel == audioTrackOriginal {
		return true // 原声没有可导出的配音
	}
	p := a.currentGet()
	if selectionTrackID(&p, sel) != "" {
		return false
	}
	// 旧项目没有 Timeline 轨道，仍按已保存的整轨 WAV 导出。
	for _, t := range p.AudioTracks {
		if t.ID == sel && t.File != "" {
			return false
		}
	}
	return true // 选中的音轨已被删掉
}

func (a *app) exportTooltip() string {
	if a.currentGet().VideoPath == "" {
		return "当前项目没有可导出的视频"
	}
	if a.exportDisabled() {
		return "先在时间线勾选一条配音音轨（勾选后播放的那条就是导出的声音）"
	}
	return "把勾选的配音音轨封装进视频：画面不重编码，很快"
}

// ---------- 播放 ----------

func (a *app) position() float64 {
	if p := a.player.Get(); p != nil {
		return p.Snapshot().Position.Seconds()
	}
	return a.playhead.Get()
}

func (a *app) displayPosition() float64 {
	// 播放头信号在每帧由 framePlayhead 更新。这里显式读一次，让时间码文本、
	// 台词高亮等观察者跟着播放进度重算——播放器的 Snapshot 不是响应式信号，
	// 只读它会导致界面停在打开项目时的那一帧。
	_ = a.playhead.Get()
	if a.videoPlaying.Peek() && a.playheadTrack != nil {
		if pos, ok := a.playheadTrack.At(time.Now()); ok {
			return float64(pos) / float64(time.Second)
		}
	}
	return a.position()
}

func (a *app) anchorPlayhead(pos time.Duration) {
	if a.playheadTrack == nil {
		return
	}
	rate := 1.0
	if p := a.player.Peek(); p != nil && p.Snapshot().Speed > 0 {
		rate = p.Snapshot().Speed
	}
	a.playheadTrack.Observe(int64(pos), rate, time.Now())
}

// setPlayhead 立即把显示位置（和插值锚点）放到 seconds，用于 Seek、
// 暂停和会话结束：此时不能等下一次播放器采样，否则播放头会先停在旧位置。
func (a *app) setPlayhead(seconds float64) {
	if seconds < 0 {
		seconds = 0
	}
	a.playhead.Set(seconds)
	if a.playheadTrack != nil {
		a.playheadTrack.Reset(int64(seconds*float64(time.Second)), time.Now())
	}
}

func (a *app) resetPlayhead() {
	a.setPlayhead(a.positionPeek())
}

func (a *app) framePlayhead(now time.Time) {
	if a.playheadTrack == nil || !a.videoPlaying.Peek() {
		return
	}
	if pos, ok := a.playheadTrack.At(now); ok {
		a.playhead.Set(float64(pos) / float64(time.Second))
	}
}

func (a *app) playingNow() bool {
	return a.videoPlaying.Get()
}

func (a *app) togglePlay() {
	if a.audition != nil && a.audition.Snapshot().Mode == playback.ModeAudioPreview {
		a.closeAudioPlayer()
	}
	if a.player.Peek() == nil || a.playback == nil {
		ui.Current().Toast("请先导入可播放的视频文件")
		return
	}
	snap := a.playback.Snapshot()
	if snap.Mode != playback.ModeVideo {
		ui.Current().Toast("当前没有打开的视频会话")
		return
	}
	if snap.State == playback.StatePlaying {
		if err := a.playback.Pause(); err != nil {
			ui.Current().Toast("暂停失败：" + err.Error())
			return
		}
		// 回调是异步 post 的；先本地落状态，按钮和播放头不等下一帧。
		a.videoPlaying.Set(false)
		a.setPlayhead(float64(snap.PositionNS) / float64(time.Second))
		return
	}
	if snap.State == playback.StatePaused {
		if err := a.playback.Resume(); err != nil {
			ui.Current().Toast("播放失败：" + err.Error())
			return
		}
		a.videoPlaying.Set(true)
		a.anchorPlayhead(time.Duration(snap.PositionNS))
	}
}

func (a *app) seek(t float64) {
	cur := a.currentPeek()
	if t < 0 {
		t = 0
	}
	if cur.Duration > 0 && t > cur.Duration {
		t = cur.Duration
	}
	if a.player.Peek() != nil && a.playback != nil {
		if err := a.playback.SeekNS(int64(t * float64(time.Second))); err != nil {
			ui.Current().Toast("定位失败：" + err.Error())
			return
		}
		// Seek 在 libmpv 里是异步的：先显示目标位置，等新的 time-pos 采样
		// 到达后再由 syncPlaybackUI 校正，避免播放头先弹回旧位置。
		a.setPlayhead(t)
		return
	}
	a.setPlayhead(t)
}

// ---------- 生成与导出 ----------
