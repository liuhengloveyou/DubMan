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
	a.playhead.Set(0)
	a.scriptScroll.ScrollTo(0, 0)
	if p, ok := findProject(a.projects.Peek(), id); ok && p.VideoPath != "" {
		a.loadVideo(p.VideoPath)
	}
	// 有已生成配音时，清掉上一个项目的音轨选择并停止跟随。
	a.audioTrackSel.Set(audioTrackOriginal)
	a.stopDubPlayer()
}

func (a *app) closeProject() {
	a.cancelGeneration()
	a.ttsSampleID.Set("")
	a.closeAudioPlayer()
	a.stopDubPlayer()
	if a.engine != nil {
		a.engine.Close()
	}
	a.closePlayer()
	a.openID.Set("")
	a.selSpeaker.Set("")
	a.selLine.Set(0)
	a.scriptRole.Set("all")
	a.nowLine.Set(0)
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
				list[i].Lines[j].TakeError = ""
			}
		}
	}
	a.projects.Set(list)
	a.persist()
}

func (a *app) closePlayer() {
	a.cancelPreviewBuild()
	a.closePlayerForSwitch()
	// 先关播放器释放文件句柄，再清理预览临时文件（Windows 顺序不能反）。
	if a.previewer != nil {
		a.previewer.Cleanup()
	}
	a.previewPath.Set("")
	a.resetPlayhead()
}

// playAudio 是应用内所有独立试听（TTS、VC、样本、整轨、单句配音）的唯一入口。
// 它把播放交给统一的 PlaybackController：新试听会先彻底停止旧会话，
// 结束回调也由控制器统一分发，不再有每处各自的 OnEnd 逻辑。
func (a *app) playAudio(path, label string) {
	if a.playback == nil {
		ui.Current().Toast("音频播放服务未初始化")
		return
	}
	if path == "" {
		ui.Current().Toast(label + "音频文件不存在")
		return
	}
	// 同一时间只播一路声音：开始试听就把视频（和跟随的配音轨）暂停。
	if p := a.player.Peek(); p != nil && p.Playing() {
		p.Pause()
		a.syncDubPlayback(a.positionPeek())
	}
	if err := a.playback.PlayAudio(context.Background(), path); err != nil {
		ui.Current().Toast("无法播放" + label + "：" + err.Error())
		return
	}
	// audioPlayer 信号是给 UI / 测试读取的镜像：同一时刻只有一路试听。
	a.audioPlayer.Set(a.playback.ActivePlayer())
	a.audioPlayingLabel.Set(label)
}

// closeAudioPlayer 停止当前试听会话，并清空所有试听相关的 UI 状态。
func (a *app) closeAudioPlayer() {
	if a.playback != nil {
		a.playback.Stop()
	}
	a.clearPreviewUI()
}

// clearPreviewUI 清除所有“正在试听”的 UI 标志。由统一回调在播放结束、
// 被新会话替换或 Stop 时调用（已在 UI 线程）。
func (a *app) clearPreviewUI() {
	a.audioPlayer.Set(nil)
	a.audioPlayingLabel.Set("")
	a.dubPlaying.Set(false)
	a.ttsSampleID.Set("")
	a.clonePreview.Set(false)
}

// syncPlaybackUI 把控制器状态镜像回 UI。运行在 UI 线程。
// 所有“试听结束”的清理都在这里统一完成，避免各入口各自注册 OnEnd。
func (a *app) syncPlaybackUI(s playback.Snapshot) {
	// 旧会话的异步通知若晚于新会话到达，直接忽略，防止清掉新会话的状态。
	if a.playback != nil && s.Generation != a.playback.Snapshot().Generation {
		return
	}
	// 视频跟随（ModeTimeline）不占用试听镜像；试听标志只由独立试听会话驱动。
	if s.Mode == playback.ModeTimeline {
		return
	}
	switch s.State {
	case playback.StatePlaying, playback.StatePaused:
		a.audioPlayer.Set(a.playback.ActivePlayer())
	case playback.StateIdle, playback.StateError, playback.StateStopping:
		a.clearPreviewUI()
	}
}

func (a *app) loadVideo(path string) {
	a.openVideoSource(path, false)
	if p := a.player.Peek(); p != nil {
		if duration := p.Duration().Seconds(); duration > 0 {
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
		return p.Position().Seconds()
	}
	return a.playhead.Get()
}

// displayPosition 只给播放头与时间读数用：采样间用单调时钟插值，
// 绝不用于音频 Seek 或同步纠偏（方案 §11.3）。
func (a *app) displayPosition() float64 {
	if p := a.player.Peek(); p != nil && p.Playing() && a.playheadTrack != nil {
		if pos, ok := a.playheadTrack.At(time.Now()); ok {
			return float64(pos) / float64(time.Second)
		}
	}
	return a.position()
}

// anchorPlayhead 在收到播放器位置采样时重新锚定插值器。
func (a *app) anchorPlayhead(pos time.Duration) {
	if a.playheadTrack == nil {
		return
	}
	rate := 1.0
	if p := a.player.Peek(); p != nil && p.Rate() > 0 {
		rate = p.Rate()
	}
	a.playheadTrack.Observe(int64(pos), rate, time.Now())
}

// resetPlayhead 在 Seek/暂停/关闭时用真实位置覆盖插值。
func (a *app) resetPlayhead() {
	if a.playheadTrack == nil {
		return
	}
	a.playheadTrack.Reset(int64(a.positionPeek()*float64(time.Second)), time.Now())
}

// framePlayhead 每帧推进显示位置；只更新播放头信号，不触发工作区重建。
func (a *app) framePlayhead(now time.Time) {
	if a.playheadTrack == nil {
		return
	}
	p := a.player.Peek()
	if p == nil || !p.Playing() {
		return
	}
	if pos, ok := a.playheadTrack.At(now); ok {
		a.playhead.Set(float64(pos) / float64(time.Second))
	}
}

func (a *app) playingNow() bool {
	if p := a.player.Get(); p != nil {
		return p.IsPlaying()
	}
	return false
}

func (a *app) togglePlay() {
	if p := a.player.Peek(); p != nil {
		if p.Playing() {
			p.Pause()
			a.resetPlayhead()
		} else {
			// 同一时间只播一路声音：视频出声前，正在放的试听先停。
			a.closeAudioPlayer()
			a.anchorPlayhead(p.Position()) // 速率/位置变化时重新锚定，避免累积漂移
			p.Play()
		}
		// 配音音轨跟随视频的播放状态。
		a.syncDubPlayback(a.positionPeek())
		return
	}
	ui.Current().Toast("请先导入可播放的视频文件")
}

func (a *app) seek(t float64) {
	cur := a.currentPeek()
	if t < 0 {
		t = 0
	}
	if cur.Duration > 0 && t > cur.Duration {
		t = cur.Duration
	}
	if p := a.player.Peek(); p != nil {
		p.Seek(time.Duration(t * float64(time.Second)))
		// Seek 立即覆盖插值，不让旧锚点把播放头带向错误位置。
		a.resetPlayhead()
		// 配音音轨跟着跳到同一位置。
		a.syncDubPlayback(a.positionPeek())
		return
	}
	a.playhead.Set(t)
	if a.playheadTrack != nil {
		a.playheadTrack.Reset(int64(t*float64(time.Second)), time.Now())
	}
}

// ---------- 生成与导出 ----------
