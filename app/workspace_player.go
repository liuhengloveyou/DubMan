package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
)

func (a *app) screen() {
	ui.Box().
		Style(
			s.Width(s.Fill), s.AspectRatio(16.0/9.0), s.MaxHeight(400),
			s.Radius(14), s.Overflow(s.Clip),
			s.Background(videoBg),
			s.NoShrink(true),
		).
		Children(func() {
			ui.DynamicOn(func() *ui.VideoPlayer { return a.player.Get() }, func(player *ui.VideoPlayer) {
				if player != nil {
					ui.Video(player).Fit(ui.Contain).
						Style(s.Width(s.Fill), s.Height(s.Fill))
					return
				}
				ui.Box().
					Style(s.Width(s.Fill), s.Height(s.Fill)).
					Draw(func(pt *ui.Painter, r ui.Rect) {
						pt.FillGradient(r, ui.LinearGradient{
							Angle: 160, Oklab: true,
							Stops: []ui.GradientStop{
								{Color: s.Hex("#1A2130"), At: 0},
								{Color: s.Hex("#0E1015"), At: 1},
							},
						}, 0)
						// 放映机的光
						cx, cy := r.X+r.W*0.5, r.Y+r.H*0.42
						for i := 5; i >= 1; i-- {
							rad := r.H * 0.12 * float32(i)
							pt.Fill(ui.Rect{X: cx - rad, Y: cy - rad, W: rad * 2, H: rad * 2}, s.RGBA(242, 97, 76, 0.018), 999)
						}
						pt.Fill(ui.Rect{X: cx - r.H*0.115, Y: cy - r.H*0.115, W: r.H * 0.23, H: r.H * 0.23}, s.RGBA(255, 255, 255, 0.05), 999)
					})
			})

			// 左上：预览标识
			ui.Row().
				Style(s.Position(s.Absolute), s.Top(12), s.Left(12), s.Gap(6), s.Align(s.Center)).
				Children(func() {
					ui.Box().
						Style(s.PaddingX(7), s.PaddingY(3), s.Radius(6), s.Background(s.RGBA(8, 10, 14, 0.55)), s.Align(s.Center)).
						Children(func() {
							ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
								dot(s.RGBA(255, 255, 255, 0.5), 5)
								ui.Text("视频预览").Style(s.FontSize(10), s.TextColor(s.RGBA(255, 255, 255, 0.85)))
							})
						})
				})

			// 中央播放按钮
			ui.Box().
				Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0), s.Align(s.Center), s.Justify(s.Center)).
				Children(func() {
					ui.Button("").
						Label("播放或暂停").
						OnClick(a.togglePlay).
						Style(
							s.Width(52), s.Height(52), s.Radius(26), s.Padding(0),
							s.Background(s.RGBA(255, 255, 255, 0.14)),
							s.Align(s.Center), s.Justify(s.Center),
							s.BorderWidth(1), s.BorderColor(s.RGBA(255, 255, 255, 0.2)),
						).
						Children(func() {
							ui.Icon(func() *ui.SVG {
								if a.playingNow() {
									return icoPause
								}
								return icoPlay
							}).Style(s.Width(21), s.Height(21), s.TextColor(s.RGB(255, 255, 255)))
						})
				})

			// 底部台词预览
			ui.Box().
				Style(s.Position(s.Absolute), s.Bottom(14), s.Left(0), s.Right(0), s.Justify(s.Center), s.PaddingX(20)).
				Children(func() {
					ui.Show(func() bool { _, _, ok := a.captionLine(); return ok }, func() {
						ui.Row().
							Style(
								s.Padding(5.5, 10), s.Radius(8), s.Gap(7), s.Align(s.Center),
								s.Background(s.RGBA(8, 10, 14, 0.72)),
								s.MaxWidth(s.Percent(88)),
							).
							Children(func() {
								ui.Box().Style(
									s.Width(5), s.Height(5), s.Radius(3),
									s.Dynamic(func() s.Attr {
										_, sp, _ := a.captionLine()
										return s.Background(speakerColor(sp.Color))
									}),
								)
								ui.Text(func() string {
									ln, _, _ := a.captionLine()
									return ln.Text
								}).Style(s.FontSize(11.5), s.TextColor(s.RGBA(255, 255, 255, 0.94)), s.MaxLines(1), s.Ellipsis("…"))
								ui.Box().
									Style(s.PaddingX(5), s.PaddingY(1.5), s.Radius(4), s.Background(s.RGBA(242, 97, 76, 0.9))).
									Children(func() {
										ui.Text(func() string {
											ln, _, ok := a.captionLine()
											if ok && ln.Status == takeReady {
												return "已生成配音"
											}
											return "原台词"
										}).Style(s.FontSize(8.5), s.FontWeight(s.Semibold), s.TextColor(s.RGB(255, 255, 255)))
									})
							})
					})
				})
		})
}

func (a *app) timeline() {
	ui.Column().
		Style(cardStyle, s.Padding(12), s.Gap(8), s.Background(card)).
		Children(func() {
			// 标题行
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("时间线").Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(ink))
				ui.Text(func() string {
					p := a.currentGet()
					return fmt.Sprintf("%d / %d 句已生成", p.ReadyLines(), len(p.Lines))
				}).Style(s.FontSize(10.5), s.TextColor(ink3))
				ui.Box().Style(s.Grow(1))
				ui.Show(func() bool { return !a.currentGet().AllVoiced() }, func() {
					ui.Text(func() string {
						p := a.currentGet()
						return fmt.Sprintf("%d 位说话人未选声音", len(p.Speakers)-p.VoicedSpeakers())
					}).Style(s.FontSize(10), s.TextColor(warnCol))
				})
				secondaryWithIcon("生成全部配音", icoSpark, a.generateAll).
					Disabled(func() bool {
						p := a.currentGet()
						return !p.AllVoiced() || !a.modelAvailable.Get() || p.AllReady() || a.generating.Get()
					})
				secondaryWithIcon("添加台词", icoPlus, a.addLine)
			})

			// 刻度
			ui.Row().Style(s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Width(76))
				ui.Box().
					Style(s.Grow(1), s.Height(14)).
					Draw(func(pt *ui.Painter, r ui.Rect) {
						drawRuler(pt, r, a.currentPeek().Duration)
					})
			})

			// 轨道 + 播放头
			tracks := ui.NewSignal(false)
			_ = tracks
			ui.Box().
				Style(s.Width(s.Fill), s.Position(s.Relative)).
				Children(func() {
					ui.Column().Style(s.Gap(3)).Children(func() {
						ui.For(
							func() []speaker { return a.currentGet().Speakers },
							func(sp speaker) string { return sp.ID },
							func(sp speaker) { a.lane(sp) },
						)
						ui.Show(func() bool { return len(a.currentGet().Lines) == 0 }, func() {
							ui.Row().
								Style(s.MarginTop(8), s.Padding(13), s.Gap(11), s.Radius(10), s.Align(s.Center), s.Background(accentSoft)).
								Children(func() {
									ui.Box().Style(s.Width(32), s.Height(32), s.Radius(10), s.Background(card), s.Align(s.Center), s.Justify(s.Center)).
										Children(func() {
											ui.Icon(icoSpark).Style(s.Width(16), s.Height(16), s.TextColor(accent))
										})
									ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
										ui.Text(func() string {
											if len(a.currentGet().Speakers) == 0 {
												return "第 1 步：添加说话人"
											}
											return "第 1 步：添加台词"
										}).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(ink))
										ui.Text(func() string {
											if len(a.currentGet().Speakers) == 0 {
												return "先添加视频中的角色；之后再添加原台词并设置时间。"
											}
											return "本版本不自动转写。输入原台词并设置时间；之后为说话人选择或克隆声音。"
										}).Style(s.FontSize(9.5), s.TextColor(ink2), s.LineHeight(1.4))
									})
									ui.PrimaryButton(func() string {
										if len(a.currentGet().Speakers) == 0 {
											return "添加第一位说话人"
										}
										return "添加第一句台词"
									}).OnClick(func() {
										if len(a.currentPeek().Speakers) == 0 {
											a.addSpeaker()
										} else {
											a.addLine()
										}
									}).Style(s.PaddingX(10), s.PaddingY(7), s.FontSize(10), s.NoShrink(true))
								})
						})
					})

					// 播放头贯穿所有轨道
					ui.Box().
						Style(
							s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Width(1.5),
							s.Background(accent),
							s.Dynamic(func() s.Attr {
								p := a.currentGet()
								left := float32(0)
								if p.Duration > 0 {
									left = float32(a.position()/p.Duration) * 100
								}
								return s.Left(s.Percent(left))
							}),
						)
				})

			// 图例
			ui.Row().Style(s.Gap(12), s.Align(s.Center), s.PaddingTop(2)).Children(func() {
				ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
					dot(okCol, 5)
					ui.Text("已生成").Style(s.FontSize(9.5), s.TextColor(ink3))
				})
				ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
					dot(s.Hex("#C9CEDA"), 5)
					ui.Text("待生成").Style(s.FontSize(9.5), s.TextColor(ink3))
				})
				ui.Box().Style(s.Grow(1))
				ui.Text("点击台词查看并单独生成").Style(s.FontSize(9.5), s.TextColor(ink3))
			})
		})
}

// lane 是一位说话人的一条轨道。

func (a *app) lane(sp speaker) {
	ui.Row().Style(s.Height(28), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(68), s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			dot(speakerColor(sp.Color), 6)
			ui.Text(func() string { return a.speakerGet(sp.ID).Name }).
				Style(s.FontSize(10), s.TextColor(ink2), s.MaxLines(1), s.Ellipsis("…"), s.NoWrap(true))
		})

		ui.Box().
			Style(s.Grow(1), s.Height(s.Fill), s.Position(s.Relative), s.Radius(6), s.Background(s.Hex("#F7F8FA"))).
			Children(func() {
				ui.For(
					func() []line {
						p := a.currentGet()
						out := make([]line, 0, 4)
						for _, ln := range p.Lines {
							if ln.SpeakerID == sp.ID {
								out = append(out, ln)
							}
						}
						return out
					},
					func(ln line) int { return ln.ID },
					func(ln line) { a.lineBlock(sp, ln) },
				)
			})
	})
}

func (a *app) lineBlock(sp speaker, ln line) {
	hover := ui.NewSignal(false)
	selected := func() bool { return a.selLine.Get() == ln.ID }

	ui.Box().
		Role(ui.RoleButton).
		Focusable().
		Label(fmt.Sprintf("台词 %d：%s", ln.ID, ln.Text)).
		Tooltip(ln.Text).
		OnHover(func(in bool) { hover.Set(in) }).
		OnClick(func() {
			a.selLine.Set(ln.ID)
			a.selSpeaker.Set(ln.SpeakerID)
			a.seek(ln.Start)
		}).
		Style(
			s.Position(s.Absolute), s.Top(3), s.Height(22),
			s.Dynamic(func() s.Attr {
				p := a.currentGet()
				left := float32(0)
				w := float32(0.02)
				if p.Duration > 0 {
					left = float32(ln.Start/p.Duration) * 100
					w = float32((ln.End-ln.Start)/p.Duration) * 100
					if w < 0.02 {
						w = 0.02
					}
				}
				return s.Of(s.Left(s.Percent(left)), s.Width(s.Percent(w)))
			}),
			s.Radius(5), s.PaddingX(5), s.Overflow(s.Clip),
			s.Cursor(s.CursorPointer),
			s.Align(s.Center),
			s.Dynamic(func() s.Attr {
				switch {
				case selected():
					return s.Of(s.Background(accentSoft), s.BorderWidth(1.4), s.BorderColor(accent))
				case ln.Status == takeReady:
					return s.Of(s.Background(s.RGBA(18, 166, 111, float32(0.11))), s.BorderWidth(1), s.BorderColor(s.RGBA(18, 166, 111, 0.22)))
				case ln.Status == takeWorking:
					return s.Of(s.Background(s.RGBA(242, 97, 76, 0.1)), s.BorderWidth(1), s.BorderColor(s.RGBA(242, 97, 76, 0.25)))
				case ln.Status == takeFailed:
					return s.Of(s.Background(s.Hex("#FDEDEE")), s.BorderWidth(1), s.BorderColor(s.Hex("#F2C2C5")))
				case hover.Get():
					return s.Of(s.Background(s.Hex("#EFF1F5")), s.BorderWidth(1), s.BorderColor(s.Hex("#DCE0E7")))
				default:
					return s.Of(s.Background(s.Hex("#EDEFF3")), s.BorderWidth(1), s.BorderColor(s.Hex("#E3E6EC")))
				}
			}),
		).
		Children(func() {
			ui.Text(func() string {
				if ln.Status == takeWorking {
					return "生成中…"
				}
				if ln.Status == takeFailed {
					return "生成失败 · " + ln.Text
				}
				return ln.Text
			}).Style(
				s.FontSize(9), s.NoWrap(true), s.MaxLines(1),
				s.Dynamic(func() s.Attr {
					switch {
					case selected():
						return s.TextColor(accentInk)
					case ln.Status == takeReady:
						return s.TextColor(s.Hex("#1E6E52"))
					case ln.Status == takeWorking:
						return s.TextColor(accentInk)
					default:
						return s.TextColor(ink3)
					}
				}),
			)
		})
}

// captionLine 返回当前应在画面上显示的那句台词。

func (a *app) captionLine() (line, speaker, bool) {
	cur := a.currentGet()
	if id := a.selLine.Get(); id != 0 {
		if ln, ok := cur.LineByID(id); ok {
			sp, _ := cur.Speaker(ln.SpeakerID)
			return ln, sp, true
		}
	}
	t := a.position()
	for _, ln := range cur.Lines {
		if t >= ln.Start && t <= ln.End {
			sp, _ := cur.Speaker(ln.SpeakerID)
			return ln, sp, true
		}
	}
	if len(cur.Lines) > 0 {
		ln := cur.Lines[0]
		sp, _ := cur.Speaker(ln.SpeakerID)
		return ln, sp, true
	}
	return line{}, speaker{}, false
}

// ---------- 右侧：检查器 ----------
