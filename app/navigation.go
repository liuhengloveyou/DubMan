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
	if p, ok := findProject(a.projects.Peek(), id); ok && p.VideoPath != "" {
		a.loadVideo(p.VideoPath)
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
	player, err := a.media.Play(path)
	if err != nil {
		ui.Current().Toast("无法播放" + label + "：" + err.Error())
		return
	}
	a.closeAudioPlayer()
	a.audioPlayer.Set(player)
	c := ui.Current()
	player.OnEnd(func() {
		player.Close()
		c.Post(func() {
			if a.audioPlayer.Peek() == player {
				a.audioPlayer.Set(nil)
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
}

func (a *app) loadVideo(path string) {
	p, err := video.Open(path)
	if err != nil {
		ui.Current().Toast("无法打开视频：" + err.Error())
		return
	}
	a.player.Set(p)
	if duration := p.Duration().Seconds(); duration > 0 {
		a.update(func(project *project) { project.Duration = duration })
	}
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
			p.Play()
		}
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
		return
	}
	a.playhead.Set(t)
}

// ---------- 生成与导出 ----------
