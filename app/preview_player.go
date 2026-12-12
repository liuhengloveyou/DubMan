package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"
)

// computePreviewIdentity 是“当前应该播什么”的签名。它只用于调度预览重建，
// 不参与混音缓存：真正的缓存键由 timeline.Cache 按输入内容计算。
// 读取全部用被跟踪的信号，音轨选择、时间轴编辑、素材替换都会触发重算。
func (a *app) computePreviewIdentity() string {
	p := a.currentGet()
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%s|%s|%d|", p.ID, p.VideoPath, a.audioTrackSel.Get(), p.Timeline.Version)
	for _, tr := range p.Timeline.Tracks {
		fmt.Fprintf(&b, "t:%s,%t,%t,%.17g;", tr.ID, tr.Enabled, tr.Muted, tr.Volume)
		for _, cl := range tr.Clips {
			fmt.Fprintf(&b, "c:%s,%s,%d,%d,%d;", cl.ID, cl.AssetID, cl.StartNS, cl.SourceInNS, cl.SourceOutNS)
		}
	}
	for _, asset := range p.Assets {
		fmt.Fprintf(&b, "a:%s,%s,%d;", asset.ID, asset.Path, asset.Revision)
	}
	return b.String()
}

// refreshPreview 按当前身份调度预览。原声直接打开源视频；配音版本先异步
// 编译 Timeline 混音并封装，完成后才切换播放器，重建期间不播放过期文件。
func (a *app) refreshPreview(id string) {
	if id == a.previewIdentity {
		return
	}
	a.previewIdentity = id
	a.previewJob++
	job := a.previewJob
	if a.previewCancel != nil {
		a.previewCancel()
		a.previewCancel = nil
	}

	p := a.currentPeek()
	if p.ID == "" || p.VideoPath == "" {
		return
	}
	if a.audioTrackSel.Peek() == audioTrackOriginal || len(p.Timeline.Tracks) == 0 {
		a.previewBuilding.Set(false)
		a.previewError.Set("")
		a.openVideoSource(p.VideoPath, true)
		return
	}
	if a.previewer == nil {
		a.previewError.Set("预览渲染服务未初始化")
		return
	}

	a.previewBuilding.Set(true)
	a.previewError.Set("")
	ctx, cancel := context.WithCancel(context.Background())
	a.previewCancel = cancel
	c := ui.Current()
	go func() {
		res, err := a.previewer.Build(ctx, p, nil)
		c.Post(func() {
			if job != a.previewJob {
				return // 已有更新的选择/编辑，丢弃旧结果
			}
			a.previewCancel = nil
			a.previewBuilding.Set(false)
			if err != nil {
				msg := err.Error()
				a.previewError.Set(msg)
				// 不播放与当前选择不符的旧预览：暂停播放器并明确报错。
				// 保留用户选择，不擅自切回原声——选择状态属于用户意图。
				if p := a.player.Peek(); p != nil && p.Playing() {
					p.Pause()
					a.resetPlayhead()
				}
				c.Toast("预览重建失败：" + msg)
				return
			}
			a.previewError.Set("")
			a.previewPath.Set(res.Path)
			a.openVideoSource(res.Path, true)
			if res.Duration > res.Budget {
				c.Toast(fmt.Sprintf("预览重建耗时 %.1fs，超过 %.1fs 预算", res.Duration.Seconds(), res.Budget.Seconds()))
			}
		})
	}()
}

// openVideoSource 把单个 VideoPlayer 切到新的媒体源并尽量保留播放位置/状态。
// 这是统一播放的关键：画面和配音来自同一个媒体会话，不存在双时钟纠偏。
func (a *app) openVideoSource(path string, preserve bool) {
	if path == "" {
		return
	}
	if path == a.playerPath && a.player.Peek() != nil {
		return
	}
	var pos time.Duration
	wasPlaying := false
	if preserve {
		if p := a.player.Peek(); p != nil {
			pos = p.Position()
			wasPlaying = p.Playing()
		}
	}
	// 切源前先停独立试听，保证同一时刻只有一路声音。
	a.closeAudioPlayer()
	a.closePlayerForSwitch()
	a.playerPath = path
	p, err := video.Open(path)
	if err != nil {
		ui.Current().Toast("无法打开预览视频：" + err.Error())
		a.playerPath = ""
		return
	}
	// VideoPlayer 一挂上去就自动播放；先暂停，再决定是否恢复。
	p.Pause()
	a.player.Set(p)
	if pos > 0 {
		p.Seek(pos)
	}
	if wasPlaying {
		p.Play()
	}
	a.resetPlayhead()
}

// closePlayerForSwitch 只关闭播放器句柄，不清理预览文件：
// 新预览可能正在使用它自己的文件，清理统一由 closePlayer / Cleanup 完成。
func (a *app) closePlayerForSwitch() {
	if p := a.player.Peek(); p != nil {
		p.Pause()
		p.Close()
		a.player.Set(nil)
	}
	a.playerPath = ""
}

// cancelPreviewBuild 使在途构建作废，供项目关闭/播放器关闭调用。
func (a *app) cancelPreviewBuild() {
	if a.previewCancel != nil {
		a.previewCancel()
		a.previewCancel = nil
	}
	a.previewJob++
	a.previewIdentity = "" // 项目重开时重新调度，不复用上次签名
	a.previewBuilding.Set(false)
}
