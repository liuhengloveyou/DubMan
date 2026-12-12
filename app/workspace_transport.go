package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) stage() {
	ui.ScrollView().Style(s.Grow(1), s.Height(s.Fill)).Children(func() {
		ui.Column().
			Style(s.Padding(16, 18, 18, 18), s.Gap(12), s.Width(s.Fill), s.AlignSelf(s.Center), s.MaxWidth(760)).
			Children(func() {
				a.screen()
			})
	})
}

// playButton 是时间线面板里的播放/暂停按钮。
func (a *app) playButton() ui.Element {
	return ui.Button("").
		Label("播放或暂停").
		OnClick(a.togglePlay).
		Style(
			s.Width(30), s.Height(30), s.Radius(15), s.Padding(0),
			s.Background(ink), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		).
		Children(func() {
			ui.Icon(func() *ui.SVG {
				if a.playingNow() {
					return icoPause
				}
				return icoPlay
			}).Style(s.Width(13), s.Height(13), s.TextColor(s.RGB(255, 255, 255)))
		})
}
