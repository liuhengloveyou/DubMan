package app

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"DubMan/internal/model"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
)

// 右侧「台词与角色」面板：上方是角色标签，下面是一句一行、可直接改文字和时间的台词表。
// 声音跟着角色走，选中某个角色时就在面板顶部给它选声音。

const (
	scriptPanelW = 392 // 面板宽度：够放时间轴、角色和操作按钮
	scriptRowH   = 134 // 每行高度固定，滚动定位时按这个值算位置
	scriptRowGap = 8
)

func (a *app) scriptPanel() {
	ui.Column().
		Style(
			s.Width(scriptPanelW), s.Height(s.Fill),
			s.Background(card),
			s.BorderWidth(0, 0, 0, 1), s.BorderColor(rule),
			s.NoShrink(true),
		).
		Children(func() {
			a.scriptHeader()
			a.roleTabs()
			ui.Divider().Style(s.Background(rule))
			ui.DynamicOn(a.scriptRole.Get, func(role string) {
				sp, ok := a.currentPeek().Speaker(role)
				if role != "all" && !ok {
					// 角色被删掉后按全部显示，不让面板空白。
					a.scriptAllHeader()
					a.scriptRows("all")
					return
				}
				if role == "all" {
					a.scriptAllHeader()
				} else {
					a.scriptRoleHeader(sp)
				}
				a.scriptRows(role)
			})
		})
}

func (a *app) scriptHeader() {
	ui.Row().
		Style(s.Padding(14, 14, 8, 12), s.Align(s.Center), s.Gap(8)).
		Children(func() {
			ui.Text("台词与角色").
				Style(s.FontSize(fsBody), s.FontWeight(s.Semibold), s.TextColor(ink))
			ui.Text(func() string { return fmt.Sprintf("%d", len(a.currentGet().Lines)) }).
				Style(s.FontSize(fsCaption), s.TextColor(ink3))
			ui.Box().Style(s.Grow(1))
			pill("编辑模式", ink3, line2)
		})
}

// roleTabs 横排展示「全部」和每个角色；点标签切换下方台词。
func (a *app) roleTabs() {
	ui.Box().
		Style(s.Width(s.Fill), s.Overflow(s.ScrollX), s.Padding(0, 12, 4, 10)).
		Children(func() {
			ui.Row().Style(s.Gap(6), s.NoWrap(true)).Children(func() {
				a.roleTab("全部", "all")
				ui.For(
					func() []speaker { return a.currentGet().Speakers },
					func(sp speaker) string { return sp.ID },
					func(sp speaker) { a.roleTab(sp.Name, sp.ID) },
				)
			})
		})
}

func (a *app) roleTab(label, sid string) {
	active := func() bool { return a.scriptRole.Get() == sid }
	hover := ui.NewSignal(false)
	ui.Row().
		Role(ui.RoleButton).
		Focusable().
		Label(label).
		OnHover(func(in bool) { hover.Set(in) }).
		OnClick(func() {
			a.scriptRole.Set(sid)
			if sid == "all" {
				a.selSpeaker.Set("")
			} else {
				a.selSpeaker.Set(sid)
			}
		}).
		Style(
			s.PaddingX(9), s.PaddingY(5), s.Radius(999), s.Gap(5),
			s.Align(s.Center), s.Cursor(s.CursorPointer), s.NoShrink(true),
			s.Dynamic(func() s.Attr {
				if active() {
					return s.Of(s.Background(accentSoft), s.BorderWidth(1), s.BorderColor(okBorder))
				}
				if hover.Get() {
					return s.Of(s.Background(surfaceHover), s.BorderWidth(1), s.BorderColor(rule))
				}
				return s.Of(s.Background(card), s.BorderWidth(1), s.BorderColor(rule))
			}),
		).
		Children(func() {
			ui.Show(func() bool { return sid != "all" }, func() {
				ui.Box().
					Style(
						s.Width(6), s.Height(6), s.Radius(3), s.NoShrink(true),
						s.Dynamic(func() s.Attr {
							return s.Background(speakerColor(a.speakerGet(sid).Color))
						}),
					)
			})
			ui.Text(func() string { return label }).
				Style(
					s.FontSize(fsMicro), s.MaxLines(1), s.NoWrap(true),
					s.Dynamic(func() s.Attr {
						if active() {
							return s.Of(s.TextColor(accentInk), s.FontWeight(s.Semibold))
						}
						return s.Of(s.TextColor(ink2), s.FontWeight(s.Medium))
					}),
				)
			ui.Text(func() string {
				p := a.currentGet()
				if sid == "all" {
					return fmt.Sprintf("%d", len(p.Lines))
				}
				n, _ := speakerStats(p, sid)
				return fmt.Sprintf("%d", n)
			}).Style(
				s.FontSize(fsMicro),
				s.Dynamic(func() s.Attr {
					if active() {
						return s.TextColor(accentInk)
					}
					return s.TextColor(ink3)
				}),
			)
		})
}

// scriptAllHeader 是「全部」视角下的概览与添加入口。
func (a *app) scriptAllHeader() {
	ui.Column().Style(s.Padding(0, 12, 8, 12), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Column().Style(s.Gap(1), s.Grow(1)).Children(func() {
				ui.Text("全部台词").
					Style(s.FontSize(fsCaption), s.FontWeight(s.Semibold), s.TextColor(ink))
				ui.Text(func() string {
					p := a.currentGet()
					ready := p.ReadyLines()
					if len(p.Speakers) == 0 {
						return "先添加角色，再写台词"
					}
					return fmt.Sprintf("%d 句 · %d 位角色 · %d 句已生成", len(p.Lines), len(p.Speakers), ready)
				}).Style(s.FontSize(fsMicro), s.TextColor(ink3))
			})
			ghostIconButton("添加角色", icoUser, a.addSpeaker)
			secondaryWithIcon("添加台词", icoPlus, a.addLine).
				Style(s.PaddingX(9), s.PaddingY(5), s.FontSize(fsMicro), s.NoShrink(true))
		})
		ui.Show(func() bool { return len(a.currentGet().Speakers) > 0 && !a.currentGet().AllVoiced() }, func() {
			ui.Text(func() string {
				p := a.currentGet()
				return fmt.Sprintf("%d 位角色还没选声音；点上方角色标签去设置。", len(p.Speakers)-p.VoicedSpeakers())
			}).Style(s.FontSize(fsMicro), s.TextColor(warnInk))
		})
	})
}

// scriptRoleHeader 是单个角色视角：改名、看统计、设置声音、单独添加台词。
func (a *app) scriptRoleHeader(sp speaker) {
	ln := a.currentPeek()
	current, _ := ln.Speaker(sp.ID)
	name := ui.NewSignal(current.Name)
	ui.Watch(name.Get, func(v, _ string) {
		v = strings.TrimSpace(v)
		if v == "" {
			return
		}
		if cur, ok := a.currentPeek().Speaker(sp.ID); ok && cur.Name == v {
			return
		}
		a.updateSpeaker(sp.ID, func(x *speaker) { x.Name = v })
	})

	ui.Column().Style(s.Padding(0, 12, 8, 12), s.Gap(9)).Children(func() {
		ui.Row().Style(s.Gap(9), s.Align(s.Center)).Children(func() {
			avatarLive(func() string { return a.speakerGet(sp.ID).Name }, sp.Color, 34)
			ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
				ui.TextInput(name).
					Placeholder("角色名字").
					Label("角色名字").
					Style(
						s.Width(s.Fill), s.FontSize(fsBody), s.FontWeight(s.Semibold),
						s.Padding(3, 6), s.Radius(7), s.BorderWidth(1), s.BorderColor(rule),
					)
				ui.Text(func() string {
					p := a.currentGet()
					n, d := speakerStats(p, sp.ID)
					ready := 0
					for _, line := range p.Lines {
						if line.SpeakerID == sp.ID && line.Status == takeReady {
							ready++
						}
					}
					return fmt.Sprintf("%d 句 · %d 已生成 · %s", n, ready, model.FmtDuration(d))
				}).Style(s.FontSize(fsMicro), s.TextColor(ink3))
			})
			secondaryWithIcon("添加台词", icoPlus, a.addLine).
				Style(s.PaddingX(9), s.PaddingY(5), s.FontSize(fsMicro), s.NoShrink(true))
		})

		a.scriptVoiceRow(sp.ID)
	})
}

// scriptVoiceRow 把声音绑定在角色上：选声音、试听、克隆都围绕当前角色。
func (a *app) scriptVoiceRow(sid string) {
	voiced := func() bool { return a.speakerGet(sid).VoiceID != "" }
	ui.Show(voiced, func() {
		ui.Row().
			Style(
				s.Padding(7, 8), s.Gap(8), s.Align(s.Center), s.Radius(9),
				s.Background(surfaceSubtle), s.BorderWidth(1), s.BorderColor(rule),
			).
			Children(func() {
				ui.Box().
					Style(
						s.Width(28), s.Height(28), s.Radius(9), s.NoShrink(true),
						s.Align(s.Center), s.Justify(s.Center),
						s.Dynamic(func() s.Attr {
							v, ok := a.findVoice(a.speakerGet(sid).VoiceID)
							if !ok {
								return s.Background(line2)
							}
							return s.Background(speakerColor(v.Color))
						}),
					).
					Children(func() {
						ui.Icon(icoWave).Style(s.Width(14), s.Height(14), s.TextColor(s.RGB(255, 255, 255)))
					})
				ui.Column().Style(s.Gap(1), s.Grow(1)).Children(func() {
					ui.Text(func() string {
						v, _ := a.findVoice(a.speakerGet(sid).VoiceID)
						return v.Name
					}).Style(s.FontSize(fsCaption), s.FontWeight(s.Medium), s.TextColor(ink), s.MaxLines(1), s.Ellipsis("…"))
					ui.Text(func() string {
						v, _ := a.findVoice(a.speakerGet(sid).VoiceID)
						return v.Desc
					}).Style(s.FontSize(fsMicro), s.TextColor(ink3), s.MaxLines(1), s.Ellipsis("…"))
				})
				ghostIconButton("试听这个声音", icoPlay, func() {
					v, _ := a.findVoice(a.speakerGet(sid).VoiceID)
					a.playAudio(v.SamplePath, "声音样本")
				})
				ui.Box().Style(s.Width(88)).Children(func() { a.changeVoiceButton(sid) })
			})
	}, func() {
		a.changeVoiceButton(sid)
	})

	ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
		secondaryWithIcon("克隆新声音", icoMic, func() { a.startClone(sid) }).
			Style(s.PaddingX(9), s.PaddingY(5), s.FontSize(fsMicro))
		ui.Text("声音属于角色，这一角色的所有台词都会使用它。").
			Style(s.FontSize(fsMicro), s.TextColor(ink3), s.Grow(1), s.MaxLines(2), s.LineHeight(1.4))
	})
}

// scriptRows 只渲染当前角色标签下的台词；按开始时间排序，时间轴与表格顺序一致。
func (a *app) scriptRows(role string) {
	ui.ScrollView().
		Style(s.Grow(1)).
		TrackScroll(a.scriptScroll).
		Children(func() {
			ui.Column().Style(s.Padding(0, 12, 14, 12), s.Gap(scriptRowGap)).Children(func() {
				ui.For(
					func() []int { return a.scriptLineIDs(role) },
					func(id int) string { return strconv.Itoa(id) },
					func(id int) { a.scriptRow(id, role) },
				)
				ui.Show(func() bool { return len(a.scriptLineIDs(role)) == 0 }, func() {
					a.scriptEmpty(role)
				})
			})
		})
}

func (a *app) scriptEmpty(role string) {
	ui.Column().
		Style(s.Padding(22, 16), s.Gap(8), s.Align(s.Center), s.Justify(s.Center)).
		Children(func() {
			ui.Box().
				Style(s.Width(38), s.Height(38), s.Radius(19), s.Background(canvas), s.Align(s.Center), s.Justify(s.Center)).
				Children(func() {
					ui.Icon(icoText).Style(s.Width(17), s.Height(17), s.TextColor(ink3))
				})
			ui.Text(func() string {
				if len(a.currentGet().Speakers) == 0 {
					return "还没有角色"
				}
				if role == "all" {
					return "还没有台词"
				}
				return "这位角色还没有台词"
			}).Style(s.FontSize(fsCaption), s.FontWeight(s.Medium), s.TextColor(ink2), s.TextAlign(s.Center))
			ui.Text(func() string {
				if len(a.currentGet().Speakers) == 0 {
					return "先添加一个角色，再给它选声音、写台词。"
				}
				return "点「添加台词」写第一句；时间可以在每句的时间按钮里改。"
			}).Style(s.FontSize(fsMicro), s.TextColor(ink3), s.TextAlign(s.Center), s.LineHeight(1.45))
			ui.Show(func() bool { return len(a.currentGet().Speakers) == 0 }, func() {
				secondaryWithIcon("添加角色", icoUser, a.addSpeaker)
			})
		})
}

// scriptRow 是一句台词的内联编辑器：状态、角色、时间、文字和句子级操作都在一行里。
func (a *app) scriptRow(id int, role string) {
	initial, ok := a.currentPeek().LineByID(id)
	if !ok {
		return
	}
	text := ui.NewSignal(initial.Text)
	ui.Watch(text.Get, func(v, _ string) {
		current, ok := a.currentPeek().LineByID(id)
		if !ok || current.Text == v {
			return
		}
		a.updateLine(id, func(ln *line) { ln.Text = v })
	})
	// 台词在别处被改写（例如按播放头拆分）时，让输入框跟着模型走；
	// 自己打字时两边本来就一致，不会打断光标。
	ui.Watch(func() string { return a.lineGet(id).Text }, func(v, _ string) {
		if text.Peek() != v {
			text.Set(v)
		}
	})

	hover := ui.NewSignal(false)
	selected := func() bool { return a.selLine.Get() == id }
	playing := func() bool { return a.nowLine.Get() == id }
	newline := func() line { return a.lineGet(id) }

	ui.Column().
		Style(
			s.Height(scriptRowH), s.Padding(9), s.Gap(5), s.Radius(10),
			s.BorderWidth(1), s.Cursor(s.CursorPointer), s.Overflow(s.Clip),
			s.Dynamic(func() s.Attr {
				switch {
				case selected():
					return s.Of(s.BorderColor(accent), s.Background(accentSoft), s.BorderWidth(1.4))
				case playing():
					return s.Of(s.BorderColor(okBorder), s.Background(okSurface))
				case hover.Get():
					return s.Of(s.BorderColor(ruleStrong), s.Background(surfaceSubtle))
				default:
					return s.Of(s.BorderColor(rule), s.Background(card))
				}
			}),
		).
		OnHover(func(in bool) { hover.Set(in) }).
		OnClick(func() { a.selectLine(id) }).
		Children(func() {
			// 状态与角色：点这一段把播放头移到这句。
			ui.Row().Style(s.Height(21), s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Row().
					Style(s.Gap(5), s.Align(s.Center), s.Cursor(s.CursorPointer), s.NoShrink(true)).
					Tooltip("定位到这一句").
					OnClick(func() { a.selectLine(id) }).
					Children(func() {
						ui.Text(fmt.Sprintf("%02d", id)).
							Style(s.FontSize(fsMicro), s.FontWeight(s.Medium), s.TextColor(ink3), s.NoWrap(true))
						a.scriptStatus(id)
					})
				ui.Show(func() bool { return newline().Status == takeFailed }, func() {
					ui.Text(func() string { return newline().TakeError }).
						Style(s.FontSize(fsMicro), s.TextColor(badCol), s.MaxLines(1), s.Ellipsis("…"), s.Grow(1))
				}, func() {
					ui.Show(func() bool { return role == "all" }, func() {
						a.scriptRoleChip(id)
					})
				})
				ui.Box().Style(s.Grow(1))
				a.scriptTimeButton(id)
			})

			ui.TextArea(text).
				Lines(2, 4).
				Placeholder("输入这句台词…").
				Label("台词内容").
				Style(
					s.Width(s.Fill), s.Height(52), s.MinHeight(0),
					s.FontSize(fsCaption), s.LineHeight(1.5),
					s.Padding(5, 7), s.Radius(8),
					s.BorderWidth(1), s.BorderColor(rule), s.Background(card),
				)

			ui.Row().Style(s.Height(30), s.Gap(3), s.Align(s.Center)).Children(func() {
				a.scriptGenerateButton(id)
				ui.Show(func() bool { return a.lineGet(id).Status == takeReady }, func() {
					ghostIconButton("试听这一句", icoPlay, func() {
						a.playAudio(a.lineGet(id).TakePath, "配音")
					})
				})
				ui.Box().Style(s.Grow(1))
				ghostIconButton("在后面插入一句", icoPlus, func() { a.insertLineAfter(id) })
				ghostIconButton("在播放头处拆分", icoScissors, func() { a.splitLineAtPlayhead(id) })
				ghostIconButton("与上一句合并", icoLink, func() { a.mergeLineWithPrev(id) })
				ghostIconButton("删除这句台词", icoTrash, func() { a.deleteLine(id) })
			})
		})
}

func (a *app) scriptStatus(id int) ui.Element {
	return ui.Box().
		Style(
			s.PaddingX(6), s.PaddingY(2), s.Radius(999), s.NoShrink(true),
			s.Dynamic(func() s.Attr {
				switch a.lineGet(id).Status {
				case takeReady:
					return s.Background(okSurface)
				case takeWorking:
					return s.Background(accentSoft)
				case takeFailed:
					return s.Background(badSurface)
				default:
					return s.Background(line2)
				}
			}),
		).
		Children(func() {
			ui.Text(func() string {
				switch a.lineGet(id).Status {
				case takeReady:
					return "已生成"
				case takeWorking:
					return "生成中"
				case takeFailed:
					return "失败"
				default:
					return "待生成"
				}
			}).Style(
				s.FontSize(fsMicro), s.FontWeight(s.Semibold), s.NoWrap(true),
				s.Dynamic(func() s.Attr {
					switch a.lineGet(id).Status {
					case takeReady:
						return s.TextColor(okInk)
					case takeWorking:
						return s.TextColor(accentInk)
					case takeFailed:
						return s.TextColor(badCol)
					default:
						return s.TextColor(ink3)
					}
				}),
			)
		})
}

func (a *app) scriptRoleChip(id int) ui.Element {
	open := ui.NewSignal(false)
	chip := ui.Row().
		Style(
			s.PaddingX(6), s.PaddingY(2), s.Radius(999), s.Gap(4), s.Align(s.Center),
			s.Cursor(s.CursorPointer), s.NoShrink(true),
			s.Dynamic(func() s.Attr {
				sp := a.speakerGet(a.lineGet(id).SpeakerID)
				c := speakerColor(sp.Color)
				return s.Background(s.RGBA(c.R, c.G, c.B, 0.1))
			}),
		).
		Tooltip("改由其他角色来说").
		OnClick(func() { open.Set(true) }).
		Children(func() {
			ui.Box().
				Style(
					s.Width(5), s.Height(5), s.Radius(3), s.NoShrink(true),
					s.Dynamic(func() s.Attr {
						return s.Background(speakerColor(a.speakerGet(a.lineGet(id).SpeakerID).Color))
					}),
				)
			ui.Text(func() string { return a.speakerGet(a.lineGet(id).SpeakerID).Name }).
				Style(
					s.FontSize(fsMicro), s.MaxLines(1), s.NoWrap(true),
					s.Dynamic(func() s.Attr {
						return s.TextColor(speakerColor(a.speakerGet(a.lineGet(id).SpeakerID).Color))
					}),
				)
			ui.Icon(icoChevR).Style(s.Width(9), s.Height(9), s.TextColor(ink3))
		})

	ui.Popover(chip, open, func(panel ui.Element) {
		panel.Style(
			s.Width(196), s.Padding(7), s.Gap(2), s.Radius(11),
			s.Background(card), s.BorderWidth(1), s.BorderColor(rule), s.Shadow(shadowCardHover),
		)
		ui.Text("这句由谁说").
			Style(s.Padding(4, 5, 7, 6), s.FontSize(fsMicro), s.FontWeight(s.Semibold), s.TextColor(ink2))
		ui.For(
			func() []speaker { return a.currentGet().Speakers },
			func(sp speaker) string { return sp.ID },
			func(sp speaker) {
				hover := ui.NewSignal(false)
				ui.Row().
					Style(
						s.Padding(6, 7), s.Gap(7), s.Radius(7), s.Align(s.Center),
						s.Cursor(s.CursorPointer),
						s.Dynamic(func() s.Attr {
							if hover.Get() {
								return s.Background(line2)
							}
							return s.Attr{}
						}),
					).
					OnHover(func(in bool) { hover.Set(in) }).
					OnClick(func() {
						open.Set(false)
						if sp.ID != a.lineGet(id).SpeakerID {
							a.assignLineSpeaker(id, sp.ID)
						}
					}).
					Children(func() {
						dot(speakerColor(sp.Color), 6)
						ui.Text(sp.Name).
							Style(s.FontSize(fsCaption), s.TextColor(ink), s.Grow(1), s.MaxLines(1), s.Ellipsis("…"))
						ui.Show(func() bool { return a.lineGet(id).SpeakerID == sp.ID }, func() {
							ui.Icon(icoCheck).Style(s.Width(12), s.Height(12), s.TextColor(accent))
						})
					})
			},
		)
	})
	return chip
}

// scriptTimeButton 显示开始 / 结束时间；点开后在弹层里改，避免表格里塞满输入框。
func (a *app) scriptTimeButton(id int) ui.Element {
	open := ui.NewSignal(false)
	start := ui.NewSignal("")
	end := ui.NewSignal("")
	invalid := ui.NewSignal("")

	load := func() {
		ln := a.lineGet(id)
		start.Set(strconv.FormatFloat(ln.Start, 'f', 1, 64))
		end.Set(strconv.FormatFloat(ln.End, 'f', 1, 64))
		invalid.Set("")
	}

	btn := ui.Button("").
		Label("修改时间").
		Tooltip("修改开始和结束时间").
		OnClick(func() {
			load()
			open.Set(true)
		}).
		Style(
			s.PaddingX(6), s.PaddingY(2), s.Radius(6),
			s.Background(s.Transparent), s.BorderWidth(0),
			s.Gap(4), s.Align(s.Center), s.NoShrink(true),
		).
		Children(func() {
			ui.Icon(icoClock).Style(s.Width(11), s.Height(11), s.TextColor(ink3))
			ui.Text(func() string {
				ln := a.lineGet(id)
				return model.FmtClock(ln.Start) + "–" + model.FmtClock(ln.End)
			}).Style(
				s.FontSize(fsMicro), s.NoWrap(true),
				s.Dynamic(func() s.Attr {
					if a.lineGet(id).Status == takeReady {
						return s.TextColor(ink2)
					}
					return s.TextColor(ink3)
				}),
			)
		})

	ui.Popover(btn, open, func(panel ui.Element) {
		panel.Style(
			s.Width(236), s.Padding(12), s.Gap(9), s.Radius(12),
			s.Background(card), s.BorderWidth(1), s.BorderColor(rule), s.Shadow(shadowCardHover),
		)
		ui.Text(fmt.Sprintf("台词 %02d 的时间", id)).
			Style(s.FontSize(fsCaption), s.FontWeight(s.Semibold), s.TextColor(ink))
		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.TextInput(start).
				Placeholder("0.0").
				Label("开始时间（秒）").
				Style(s.Width(s.Fill), s.FontSize(fsMicro), s.Padding(5, 7), s.Radius(7), s.BorderWidth(1), s.BorderColor(rule))
			ui.TextInput(end).
				Placeholder("3.0").
				Label("结束时间（秒）").
				Style(s.Width(s.Fill), s.FontSize(fsMicro), s.Padding(5, 7), s.Radius(7), s.BorderWidth(1), s.BorderColor(rule))
		})
		ui.Show(func() bool { return invalid.Get() != "" }, func() {
			ui.Text(func() string { return invalid.Get() }).
				Style(s.FontSize(fsMicro), s.TextColor(badCol), s.LineHeight(1.4))
		})
		ui.Row().Style(s.Gap(7), s.Justify(s.End)).Children(func() {
			ui.Button("取消").OnClick(func() { open.Set(false) }).
				Style(s.Padding(5, 9), s.FontSize(fsMicro), s.Background(s.Transparent), s.TextColor(ink2))
			ui.PrimaryButton("保存时间").
				OnClick(func() {
					s, errS := strconv.ParseFloat(strings.TrimSpace(start.Get()), 64)
					e, errE := strconv.ParseFloat(strings.TrimSpace(end.Get()), 64)
					p := a.currentPeek()
					switch {
					case errS != nil || errE != nil:
						invalid.Set("请输入以秒为单位的数字")
						return
					case s < 0 || e <= s:
						invalid.Set("结束时间需要晚于开始时间")
						return
					case !lineFits(s, e, p.Duration):
						invalid.Set("时间超出了视频时长")
						return
					}
					a.updateLine(id, func(ln *line) { ln.Start, ln.End = round1(s), round1(e) })
					open.Set(false)
				}).
				Style(s.PaddingX(10), s.PaddingY(6), s.FontSize(fsMicro))
		})
	})
	return btn
}

func (a *app) scriptGenerateButton(id int) ui.Element {
	label := func() string { return a.lineGenerationLabel(id) }
	disabled := func() bool {
		ln := a.lineGet(id)
		sp := a.speakerGet(ln.SpeakerID)
		return sp.VoiceID == "" || strings.TrimSpace(ln.Text) == "" ||
			!a.modelAvailable.Get() || ln.Status == takeWorking || a.generating.Get()
	}
	return ui.Button("").
		Label(label).
		Tooltip(func() string {
			ln := a.lineGet(id)
			switch {
			case a.speakerGet(ln.SpeakerID).VoiceID == "":
				return "先给角色选择声音"
			case strings.TrimSpace(ln.Text) == "":
				return "先填写台词内容"
			case !a.modelAvailable.Get():
				return "请先在设置中下载语音模型"
			default:
				return label()
			}
		}).
		Disabled(disabled).
		OnClick(func() { a.generateLine(id) }).
		Style(
			s.PaddingX(8), s.PaddingY(4), s.Radius(7), s.Gap(5),
			s.FontSize(fsMicro), s.FontWeight(s.Medium), s.NoShrink(true),
			s.Background(accentSoft), s.BorderWidth(0), s.TextColor(accentInk),
		).
		Children(func() {
			ui.Icon(icoSpark).Style(s.Width(12), s.Height(12), s.TextColor(accentInk))
			ui.Text(func() string { return label() }).Style(s.NoWrap(true))
		})
}

// scriptLineIDs 返回当前标签下按开始时间排好的台词 ID。
func (a *app) scriptLineIDs(role string) []int {
	p := a.currentGet()
	ids := make([]int, 0, len(p.Lines))
	for _, ln := range p.Lines {
		if role == "all" || ln.SpeakerID == role {
			ids = append(ids, ln.ID)
		}
	}
	sort.SliceStable(ids, func(i, j int) bool {
		a, _ := p.LineByID(ids[i])
		b, _ := p.LineByID(ids[j])
		if a.Start != b.Start {
			return a.Start < b.Start
		}
		return a.ID < b.ID
	})
	return ids
}

// revealLine 把选中的台词滚进可视区域：已经看得见就不动，避免翻页式跳动。
func (a *app) revealLine(id int) {
	if a.scriptScroll == nil {
		return
	}
	ids := a.scriptLineIDs(a.scriptRole.Peek())
	idx := -1
	for i, got := range ids {
		if got == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	const stride = scriptRowH + scriptRowGap
	total := float32(len(ids))*stride + 14
	view := total - a.scriptScroll.MaxY()
	if view < scriptRowH {
		view = scriptRowH
	}
	top := float32(idx) * stride
	y := a.scriptScroll.Y()
	switch {
	case top < y:
		a.scriptScroll.ScrollTo(0, top)
	case top+scriptRowH > y+view:
		a.scriptScroll.ScrollTo(0, top+scriptRowH-view)
	}
}

// moveLineSelection 在当前角色标签的台词间上下移动，并同步预览和时间轴。
func (a *app) moveLineSelection(delta int) {
	ids := a.scriptLineIDs(a.scriptRole.Peek())
	if len(ids) == 0 {
		return
	}
	idx := -1
	for i, id := range ids {
		if id == a.selLine.Peek() {
			idx = i
			break
		}
	}
	switch {
	case idx < 0 && delta < 0:
		idx = len(ids) - 1
	case idx < 0:
		idx = 0
	default:
		idx += delta
	}
	if idx < 0 {
		idx = 0
	}
	if idx >= len(ids) {
		idx = len(ids) - 1
	}
	a.selectLine(ids[idx])
	a.revealLine(ids[idx])
}
