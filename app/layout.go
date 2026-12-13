package app

import (
	"DubMan/internal/platform"
	"DubMan/internal/playback"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) view() {
	a.registerShortcuts()
	if a.playback != nil {
		// 控制器状态变化可能来自音频结束回调（非 UI 线程），
		// 用视图构建时捕获的 Context.Post 切回 UI 线程更新镜像信号。
		c := ui.Current()
		a.playback.SetOnChange(func(s playback.Snapshot) {
			c.Post(func() { a.syncPlaybackUI(s) })
		})
	}
	// 主题变化后重建整棵树，让引用语义 token 的样式取到新色值。
	ui.DynamicOn(a.darkMode.Get, func(dark bool) {
		applyPalette(dark)
		ui.Current().SetTheme(appTheme(dark))

		ui.Row().Style(fill, s.Background(canvas)).Children(func() {
			a.rail()
			ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.Overflow(s.Clip), s.Background(canvas)).
				// 内容区用极淡的纵向渐变，避免整屏一片平灰。
				Draw(func(p *ui.Painter, r ui.Rect) {
					p.FillGradient(r, ui.LinearGradient{From: canvasTop, To: canvas, Angle: 180}, 0)
				}).
				Children(func() {
					ui.Box().Style(s.Grow(1), s.Height(s.Fill), s.Overflow(s.Clip)).Children(func() {
						ui.Show(func() bool { return a.openID.Get() != "" }, a.workspace, a.pages)
					})
				})
		})

		a.cloneDialog()
		a.modelDialog()
		a.recognizeDialog()
		a.voiceDetailDialog()
		a.voiceDeleteDialog()
		a.projectDeleteDialog()
		a.projectInfoDialog()
		a.hydrateVoicePeaks()
	})
}

// engineBanner 是引擎不可用时的提示条：跟在页头白带下面，属于内容画布的一条细提示，
// 不占用窗口顶部的标题带（否则页头会被顶得很高，看起来像多了一层错位的 header）。
func (a *app) engineBanner() {
	ui.Show(func() bool {
		status := a.engineState.Get()
		return status == "unsupported" || status == "engineMissing"
	}, func() {
		ui.Row().
			Style(s.Padding(7, 36), s.Gap(9), s.Align(s.Center), s.NoShrink(true),
				s.Background(warnSurface), s.BorderWidth(0, 0, 1, 0), s.BorderColor(rule)).
			Children(func() {
				ui.Icon(icoInfo).Style(s.Width(14), s.Height(14), s.TextColor(warnInk))
				ui.Text(func() string { return a.engineError.Get() }).
					Style(s.Grow(1), s.FontSize(fsCaption), s.TextColor(warnInk))
				ui.Button("查看设置").OnClick(func() { a.goPage(pageSettings) }).
					Style(s.Padding(5, 9), s.FontSize(fsMicro), s.TextColor(warnInk))
			})
	})
}

// rail 是左侧浅灰导航栏（微信式）：品牌 + 主任务 + 设置 + 头像。
// 96px 的宽度是为了让菜单文案能写全（文本转语音 / 视频改音色），不用缩写。
// 窗口隐藏了系统标题栏，红绿灯浮在最上方，所以这里要把顶部让开；
// 让开多少会随全屏与窗口样式变化，用 DynamicOn 跟着重建。
func (a *app) rail() {
	ui.DynamicOn(func() ui.TitleBar { return ui.Current().TitleBar().Get() }, func(bar ui.TitleBar) {
		// 红绿灯占的标题带高度是 btnHeight + 2*Y ≈ 44px；
		// 内容从标题带正下方开始，品牌块与三个按钮上下对齐、不重叠。
		top := bar.Bottom + 16
		if top < 44 {
			top = 44
		}

		ui.Column().
			Style(
				s.Width(96), s.Height(s.Fill),
				s.Background(rail),
				s.Align(s.Center),
				s.PaddingTop(top), s.PaddingBottom(16),
				s.Gap(4),
				s.NoShrink(true),
			).
			// 空白处可以拖动窗口；导航项本身可点，不会被当成拖动区。
			DragWindow().
			Draw(func(p *ui.Painter, r ui.Rect) {
				p.Line(r.X+r.W-0.5, r.Y, r.X+r.W-0.5, r.Y+r.H, 1, railEdge)
			}).
			Children(func() {
				// 品牌标记
				ui.Box().
					Style(
						s.Width(40), s.Height(40), s.Radius(13),
						s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
						s.Shadow(s.BoxShadow{Y: 2, Blur: 8, Color: s.RGBA(6, 180, 94, 0.25)}),
					).
					Draw(func(p *ui.Painter, r ui.Rect) {
						p.FillGradient(r, ui.LinearGradient{From: brandFrom, To: brandTo, Angle: 145, Oklab: true}, 13)
					}).
					Children(func() {
						ui.Icon(icoBrand).Style(s.Width(22), s.Height(22), s.TextColor(s.RGB(255, 255, 255)))
					})

				ui.Box().Style(s.Height(20))

				// 顺序按首次使用路径：先有声音，才谈得上转语音与改音色；
				// 「项目」是需要手动加台词的进阶路径，放在主任务之后。
				a.navItem(pageVoices, icoWave, "声音库")
				a.navItem(pageTTS, icoText, "文本转语音")
				a.navItem(pageDub, icoVoiceSwap, "视频改音色")
				a.navItem(pageProjects, icoFilm, "视频配音")

				ui.Box().Style(s.Grow(1))
				ui.Box().Style(s.Width(44), s.Height(1), s.Background(railEdge), s.NoShrink(true))
				ui.Box().Style(s.Height(10))

				a.navItem(pageSettings, icoGear, "应用设置")
				ui.Box().Style(s.Height(8))

				ui.Box().
					Style(
						s.Width(34), s.Height(34), s.Radius(17),
						s.Background(railHi), s.BorderWidth(1), s.BorderColor(railEdge),
						s.Align(s.Center), s.Justify(s.Center),
					).
					Children(func() {
						ui.Text("咔").Style(s.FontSize(fsBody), s.FontWeight(s.Semibold), s.TextColor(railAvatar))
					})
			})
	})
}

func (a *app) navItem(idx int, svg *ui.SVG, label string) {
	hover := ui.NewSignal(false)
	ui.Column().
		Style(
			s.Width(84), s.Height(54), s.Gap(3), s.Radius(12),
			s.Align(s.Center), s.Justify(s.Center),
			s.Cursor(s.CursorPointer),
			s.Dynamic(func() s.Attr {
				if a.page.Get() == idx {
					return s.Of(s.Background(navActive), s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: s.RGBA(0, 0, 0, 0.08)}))
				}
				if hover.Get() {
					return s.Background(navHover)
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
					return s.TextColor(railIcon)
				}),
			)
			ui.Text(label).Style(
				s.FontSize(fsMicro),
				s.Dynamic(func() s.Attr {
					if a.page.Get() == idx {
						return s.Of(s.TextColor(railText), s.FontWeight(s.Semibold))
					}
					return s.Of(s.TextColor(railIcon2), s.FontWeight(s.Regular))
				}),
				s.NoWrap(true),
			)
		})
}

// pageHeader 是所有页面统一的页头：只有大标题 + 右侧操作，不放描述行。
// 描述会让标题带变高一截，跟左上角红绿灯错位，也让整页看起来多了一层 header。
// 页头同时是窗口拖动区（其中的按钮仍然可点）。
func (a *app) pageHeader(title string, right func()) {
	a.pageHeaderEl(func() {
		ui.Text(title).Style(h1)
	}, right)
}

// pageHeaderEl 的标题由调用方给，用于带标签（如 BETA）的页头。
// 页头是独立的一条白带：白底 + 底部分隔线，把「标题区」和下面的「内容画布」分开，
// 避免整页看上去是一整块灰。整条同时是窗口拖动区（里面的按钮仍然可点）。
// 这条 Row 撑满白带宽度：标题贴左、右侧操作贴右，窗口再宽也靠边；
// 不做 MaxWidth 居中（宽窗口下会把标题漂到中间、按钮推离右缘）。
// 顶部不需要给标题栏留白：红绿灯只在左侧导航栏上方，内容区从窗口顶端就能用。
func (a *app) pageHeaderEl(title func(), right func()) {
	ui.Box().
		Style(
			s.Width(s.Fill), s.NoShrink(true),
			s.Background(card),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(rule),
		).
		DragWindow().
		Children(func() {
			ui.Row().
				Style(
					s.Width(s.Fill),
					s.Padding(13, 36, 12, 36),
					s.Align(s.Center), s.Justify(s.SpaceBetween),
					s.Gap(20),
				).
				Children(func() {
					ui.Row().Style(s.Gap(9), s.Align(s.Center), s.Grow(1)).Children(title)
					if right != nil {
						right()
					}
				})
		})
	a.engineBanner()
}

// pages 是不在项目内时的内容。

func (a *app) pages() {
	ui.DynamicOn(func() int {
		if a.openID.Get() != "" {
			return pageTTS
		}
		return a.page.Get()
	}, func(p int) {
		switch p {
		case pageProjects:
			a.projectsPage()
		case pageVoices:
			a.voicesPage()
		case pageSettings:
			a.settingsPage()
		case pageTTS:
			a.ttsPage()
		case pageDub:
			a.dubPage()
		}
	})
}

func platformEngineDir() string { return platform.ResolveEngineDir() }
