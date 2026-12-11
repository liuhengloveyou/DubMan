package app

import (
	"DubMan/internal/model"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) stage() {
	ui.ScrollView().Style(s.Grow(1), s.Height(s.Fill)).Children(func() {
		ui.Column().
			Style(s.Padding(16, 18, 18, 18), s.Gap(12), s.Width(s.Fill), s.AlignSelf(s.Center), s.MaxWidth(760)).
			Children(func() {
				a.screen()
				a.transport()
				a.timeline()
			})
	})
}

func (a *app) transport() {
	ui.Row().Style(s.Gap(10), s.Align(s.Center), s.PaddingX(2)).Children(func() {
		ui.Button("").
			Label("播放或暂停").
			OnClick(a.togglePlay).
			Style(
				s.Width(32), s.Height(32), s.Radius(16), s.Padding(0),
				s.Background(ink), s.Align(s.Center), s.Justify(s.Center),
			).
			Children(func() {
				ui.Icon(func() *ui.SVG {
					if a.playingNow() {
						return icoPause
					}
					return icoPlay
				}).Style(s.Width(14), s.Height(14), s.TextColor(s.RGB(255, 255, 255)))
			})
		ui.Text(func() string {
			p := a.currentGet()
			return model.FmtClock(a.position()) + " / " + model.FmtClock(p.Duration)
		}).Style(s.FontSize(fsMicro), s.FontWeight(s.Medium), s.TextColor(ink2), s.NoWrap(true))
		ui.Box().Style(s.Grow(1))
		ui.Text("播放视频原声；配音样本可在右侧台词面板试听。").
			Style(s.FontSize(fsMicro), s.TextColor(ink3))
	})
}
