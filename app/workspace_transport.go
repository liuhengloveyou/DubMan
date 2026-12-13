package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) stage() {
	// 视频预览区不滚动：窗口里只让台词列表和时间线有自己的滚动，
	// 画面尺寸按剩余空间收缩，避免主工作区右侧再挂一条滚动条。
	ui.Box().
		Style(s.Grow(1), s.Height(s.Fill), s.Overflow(s.Clip)).
		Children(func() {
			ui.Column().
				Style(
					s.Padding(16, 18, 18, 18), s.Gap(12),
					s.Width(s.Fill), s.Height(s.Fill),
					s.AlignSelf(s.Center), s.MaxWidth(760),
				).
				Children(func() {
					a.screen()
				})
		})
}

// playButton 是时间线面板里的播放/暂停按钮。
func (a *app) playButton() ui.Element {
	return ui.Button("").
		Label("播放或暂停").
		Tooltip("播放或暂停").
		OnClick(a.togglePlay).
		Style(
			s.Width(30), s.Height(30), s.Radius(15), s.Padding(0),
			s.Background(videoBg), s.BorderWidth(0),
			// 按钮默认 Hover 会把背景刷成浅色，白色图标会糊成一片；
			// 这里显式给出深色底上的品牌绿反馈，光标悬停时依然清晰。
			s.Hover(s.Background(accent)),
			s.Pressed(s.Background(brandTo)),
			s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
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
