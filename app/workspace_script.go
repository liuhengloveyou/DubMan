package app

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
)

// 右侧「台词与角色」面板：上方是角色标签，下面是一句一行、可直接改文字和时间的台词表。
// 声音跟着角色走，选中某个角色时就在面板顶部给它选声音。

const (
	scriptPanelDefaultRatio = 0.5 // 默认宽度：窗口宽的一半，手动调过之前一直跟随窗口
	scriptPanelMinW         = 320 // 再窄的话台词行和操作按钮放不下
	scriptPanelMaxRatio     = 0.6 // 最宽不超过窗口宽的 60%，给左侧舞台留位置
	scriptRowH              = 84  // 每行高度固定，滚动定位时按这个值算位置
	scriptRowGap            = 8
)

// clampScriptPanelW 把期望宽度钳制在 [最小宽, limit]；limit 比最小宽还小
// 时按最小宽算，窗口再窄面板也不至于不可用。
func clampScriptPanelW(w, limit float32) float32 {
	return min(max(w, scriptPanelMinW), max(limit, scriptPanelMinW))
}

// scriptPanel 是右侧「台词与角色」面板；左缘的拖拽手柄可以调宽度。
func (a *app) scriptPanel() {
	// 窗口尺寸信号在视图构建时取；样式绑定重算发生在 reactive 排空阶段，
	// 那时 ui.Current() 可能为空，闭包里只能读信号，不能再调用它。
	size := ui.Current().Size()
	ui.Row().
		Style(
			// 0 表示用户还没手动调过宽度：跟着窗口走，按窗口宽的 50% 显示。
			// 这里必须用 Get（被追踪）：拖拽只改信号，样式靠依赖失效来重算，
			// 用 Peek 的话信号变了样式也不会重算，真机上宽度就会冻住。
			s.Width(func() float32 {
				if w := a.scriptPanelW.Get(); w > 0 {
					return w
				}
				return size.Get().Width * scriptPanelDefaultRatio
			}),
			s.Height(s.Fill),
			s.MinWidth(scriptPanelMinW),
			// 窗口缩小后，已保存的宽度也不能占过窗口的 60%。
			s.MaxWidth(func() float32 {
				return max(size.Get().Width*scriptPanelMaxRatio, scriptPanelMinW)
			}),
			s.Background(card),
			s.NoShrink(true),
			s.Overflow(s.Clip),
		).
		Children(func() {
			a.scriptPanelEdge()
			ui.Column().
				Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0)).
				Children(func() {
					a.scriptHeader()
					ui.Show(a.recognizing.Get, func() {
						ui.Row().
							Style(s.Padding(0, 12, 8, 12), s.Gap(8), s.Align(s.Center)).
							Children(func() {
								ui.Spinner().Style(s.Width(12), s.Height(12))
								ui.Text(func() string {
									if stage := a.recognizeStage.Get(); stage != "" {
										return stage
									}
									return "正在识别台词…"
								}).Style(s.FontSize(fsMicro), s.TextColor(ink2), s.Grow(1), s.MaxLines(1), s.Ellipsis("…"))
								ui.Button("查看进度").OnClick(func() { a.recognizeOpen.Set(true) }).
									Style(s.Padding(4, 7), s.FontSize(fsMicro), s.TextColor(accentInk))
							})
					})
					a.roleTabs()
					ui.DynamicOn(a.scriptRole.Get, func(role string) {
						sp, ok := a.currentPeek().Speaker(role)
						if role != "all" && ok {
							// 单角色视角：头部有改名、声音和该角色的批量生成按钮。
							a.scriptRoleHeader(sp)
						}
						a.scriptRows(role)
					})
				})
		})
}

// scriptPanelWidth 返回当前生效的面板宽度：手动调过用保存的值，
// 否则按窗口宽的 50% 自动算。
func (a *app) scriptPanelWidth() float32 {
	if w := a.scriptPanelW.Peek(); w > 0 {
		return w
	}
	return max(ui.Current().Size().Get().Width*scriptPanelDefaultRatio, scriptPanelMinW)
}

// scriptPanelEdge 是面板左缘的拖拽手柄：按住左右拖，调整面板宽度。
func (a *app) scriptPanelEdge() ui.Element {
	hover := ui.NewSignal(false)
	var fromX, w0 float32
	return ui.Box().
		Role(ui.RoleSplitter).
		Label("拖动调整台词面板宽度").
		OnHover(func(in bool) { hover.Set(in) }).
		Draw(func(p *ui.Painter, r ui.Rect) {
			// 中间画一条 4px 圆角抓握条，平时比分隔线深一点，悬停变主题色，
			// 让「这里可以拖」一眼可见。
			gripW := float32(4)
			color := ruleStrong
			if hover.Peek() {
				color = accent
			}
			x := r.X + (r.W-gripW)/2
			y := r.Y + (r.H-56)/2
			p.Fill(ui.Rect{X: x, Y: y, W: gripW, H: 56}, color, 2)
		}).
		OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button != 0 {
					return
				}
				// 一上手就把当前显示宽度变成显式值并贴齐上限：
				// 之前存过比当前窗口上限更宽的值时，往回拖也能立刻跟手。
				limit := ui.Current().Size().Get().Width * scriptPanelMaxRatio
				w0 = clampScriptPanelW(a.scriptPanelWidth(), limit)
				a.scriptPanelW.Set(w0)
				fromX = ev.Window.X
			case ui.PointerMove:
				// 面板在窗口右侧：手柄往左拖，面板变宽；上限是窗口宽的 60%。
				limit := ui.Current().Size().Get().Width * scriptPanelMaxRatio
				a.scriptPanelW.Set(clampScriptPanelW(w0+fromX-ev.Window.X, limit))
			case ui.PointerRelease, ui.PointerCancel:
				a.saveScriptPanelW()
			}
		}).
		Style(
			s.Width(11), s.Height(s.Fill), s.NoShrink(true),
			s.Cursor(s.CursorResizeEW),
			s.Dynamic(func() s.Attr {
				if hover.Get() {
					return s.Of(s.Background(accentSoft))
				}
				return s.Of(s.Background(s.Transparent))
			}),
		)
}

// saveScriptPanelW 把面板宽度写进本地设置；拖拽结束（或被系统打断）时保存。
func (a *app) saveScriptPanelW() {
	w := a.scriptPanelW.Peek()
	if a.store == nil || w <= 0 {
		return
	}
	_ = a.store.SetSetting("script_panel_w",
		strconv.FormatFloat(float64(w), 'f', 0, 32))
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
			a.recognizeHeaderButton()
		})
}

// roleTabs 横排展示「全部」和每个角色；点标签切换下方台词。
func (a *app) roleTabs() {
	ui.Box().
		Style(s.Width(s.Fill), s.Overflow(s.ScrollX), s.Padding(0, 12, 4, 10)).
		Children(func() {
			ui.Row().Style(s.Gap(6), s.NoWrap(true), s.Align(s.Center)).Children(func() {
				a.roleTab("全部", "all")
				ui.For(
					func() []speaker { return a.currentGet().Speakers },
					func(sp speaker) string { return sp.ID },
					func(sp speaker) { a.roleTab(sp.Name, sp.ID) },
				)
				// 标签行末尾的「+」就是添加角色。
				rowActionIcon("添加角色", icoUser, a.addSpeaker)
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

// scriptRoleHeader 是单个角色视角的头部：一张「声音与生成」卡——
// 选声音、选模型、点生成都在这一块；下面一行是生成进度。
func (a *app) scriptRoleHeader(sp speaker) {
	voiced := func() bool { return a.speakerGet(sp.ID).VoiceID != "" }
	ui.Column().Style(s.Padding(0, 12, 8, 12), s.Gap(8)).Children(func() {
		ui.Column().Style(cardStyle, s.Padding(10), s.Gap(8), s.Background(card)).Children(func() {
			// 一行放下：声音 section（框在一起）+ 模型 + 生成。
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				// 声音 section：头像、名字、试听、更换声音框在一起（紧凑尺寸）。
				ui.Row().Style(
					s.Gap(8), s.Align(s.Center),
					s.Padding(5, 8), s.Radius(8),
					s.Background(surfaceSubtle), s.BorderWidth(1), s.BorderColor(rule),
				).Children(func() {
					ui.Box().
						Style(s.Width(24), s.Height(24), s.Radius(8), s.NoShrink(true),
							s.Align(s.Center), s.Justify(s.Center),
							s.Dynamic(func() s.Attr {
								v, ok := a.findVoice(a.speakerGet(sp.ID).VoiceID)
								if !voiced() || !ok {
									return s.Background(line2)
								}
								return s.Background(speakerColor(v.Color))
							}),
						).
						Children(func() {
							ui.Icon(icoWave).Style(s.Width(12), s.Height(12), s.TextColor(s.RGB(255, 255, 255)))
						})
					ui.Column().Style(s.Gap(1)).Children(func() {
						ui.Text(func() string {
							if !voiced() {
								return "还没选声音"
							}
							v, _ := a.findVoice(a.speakerGet(sp.ID).VoiceID)
							return v.Name
						}).Style(s.FontSize(fsCaption), s.FontWeight(s.Semibold), s.TextColor(ink), s.MaxLines(1), s.Ellipsis("…"))
						ui.Text(func() string {
							if !voiced() {
								return "这个角色的所有台词都会用它生成"
							}
							v, _ := a.findVoice(a.speakerGet(sp.ID).VoiceID)
							return v.Desc
						}).Style(s.FontSize(fsMicro), s.TextColor(ink3), s.MaxLines(1), s.Ellipsis("…"))
					})
					// 试听样本（播放中变停止）。
					samplePlaying := func() bool { return a.audioPlayingLabel.Get() == "声音样本" }
					ui.Show(func() bool { return voiced() }, func() {
						ui.Row().
							Role(ui.RoleButton).
							Focusable().
							Label(func() string {
								if samplePlaying() {
									return "停止"
								}
								return "试听"
							}).
							Tooltip("播放这条声音样本，播放中点同一按钮停止").
							OnClick(func() {
								if samplePlaying() {
									a.closeAudioPlayer()
									return
								}
								v, ok := a.findVoice(a.speakerGet(sp.ID).VoiceID)
								if !ok {
									return
								}
								a.playAudio(v.SamplePath, "声音样本")
							}).
							Style(
								s.PaddingX(9), s.PaddingY(4), s.Radius(8), s.Gap(5),
								s.FontSize(fsMicro), s.Cursor(s.CursorPointer), s.NoShrink(true),
								s.Background(card), s.BorderWidth(1), s.BorderColor(rule),
								s.Dynamic(func() s.Attr {
									if samplePlaying() {
										return s.Of(s.Background(badSurface), s.BorderColor(s.Transparent), s.TextColor(badCol))
									}
									return s.Of(s.TextColor(ink))
								}),
							).
							Children(func() {
								ui.Icon(func() *ui.SVG {
									if samplePlaying() {
										return icoPause
									}
									return icoPlay
								}()).Style(s.Width(11), s.Height(11),
									s.Dynamic(func() s.Attr {
										if samplePlaying() {
											return s.TextColor(badCol)
										}
										return s.TextColor(ink2)
									}))
								ui.Text(func() string {
									if samplePlaying() {
										return "停止"
									}
									return "试听"
								}).Style(s.NoWrap(true))
							})
					})
					a.changeVoiceButton(sp.ID)
				})

				// 声音框、模型靠左，生成靠右。
				a.modelPickButton()
				ui.Box().Style(s.Grow(1))
				a.speakerGenerateButton(sp.ID)
			})

			// 行 3：生成进度
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(func() string {
					p := a.currentGet()
					n := 0
					ready := 0
					for _, line := range p.Lines {
						if line.SpeakerID != sp.ID {
							continue
						}
						n++
						if line.Status == takeReady {
							ready++
						}
					}
					return fmt.Sprintf("已生成 %d / %d 句", ready, n)
				}).Style(s.FontSize(fsMicro), s.TextColor(ink3), s.NoWrap(true), s.NoShrink(true))
				ui.ProgressBar(func() float64 {
					p := a.currentGet()
					n, ready := 0, 0
					for _, line := range p.Lines {
						if line.SpeakerID != sp.ID {
							continue
						}
						n++
						if line.Status == takeReady {
							ready++
						}
					}
					if n == 0 {
						return 0
					}
					return float64(ready) / float64(n)
				}).Style(s.Width(s.Fill), s.Height(5), s.MinWidth(24))
			})
		})
	})
}

// modelPickButton 显示当前生成用的模型名，点开公用的模型弹窗选择/下载。
func (a *app) modelPickButton() ui.Element {
	return ui.Button("").
		Label("选择模型").
		Tooltip(func() string {
			return "生成配音用 " + a.modelName(a.modelID.Get()) + "；点按更换或下载模型"
		}).
		OnClick(func() { a.openModelDialog("tts") }).
		Style(s.PaddingX(9), s.PaddingY(4), s.Radius(8), s.Gap(5), s.FontSize(fsMicro),
			s.Background(card), s.BorderWidth(1), s.BorderColor(ruleStrong),
			s.TextColor(ink), s.NoShrink(true)).
		Children(func() {
			ui.Icon(icoWave).Style(s.Width(11), s.Height(11), s.TextColor(ink2))
			ui.Text(func() string { return a.modelName(a.modelID.Get()) }).
				Style(s.NoWrap(true), s.MaxLines(1), s.Ellipsis("…"))
		})
}

// speakerGenerateButton 是角色头部的批量生成入口：实心主按钮，
// 一个角色一个声音，点一次把这个角色所有台词按顺序生成一遍
// （没改动的句子沿用现有配音），完成后追加一条新的音轨版本。
func (a *app) speakerGenerateButton(sid string) ui.Element {
	// 生成可以反复做：变过的句子用当前声音重新合成，没变的沿用，
	// 完成后把当前所有句子合成出一条新的音轨版本。
	counts := func() (pending, working int) {
		for _, ln := range a.currentGet().Lines {
			if ln.SpeakerID != sid {
				continue
			}
			if ln.Status == takeWorking {
				working++
				continue
			}
			if strings.TrimSpace(ln.Text) != "" {
				pending++
			}
		}
		return pending, working
	}
	label := func() string {
		pending, working := counts()
		switch {
		case working > 0:
			return "生成中…"
		default:
			return fmt.Sprintf("生成 %d 句台词", pending)
		}
	}
	tooltip := func() string {
		switch {
		case a.speakerGet(sid).VoiceID == "":
			return "先给这个角色选择声音"
		case !a.modelAvailable.Get():
			return "请先在设置中下载语音模型"
		default:
			return "用这个角色的声音，把它所有台词按顺序生成；会新增一条音轨版本"
		}
	}
	disabled := func() bool {
		if a.generating.Get() || !a.modelAvailable.Get() {
			return true
		}
		if a.speakerGet(sid).VoiceID == "" {
			return true
		}
		pending, working := counts()
		return pending == 0 || working > 0
	}
	// 生成状态和取消都紧挨着生成按钮：该角色在生成时按钮里转圈，取消在旁边。
	// 读状态要放进 Show 的函数里才是被追踪的（外面捕获的值不会触发重渲染）。
	generating := func() bool {
		if !a.generating.Get() {
			return false
		}
		_, working := counts()
		return working > 0
	}
	return ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.PrimaryButton("").
			Label(label).
			Tooltip(tooltip).
			Disabled(disabled).
			OnClick(func() { a.generateSpeaker(sid) }).
			Style(
				s.PaddingX(11), s.PaddingY(6), s.Radius(8), s.Gap(5),
				s.FontSize(fsMicro), s.FontWeight(s.Semibold), s.NoShrink(true),
			).
			Children(func() {
				ui.Show(generating, func() {
					ui.Spinner().Style(s.Width(12), s.Height(12), s.TextColor(s.RGB(255, 255, 255)))
				}, func() {
					ui.Icon(icoSpark).Style(s.Width(12), s.Height(12), s.TextColor(s.RGB(255, 255, 255)))
				})
				ui.Text(func() string { return label() }).Style(s.NoWrap(true))
			})
		ui.Show(generating, func() {
			ui.Button("取消").OnClick(a.cancelGeneration).
				Style(s.Padding(4, 8), s.Radius(8), s.FontSize(fsMicro), s.TextColor(badCol), s.NoShrink(true))
		})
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
				return "点「添加台词」写第一句；时间直接在每行的时间框里改，配音按角色批量生成。"
			}).Style(s.FontSize(fsMicro), s.TextColor(ink3), s.TextAlign(s.Center), s.LineHeight(1.45))
			ui.Show(func() bool { return len(a.currentGet().Speakers) == 0 }, func() {
				secondaryWithIcon("添加角色", icoUser, a.addSpeaker)
			})
			ui.Show(func() bool {
				return role == "all" && a.currentGet().VideoPath != ""
			}, func() {
				a.recognizeActionButton()
			})
		})
}

// scriptRow 是一句台词的表格行，列布局参考专业配音工具：
// 操作（插入/拆分/更多）· 序号 · 时间（上下两个输入框）· 时长/状态 · 角色 · 原文。
// 声音按角色绑定，生成也按角色批量进行，行里不再放「生成这一句」。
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

	ui.Row().
		Style(
			s.Height(scriptRowH), s.Padding(8), s.Gap(7), s.Radius(10),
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
			a.scriptRowActions(id)
			a.scriptRowIndex(id)
			a.scriptTimeInputs(id)
			a.scriptDurationCell(id)
			ui.Box().
				Style(s.Width(70), s.NoShrink(true), s.Overflow(s.Clip)).
				Children(func() { a.scriptRoleChip(id) })
			ui.TextArea(text).
				Lines(2, 4).
				Placeholder("输入这句台词…").
				Label("台词内容").
				Style(
					s.Width(s.Fill), s.Height(56), s.MinHeight(0),
					s.FontSize(fsCaption), s.LineHeight(1.5),
					s.Padding(5, 7), s.Radius(8),
					s.BorderWidth(1), s.BorderColor(rule), s.Background(card),
				)
		})
}

// rowActionIcon 是台词行操作列里的 20px 小图标按钮。
func rowActionIcon(label string, svg *ui.SVG, onClick func()) ui.Element {
	hover := ui.NewSignal(false)
	return ui.Button("").
		Label(label).
		Tooltip(label).
		OnClick(onClick).
		OnHover(func(in bool) { hover.Set(in) }).
		Style(
			s.Width(20), s.Height(20), s.Padding(0), s.Radius(6),
			s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
			s.Background(s.Transparent), s.BorderWidth(0),
			s.Dynamic(func() s.Attr {
				if hover.Get() {
					return s.Background(line2)
				}
				return s.Background(s.Transparent)
			}),
		).
		Children(func() {
			ui.Icon(svg).Style(s.Width(12), s.Height(12), s.TextColor(ink2))
		})
}

// scriptRowActions 是操作列：插入、拆分固定展示，合并/删除/重试/试听收进「⋯」。
func (a *app) scriptRowActions(id int) ui.Element {
	more := ui.NewSignal(false)
	return ui.Column().
		Style(s.Width(22), s.Height(s.Fill), s.Gap(3), s.Align(s.Center), s.NoShrink(true)).
		Children(func() {
			rowActionIcon("在后面插入一句", icoPlus, func() { a.insertLineAfter(id) })
			rowActionIcon("在播放头处拆分", icoScissors, func() { a.splitLineAtPlayhead(id) })
			moreBtn := ui.Button("").
				Label("更多操作").
				Tooltip("合并、删除、试听、重新生成").
				OnClick(func() { more.Set(true) }).
				Style(
					s.Width(20), s.Height(20), s.Padding(0), s.Radius(6),
					s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
					s.Background(s.Transparent), s.BorderWidth(0),
				).
				Children(func() {
					ui.Icon(icoDots).Style(s.Width(12), s.Height(12), s.TextColor(ink2))
				})
			ui.Popover(moreBtn, more, func(panel ui.Element) {
				panel.Style(
					s.Width(168), s.Padding(6), s.Gap(2), s.Radius(11),
					s.Background(card), s.BorderWidth(1), s.BorderColor(rule), s.Shadow(shadowCardHover),
				)
				menuItem := func(label string, svg *ui.SVG, danger bool, onClick func()) {
					hover := ui.NewSignal(false)
					iconColor, textColor := ink2, ink
					if danger {
						iconColor, textColor = badCol, badCol
					}
					ui.Row().
						Style(
							s.Padding(6, 8), s.Gap(8), s.Radius(7), s.Align(s.Center),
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
							more.Set(false)
							onClick()
						}).
						Children(func() {
							ui.Icon(svg).Style(s.Width(13), s.Height(13), s.TextColor(iconColor))
							ui.Text(label).
								Style(s.FontSize(fsCaption), s.TextColor(textColor), s.Grow(1), s.MaxLines(1))
						})
				}
				ln := a.lineGet(id)
				if ln.Status == takeReady && ln.TakePath != "" {
					menuItem("试听这一句", icoPlay, false, func() {
						a.playAudio(a.lineGet(id).TakePath, "配音")
					})
				}
				if ln.Status != takePending {
					menuItem(a.lineGenerationLabel(id), icoSpark, false, func() { a.generateLine(id) })
				}
				menuItem("与上一句合并", icoLink, false, func() { a.mergeLineWithPrev(id) })
				menuItem("删除这句台词", icoTrash, true, func() { a.deleteLine(id) })
			})
		})
}

// scriptRowIndex 是行号，颜色跟随角色，点击定位这一句。
func (a *app) scriptRowIndex(id int) ui.Element {
	return ui.Button("").
		Label(fmt.Sprintf("台词 %02d", id)).
		Tooltip("定位到这一句").
		OnClick(func() { a.selectLine(id) }).
		Style(
			s.Width(20), s.Padding(0), s.Background(s.Transparent), s.BorderWidth(0),
			s.NoShrink(true),
			s.FontSize(fsMicro), s.FontWeight(s.Medium), s.NoWrap(true),
			s.Dynamic(func() s.Attr {
				return s.TextColor(speakerColor(a.speakerGet(a.lineGet(id).SpeakerID).Color))
			}),
		).
		Children(func() {
			ui.Text(fmt.Sprintf("%02d", id)).
				Style(s.FontSize(fsMicro), s.FontWeight(s.Medium), s.NoWrap(true),
					s.Dynamic(func() s.Attr {
						return s.TextColor(speakerColor(a.speakerGet(a.lineGet(id).SpeakerID).Color))
					}))
		})
}

// scriptTimeInputs 是开始/结束两个上下排列的小输入框；输入合法即写回模型，
// 不合法时输入框标红、不改模型。
func (a *app) scriptTimeInputs(id int) ui.Element {
	// 行内容可能在响应式 flush 里重建，初始值用 Peek 读，避免未追踪的信号读取。
	ln0, _ := a.currentPeek().LineByID(id)
	start := ui.NewSignal(strconv.FormatFloat(ln0.Start, 'f', 1, 64))
	end := ui.NewSignal(strconv.FormatFloat(ln0.End, 'f', 1, 64))

	apply := func() {
		s, errS := strconv.ParseFloat(strings.TrimSpace(start.Peek()), 64)
		e, errE := strconv.ParseFloat(strings.TrimSpace(end.Peek()), 64)
		if errS != nil || errE != nil || s < 0 || e <= s {
			return
		}
		cur, ok := a.currentPeek().LineByID(id)
		if !ok {
			return
		}
		// 输入框就是模型值的样子（含 1 位小数格式）时什么都不做：
		// 否则刚打开识别来的项目就会把时间悄悄抹成 0.1s 精度。
		if strings.TrimSpace(start.Peek()) == strconv.FormatFloat(cur.Start, 'f', 1, 64) &&
			strings.TrimSpace(end.Peek()) == strconv.FormatFloat(cur.End, 'f', 1, 64) {
			return
		}
		if !lineFits(s, e, a.currentPeek().Duration) {
			return
		}
		a.updateLine(id, func(ln *line) { ln.Start, ln.End = round1(s), round1(e) })
	}
	ui.Watch(start.Get, func(_, _ string) { apply() })
	ui.Watch(end.Get, func(_, _ string) { apply() })
	// 拆分等操作在别处改了时间时，让输入框跟着模型走。
	ui.Watch(func() string {
		ln := a.lineGet(id)
		return strconv.FormatFloat(ln.Start, 'f', 1, 64) + "|" + strconv.FormatFloat(ln.End, 'f', 1, 64)
	}, func(_, _ string) {
		ln, ok := a.currentPeek().LineByID(id)
		if !ok {
			return
		}
		wantStart := strconv.FormatFloat(ln.Start, 'f', 1, 64)
		wantEnd := strconv.FormatFloat(ln.End, 'f', 1, 64)
		if start.Peek() != wantStart {
			start.Set(wantStart)
		}
		if end.Peek() != wantEnd {
			end.Set(wantEnd)
		}
	})

	badStart := func() bool {
		v, err := strconv.ParseFloat(strings.TrimSpace(start.Get()), 64)
		return err != nil || v < 0
	}
	badEnd := func() bool {
		e, err := strconv.ParseFloat(strings.TrimSpace(end.Get()), 64)
		return err != nil || e <= 0
	}
	badPair := func() bool {
		s, errS := strconv.ParseFloat(strings.TrimSpace(start.Get()), 64)
		e, errE := strconv.ParseFloat(strings.TrimSpace(end.Get()), 64)
		return errS == nil && errE == nil && (e <= s || !lineFits(s, e, a.currentPeek().Duration))
	}
	timeField := func(value *ui.Signal[string], label, placeholder string, bad func() bool) ui.Element {
		return ui.TextInput(value).
			Placeholder(placeholder).
			Label(fmt.Sprintf("台词 %02d %s", id, label)).
			Style(
				s.Width(62), s.Height(22), s.FontSize(fsMicro), s.NoShrink(true),
				s.Padding(2, 5), s.Radius(6),
				s.Background(card),
				s.Dynamic(func() s.Attr {
					if bad() || badPair() {
						return s.BorderColor(badCol)
					}
					return s.BorderColor(rule)
				}),
			)
	}
	return ui.Column().Style(s.Gap(3), s.NoShrink(true)).Children(func() {
		timeField(start, "开始时间", "0.0", badStart)
		timeField(end, "结束时间", "3.0", badEnd)
	})
}

// scriptDurationCell 是时长与状态：已生成时点时长直接试听，失败时给「重试」。
func (a *app) scriptDurationCell(id int) ui.Element {
	return ui.Column().
		Style(s.Width(38), s.Gap(3), s.Align(s.Center), s.NoShrink(true)).
		Children(func() {
			ui.Show(func() bool { return a.lineGet(id).Status == takeFailed }, func() {
				hover := ui.NewSignal(false)
				ui.Button("").
					Label("重试生成").
					Tooltip(func() string { return a.lineGet(id).TakeError }).
					Disabled(func() bool { return a.generating.Get() }).
					OnClick(func() { a.generateLine(id) }).
					OnHover(func(in bool) { hover.Set(in) }).
					Style(
						s.PaddingX(5), s.PaddingY(2), s.Radius(999), s.NoShrink(true),
						s.FontSize(fsMicro), s.FontWeight(s.Semibold), s.NoWrap(true),
						s.Background(s.Transparent), s.BorderWidth(1),
						s.Dynamic(func() s.Attr {
							if hover.Get() {
								return s.BorderColor(badCol)
							}
							return s.BorderColor(ruleStrong)
						}),
					).
					Children(func() {
						ui.Text("重试").Style(s.FontSize(fsMicro), s.FontWeight(s.Semibold),
							s.TextColor(badCol), s.NoWrap(true))
					})
			}, func() {
				ready := func() bool {
					ln := a.lineGet(id)
					return ln.Status == takeReady && ln.TakePath != ""
				}
				ui.Button("").
					Label("试听这一句").
					Tooltip(func() string {
						if ready() {
							return "点按试听这一句的配音"
						}
						return "这句台词的时长"
					}).
					OnClick(func() {
						if ready() {
							a.playAudio(a.lineGet(id).TakePath, "配音")
						}
					}).
					Style(
						s.PaddingX(5), s.PaddingY(2), s.Radius(999), s.NoShrink(true),
						s.FontSize(fsMicro), s.FontWeight(s.Medium), s.NoWrap(true),
						s.Background(s.Transparent), s.BorderWidth(0),
						s.Dynamic(func() s.Attr {
							if ready() {
								return s.TextColor(okInk)
							}
							return s.TextColor(ink3)
						}),
					).
					Children(func() {
						ui.Text(func() string {
							ln := a.lineGet(id)
							return fmt.Sprintf("%.1fs", max(ln.End-ln.Start, 0))
						}).Style(
							s.FontSize(fsMicro), s.NoWrap(true),
							s.Dynamic(func() s.Attr {
								if ready() {
									return s.TextColor(okInk)
								}
								return s.TextColor(ink3)
							}),
						)
					})
			})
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

// scriptLineIDs 返回当前标签下按开始时间排好的台词 ID。
// 渲染时用 Get 版本（保持响应式）；事件回调里用 Peek 版本，避免无效的
// 追踪读取。
func (a *app) scriptLineIDs(role string) []int {
	p := a.currentGet()
	return a.sortLineIDs(p, role)
}

func (a *app) scriptLineIDsPeek(role string) []int {
	return a.sortLineIDs(a.currentPeek(), role)
}

func (a *app) sortLineIDs(p project, role string) []int {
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
	ids := a.scriptLineIDsPeek(a.scriptRole.Peek())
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
	ids := a.scriptLineIDsPeek(a.scriptRole.Peek())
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
