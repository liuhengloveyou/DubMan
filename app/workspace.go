package app

import (
	"fmt"

	"DubMan/internal/model"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
)

func (a *app) workspace() {
	ui.Watch(func() float64 {
		player := a.player.Get()
		if player == nil {
			return 0
		}
		return player.Duration().Seconds()
	}, func(duration, _ float64) {
		if duration <= 0 {
			return
		}
		current, ok := findProject(a.projects.Peek(), a.openID.Peek())
		if !ok || current.Duration == duration {
			return
		}
		a.update(func(p *project) { p.Duration = duration })
	})

	ui.Column().Style(fill, s.Background(canvas)).Children(func() {
		a.workspaceTop()
		ui.Row().Style(s.Grow(1), s.Height(s.Fill), s.Overflow(s.Clip)).Children(func() {
			a.speakerPanel()
			a.stage()
			a.inspector()
		})
	})

	ui.Shortcut(0, ui.KeyEscape, func() {
		a.selLine.Set(0)
		a.selSpeaker.Set("")
	})
	ui.Shortcut(0, ui.KeySpace, a.togglePlay)
}

// ---------- 顶栏与步骤 ----------

func (a *app) workspaceTop() {
	ui.Row().
		Style(
			s.Height(60), s.Padding(0, 14, 0, 10),
			s.Background(card),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(rule),
			s.Align(s.Center), s.Gap(12),
			s.NoShrink(true),
		).
		Children(func() {
			ghostIconButton("返回项目", icoBack, a.closeProject)

			ui.Column().Style(s.Gap(1), s.MaxWidth(280)).Children(func() {
				ui.Text(func() string { return a.currentGet().Name }).
					Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(ink), s.MaxLines(1), s.Ellipsis("…"))
				ui.Text(func() string {
					p := a.currentGet()
					return fmt.Sprintf("%s · %d 位说话人 · %s", p.Video, len(p.Speakers), model.FmtDuration(p.Duration))
				}).Style(s.FontSize(10.5), s.TextColor(ink3), s.MaxLines(1), s.Ellipsis("…"))
			})

			ui.Box().Style(s.Grow(1))

			a.stepBar()

			ui.Box().Style(s.Grow(1))

			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Show(func() bool { return a.generating.Get() }, func() {
					ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
						ui.Spinner().Style(s.Width(13), s.Height(13))
						ui.Text("正在生成").Style(s.FontSize(11), s.TextColor(ink2))
						ui.Button("取消").OnClick(a.cancelGeneration).
							Style(s.Padding(5, 8), s.FontSize(10), s.TextColor(badCol))
					})
				})
				ui.PrimaryButton("").
					Label("记录导出位置").
					Disabled(func() bool { return !a.currentGet().AllReady() || a.generating.Get() }).
					Tooltip(func() string {
						p := a.currentGet()
						if p.AllReady() {
							return "只记录选择的路径，不会混音或生成视频文件"
						}
						if len(p.Lines) == 0 {
							return "先添加台词并生成配音"
						}
						return fmt.Sprintf("还有 %d 句没有生成", len(p.Lines)-p.ReadyLines())
					}).
					OnClick(a.exportVideo).
					Style(s.PaddingX(15), s.PaddingY(8), s.Radius(9), s.Gap(7), s.FontSize(12.5), s.FontWeight(s.Semibold)).
					Children(func() {
						ui.Icon(icoExport).Style(s.Width(15), s.Height(15))
						ui.Text("记录导出位置").Style(s.NoWrap(true))
					})
			})
		})
}

// stepBar 展示添加台词、选择声音、生成配音和导出四步。

func (a *app) stepBar() {
	stepOn := func(i int) bool {
		p := a.currentGet()
		switch i {
		case 0:
			return len(p.Speakers) > 0 && len(p.Lines) > 0
		case 1:
			return p.AllVoiced()
		case 2:
			return p.AllReady()
		default:
			return p.Exported
		}
	}
	current := func() int {
		p := a.currentGet()
		switch {
		case len(p.Speakers) == 0 || len(p.Lines) == 0:
			return 0
		case !p.AllVoiced():
			return 1
		case !p.AllReady():
			return 2
		case !p.Exported:
			return 3
		default:
			return 3
		}
	}
	labels := []string{"添加台词", "选声音", "生成", "记录路径"}

	ui.Row().Style(s.Align(s.Center), s.Gap(0)).Children(func() {
		for i, label := range labels {
			if i > 0 {
				ui.Box().
					Style(s.Width(26), s.Height(1.5), s.Background(rule), s.AlignSelf(s.Center), s.MarginX(5)).
					Children(func() {
						ui.Box().Style(
							s.Width(func() float32 {
								if stepOn(i) {
									return 26
								}
								return 0
							}),
							s.Height(s.Fill),
							s.Background(okCol),
						)
					})
			}
			ui.Row().
				Style(s.Gap(6), s.Align(s.Center), s.PaddingX(4), s.PaddingY(3), s.Radius(7)).
				Children(func() {
					ui.Box().
						Style(
							s.Width(19), s.Height(19), s.Radius(10),
							s.Align(s.Center), s.Justify(s.Center),
							s.Dynamic(func() s.Attr {
								switch {
								case stepOn(i):
									return s.Background(okCol)
								case current() == i:
									return s.Background(accent)
								default:
									return s.Background(line2)
								}
							}),
						).
						Children(func() {
							ui.Show(func() bool { return stepOn(i) }, func() {
								ui.Icon(icoCheck).Style(s.Width(11), s.Height(11), s.TextColor(s.RGB(255, 255, 255)))
							}, func() {
								ui.Text(fmt.Sprintf("%d", i+1)).Style(
									s.FontSize(10), s.FontWeight(s.Bold),
									s.Dynamic(func() s.Attr {
										if current() == i {
											return s.TextColor(s.RGB(255, 255, 255))
										}
										return s.TextColor(ink3)
									}),
								)
							})
						})
					ui.Text(label).Style(
						s.FontSize(11),
						s.Dynamic(func() s.Attr {
							switch {
							case stepOn(i):
								return s.TextColor(ink)
							case current() == i:
								return s.TextColor(ink)
							default:
								return s.TextColor(ink3)
							}
						}),
						s.NoWrap(true),
					)
				})
		}
	})
}

// ---------- 左侧：说话人 ----------
