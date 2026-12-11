package app

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"
	"time"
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
	if p := a.player.Peek(); p != nil {
		p.Pause()
		p.Close()
		a.player.Set(nil)
	}
}

func (a *app) playAudio(path, label string) {
	if a.media == nil {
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
	player, err := a.media.Play(path)
	if err != nil {
		ui.Current().Toast("无法播放" + label + "：" + err.Error())
		return
	}
	a.closeAudioPlayer()
	a.audioPlayer.Set(player)
	a.audioPlayingLabel.Set(label)
	c := ui.Current()
	player.OnEnd(func() {
		player.Close()
		c.Post(func() {
			if a.audioPlayer.Peek() == player {
				a.audioPlayer.Set(nil)
				a.audioPlayingLabel.Set("")
			}
		})
	})
	player.Play()
}

func (a *app) closeAudioPlayer() {
	if player := a.audioPlayer.Peek(); player != nil {
		player.Close()
		a.audioPlayer.Set(nil)
	}
	a.audioPlayingLabel.Set("")
}

func (a *app) loadVideo(path string) {
	p, err := video.Open(path)
	if err != nil {
		ui.Current().Toast("无法打开视频：" + err.Error())
		return
	}
	// VideoPlayer 的机制是「一显示就自动播放，除非已暂停」；
	// 先暂停再挂上去，进页面停在第一帧，由用户点播放。
	p.Pause()
	a.player.Set(p)
	if duration := p.Duration().Seconds(); duration > 0 {
		a.update(func(project *project) { project.Duration = duration })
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
	for _, t := range a.currentGet().AudioTracks {
		if t.ID == sel {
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
		} else {
			// 同一时间只播一路声音：视频出声前，正在放的试听先停。
			a.closeAudioPlayer()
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
		// 配音音轨跟着跳到同一位置。
		a.syncDubPlayback(a.positionPeek())
		return
	}
	a.playhead.Set(t)
}

// ---------- 生成与导出 ----------
