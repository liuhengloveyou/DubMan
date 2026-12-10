package app

import (
	"DubMan/internal/platform"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) view() {
	ui.Current().SetTheme(appTheme())

	ui.Row().Style(fill, s.Background(canvas)).Children(func() {
		a.rail()
		ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.Overflow(s.Clip)).Children(func() {
			ui.Show(func() bool {
				status := a.engineState.Get()
				return status == "unsupported" || status == "engineMissing"
			}, func() {
				ui.Row().Style(s.Padding(9, 14), s.Gap(10), s.Align(s.Center), s.Background(accentSoft)).
					Children(func() {
						ui.Text(func() string { return a.engineError.Get() }).
							Style(s.Grow(1), s.FontSize(10.5), s.TextColor(accentInk))
						ui.Button("查看设置").OnClick(func() { a.goPage(2) }).
							Style(s.Padding(6, 9), s.FontSize(10), s.TextColor(accentInk))
					})
			})
			ui.Box().Style(s.Grow(1), s.Height(s.Fill), s.Overflow(s.Clip)).Children(func() {
				ui.Show(func() bool { return a.openID.Get() != "" }, a.workspace, a.pages)
			})
		})
	})

	a.cloneDialog()
	a.modelDialog()
	a.voiceDetailDialog()
	a.voiceDeleteDialog()
	a.hydrateVoicePeaks()
}

// rail 是左侧深色图标栏。

func (a *app) rail() {
	ui.Column().
		Style(
			s.Width(72), s.Height(s.Fill),
			s.Background(rail),
			s.Align(s.Center),
			s.PaddingTop(14), s.PaddingBottom(14),
			s.Gap(6),
			s.NoShrink(true),
		).
		Children(func() {
			ui.Box().
				Style(s.Width(38), s.Height(38), s.Radius(11), s.Background(accent), s.Align(s.Center), s.Justify(s.Center)).
				Children(func() {
					ui.Icon(icoBrand).Style(s.Width(23), s.Height(23), s.TextColor(s.RGB(255, 255, 255)))
				})
			ui.Box().Style(s.Height(10))
			a.navItem(0, icoFilm, "项目")
			ui.Box().Style(s.Height(10))
			a.navItem(1, icoWave, "声音库")
			ui.Box().Style(s.Height(10))
			a.navItem(3, icoText, "转语音")
			ui.Box().Style(s.Grow(1))
			a.navItem(2, icoGear, "设置")
			ui.Box().Style(s.Height(8))
			ui.Box().
				Style(s.Width(32), s.Height(32), s.Radius(16), s.Background(railHi), s.Align(s.Center), s.Justify(s.Center)).
				Children(func() {
					ui.Text("咔").Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Hex("#D7DBE4")))
				})
		})
}

func (a *app) navItem(idx int, svg *ui.SVG, label string) {
	hover := ui.NewSignal(false)
	ui.Column().
		Style(
			s.Width(56), s.PaddingY(6), s.Gap(3), s.Radius(10),
			s.Align(s.Center),
			s.Cursor(s.CursorPointer),
			s.Dynamic(func() s.Attr {
				if a.page.Get() == idx {
					return s.Background(railHi)
				}
				if hover.Get() {
					return s.Background(s.Hex("#1B1E27"))
				}
				return s.Attr{}
			}),
		).
		OnHover(func(in bool) { hover.Set(in) }).
		OnClick(func() { a.goPage(idx) }).
		Children(func() {
			ui.Icon(svg).Style(
				s.Width(19), s.Height(19),
				s.Dynamic(func() s.Attr {
					if a.page.Get() == idx {
						return s.TextColor(accent)
					}
					return s.TextColor(s.Hex("#828A9B"))
				}),
			)
			ui.Text(label).Style(
				s.FontSize(9.5),
				s.Dynamic(func() s.Attr {
					if a.page.Get() == idx {
						return s.TextColor(s.Hex("#F2F3F6"))
					}
					return s.TextColor(s.Hex("#767E8E"))
				}),
				s.NoWrap(true),
			)
		})
}

// pages 是不在项目内时的内容。

func (a *app) pages() {
	ui.DynamicOn(func() int {
		if a.openID.Get() != "" {
			return 3
		}
		return a.page.Get()
	}, func(p int) {
		switch p {
		case 0:
			a.projectsPage()
		case 1:
			a.voicesPage()
		case 2:
			a.settingsPage()
		case 3:
			a.ttsPage()
		}
	})
}

func platformEngineDir() string { return platform.ResolveEngineDir() }
