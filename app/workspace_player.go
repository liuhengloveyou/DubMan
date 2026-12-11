package app

import (
	"fmt"
	"strings"

	"DubMan/internal/model"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
)

func (a *app) screen() {
	// 窗口尺寸信号在视图构建时取（此时 ui.Current() 合法）；绑定闭包里
	// 只读信号值，重算时不再碰 ui.Current() —— reactive 排空时当前窗口
	// 可能为空，直接调用会 panic。
	size := ui.Current().Size()
	maxH := func() float32 { return max(420, size.Get().Height-280) }
	ui.Box().
		Style(
			// 盒子的宽高比跟着视频走（元数据未知时按 16:9），高度吃满舞台
			// 剩余空间（至少 420）：竖屏视频宽度收到比例对应值并居中，
			// 画面充满整个盒子、不留黑边；横屏照旧满宽。
			s.Width(s.Fill),
			s.AspectRatio(func() float32 { return a.videoAspect() }),
			s.MaxHeight(maxH),
			s.MaxWidth(func() float32 { return maxH() * a.videoAspect() }),
			s.AlignSelf(s.Center),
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
								{Color: videoBg2, At: 0},
								{Color: videoBg, At: 1},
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
								ui.Text("视频预览").Style(s.FontSize(fsMicro), s.TextColor(s.RGBA(255, 255, 255, 0.85)))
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
		})
}

func (a *app) timeline() {
	ui.Column().
		Style(
			cardStyle, s.Background(card), s.NoShrink(true),
			s.BorderWidth(1, 0, 0, 0), s.BorderColor(rule),
			s.Padding(9, 12, 8, 12), s.Gap(7),
		).
		Children(func() {
			a.timelineHeader()

			// 刻度、轨道、播放头放进同一个容器：播放头从刻度一直贯穿到轨道底，
			// 顶上有抓手，按住左右拖即可搓动播放。
			ui.Box().
				Style(s.Width(s.Fill), s.Position(s.Relative), s.Overflow(s.Clip)).
				Children(func() {
					ui.Column().Style(s.Gap(4)).Children(func() {
						a.rulerRow()
						ui.For(
							func() []speaker { return a.currentGet().Speakers },
							func(sp speaker) string { return sp.ID },
							func(sp speaker) { a.lane(sp) },
						)
						// 音轨区：每条已生成的配音版本（原声就是上面的台词行），可选用、可删除。
						a.audioTrackLanes()
						ui.Show(func() bool { return len(a.currentGet().Lines) == 0 }, func() {
							a.timelineEmpty()
						})
					})
					a.playheadOverlay()
				})
		})
}

// timelineHeader 是传输行：左边播放键 + 时间码（当前时间醒目，总长弱化），
// 右边是「时间线 · N 句台词」的说明。
func (a *app) timelineHeader() {
	ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
		a.playButton()
		ui.Text(func() string {
			return model.FmtClock(a.position())
		}).Style(s.FontSize(fsCaption), s.FontWeight(s.Semibold), s.TextColor(accentInk), s.NoWrap(true), s.NoShrink(true))
		ui.Text(func() string {
			return "/ " + model.FmtClock(a.currentGet().Duration)
		}).Style(s.FontSize(fsMicro), s.TextColor(ink3), s.NoWrap(true), s.NoShrink(true))
		ui.Box().Style(s.Grow(1))
		ui.Text(func() string {
			return fmt.Sprintf("时间线 · %d 句台词", len(a.currentGet().Lines))
		}).Style(s.FontSize(fsCaption), s.TextColor(ink3))
	})
}

// rulerRow 是时间刻度：点按跳到该处，按住左右拖可连续搓动播放。
// 前面留出轨道标签的宽度，刻度和台词块对齐。
func (a *app) rulerRow() {
	ui.Row().Style(s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Width(timelineLabelW), s.NoShrink(true))
		var ruler ui.Element
		ruler = ui.Box().
			Style(s.Width(s.Fill), s.Height(18), s.Position(s.Relative), s.Cursor(s.CursorPointer)).
			OnPointer(func(ev ui.PointerEvent) {
				// 按下和按住拖动都按指针位置跳播：点按跳到该处，拖动连续搓动。
				// 只认主键；右键拖不搓动。
				if ev.Button != 0 {
					return
				}
				switch ev.Kind {
				case ui.PointerPress, ui.PointerMove:
					d := a.currentPeek().Duration
					w := ruler.Bounds().W
					if d <= 0 || w <= 0 {
						return
					}
					a.seek(float64(ev.X/w) * d)
				}
			}).
			Children(func() {
				ui.Box().
					Style(s.Width(s.Fill), s.Height(s.Fill)).
					Draw(func(pt *ui.Painter, r ui.Rect) {
						drawRuler(pt, r, a.currentPeek().Duration)
					})
			})
	})
}

// playheadOverlay 是播放头：从刻度贯穿到轨道底，顶上有个抓手；
// 抓手和线都可以按住左右拖，搓动播放位置。全部用样式盒子画
// （背景色 + Left% 是被验证过的机制，不依赖 Draw 的重绘时机）。
func (a *app) playheadOverlay() {
	var overlay ui.Element
	overlay = ui.Box().
		Style(s.Position(s.Absolute), s.Left(timelineLabelW), s.Right(0), s.Top(0), s.Bottom(0)).
		Children(func() {
			var fromX, fromPos, w float32
			ui.Box().
				Style(
					s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Width(11),
					s.Cursor(s.CursorPointer),
					s.Dynamic(func() s.Attr {
						p := a.currentGet()
						if p.Duration <= 0 {
							return s.Of(s.Background(s.Transparent))
						}
						left := float32(a.position()/p.Duration) * 100
						if left > 100 {
							left = 100
						}
						return s.Of(s.Left(s.Percent(left)))
					}),
				).
				OnPointer(func(ev ui.PointerEvent) {
					switch ev.Kind {
					case ui.PointerPress:
						if ev.Button != 0 {
							return
						}
						fromX = ev.Window.X
						fromPos = float32(a.positionPeek())
						w = overlay.Bounds().W
					case ui.PointerMove:
						d := a.currentPeek().Duration
						if d <= 0 || w <= 0 {
							return
						}
						a.seek(float64(fromPos) + float64(ev.Window.X-fromX)/float64(w)*d)
					}
				}).
				Children(func() {
					// 时长未知（元数据没到）时整体隐藏，不让线和抓手挂在起点。
					ui.Show(func() bool { return a.currentGet().Duration > 0 }, func() {
						// 中间 1.5px 的线贯穿全部轨道。
						ui.Box().
							Style(s.Position(s.Absolute), s.Left(4.75), s.Top(0), s.Bottom(0),
								s.Width(1.5), s.Background(accent))
						// 顶上 14px 高的圆角抓手。
						ui.Box().
							Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(11), s.Height(14),
								s.Radius(3), s.Background(accent))
					})
				})
		})
}

// timelineLabelW 是所有轨道行左侧标签列的宽度，刻度与块据此对齐。
const timelineLabelW = 150

// audioTrackLanes 是时间线底部的音轨区：每条已生成的配音版本一行。
// 点行选中播放哪条；配音行的删除按钮常显。
func (a *app) audioTrackLanes() {
	ui.Show(func() bool { return len(a.currentGet().AudioTracks) > 0 }, func() {
		// 配音音轨一行一条；原声不在这里（上面的说话人行就是原声）。
		ui.For(
			a.audioTrackPillsGet,
			func(t audioTrack) string { return t.ID },
			func(t audioTrack) { a.audioLane(t) },
		)
	})
}

// audioLane 是一条可选播放的配音音轨：复选框 + 名字 + 与台词对齐的配音块。
func (a *app) audioLane(t audioTrack) {
	selected := func() bool { return a.audioTrackSel.Get() == t.ID }
	hover := ui.NewSignal(false)
	ui.Row().
		Style(
			s.Height(26), s.Gap(8), s.Align(s.Center), s.Cursor(s.CursorPointer), s.Radius(6),
			s.Dynamic(func() s.Attr {
				switch {
				case selected():
					return s.Of(s.Background(accentSoft))
				case hover.Get():
					return s.Of(s.Background(surfaceSubtle))
				default:
					return s.Of(s.Background(s.Transparent))
				}
			}),
		).
		OnHover(func(in bool) { hover.Set(in) }).
		OnClick(func() { a.toggleAudioTrack(t.ID) }).
		Children(func() {
			// 标签列：复选框（勾选哪条就播放哪条，再点取消）+ 名字 + 删除（悬停出现）。
			ui.Row().Style(s.Width(timelineLabelW), s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Box().
					Role(ui.RoleButton).
					Focusable().
					Label(func() string {
						if selected() {
							return "正在播放 " + t.Name
						}
						return "播放 " + t.Name
					}).
					Tooltip("勾选哪条音轨，播放视频时就播哪条；再点一次取消，回到原声").
					OnClick(func() { a.toggleAudioTrack(t.ID) }).
					Style(s.Width(14), s.Height(14), s.Radius(4), s.NoShrink(true),
						s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
						s.Dynamic(func() s.Attr {
							if selected() {
								return s.Of(s.Background(accent))
							}
							return s.Of(s.Background(card), s.BorderWidth(1), s.BorderColor(ruleStrong))
						})).
					Children(func() {
						ui.Show(selected, func() {
							ui.Icon(icoCheck).Style(s.Width(10), s.Height(10), s.TextColor(s.RGB(255, 255, 255)))
						})
					})
				ui.Text(func() string { return t.Name }).
					Style(s.FontSize(fsMicro), s.TextColor(ink2), s.MaxLines(1), s.Ellipsis("…"), s.Grow(1))
				ui.Show(func() bool { return hover.Get() && t.Model != nil }, func() {
					rowActionIcon("删除 "+t.Name, icoTrash, func() { a.deleteAudioTrack(t.ID) })
				})
			})
			// 配音块：和这位说话人的台词块一一对齐（音轨就是按这些槽位混出来的）。
			ui.Box().
				Style(s.Width(s.Fill), s.Height(18), s.Radius(5), s.Position(s.Relative), s.Overflow(s.Clip),
					s.Background(surfaceSubtle),
				).
				Children(func() {
					sp, known := a.dubTrackSpeaker(t)
					if !known {
						// 旧数据没记说话人：退化为整条提示。
						ui.Row().Style(s.Padding(0, 7), s.Align(s.Center), s.Height(s.Fill)).Children(func() {
							ui.Text("配音 · 点击播放这条").
								Style(s.FontSize(fsMicro-1), s.NoWrap(true), s.TextColor(okInk))
						})
						return
					}
					ui.For(
						func() []line {
							p := a.currentGet()
							out := make([]line, 0, 4)
							for _, ln := range p.Lines {
								if ln.SpeakerID == sp.ID && strings.TrimSpace(ln.Text) != "" {
									out = append(out, ln)
								}
							}
							return out
						},
						func(ln line) int { return ln.ID },
						func(ln line) { a.dubBlock(selected, sp, ln) },
					)
				})
		})
}

// dubTrackSpeaker 找出音轨对应的说话人；找不到（旧数据/已改名）返回 false。
func (a *app) dubTrackSpeaker(t audioTrack) (speaker, bool) {
	if t.Model == nil || t.Model.SpeakerID == "" {
		return speaker{}, false
	}
	return a.currentPeek().Speaker(t.Model.SpeakerID)
}

// dubBlock 是配音音轨上的一小块：位置与说话人的台词块相同，
// 选中音轨时实心高亮，未选中时是描边块。
func (a *app) dubBlock(selected func() bool, sp speaker, ln line) {
	ui.Box().
		Style(
			s.Position(s.Absolute), s.Top(3), s.Height(12), s.Radius(4),
			s.Cursor(s.CursorPointer),
			s.Dynamic(func() s.Attr {
				p := a.currentGet()
				left, w := float32(0), float32(0.02)
				if p.Duration > 0 {
					left = float32(ln.Start/p.Duration) * 100
					w = float32((ln.End-ln.Start)/p.Duration) * 100
					if w < 0.02 {
						w = 0.02
					}
				}
				base := speakerColor(sp.Color)
				if selected() {
					return s.Of(
						s.Left(s.Percent(left)), s.Width(s.Percent(w)),
						s.Background(base), s.BorderWidth(0),
					)
				}
				return s.Of(
					s.Left(s.Percent(left)), s.Width(s.Percent(w)),
					s.Background(s.Transparent), s.BorderWidth(1), s.BorderColor(base),
				)
			}),
		)
}

// timelineEmpty 是时间线里的空态提示。
func (a *app) timelineEmpty() {
	ui.Row().
		Style(s.MarginTop(4), s.Padding(10), s.Gap(11), s.Radius(10), s.Align(s.Center), s.Background(accentSoft)).
		Children(func() {
			ui.Box().Style(s.Width(28), s.Height(28), s.Radius(9), s.Background(card), s.Align(s.Center), s.Justify(s.Center)).
				Children(func() {
					ui.Icon(icoSpark).Style(s.Width(14), s.Height(14), s.TextColor(accent))
				})
			ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
				ui.Text(func() string {
					if len(a.currentGet().Speakers) == 0 {
						return "还没有角色"
					}
					return "还没有台词"
				}).Style(s.FontSize(fsMicro), s.FontWeight(s.Semibold), s.TextColor(ink))
				ui.Text(func() string {
					if len(a.currentGet().Speakers) == 0 {
						return "在上方角色标签行的「+」添加角色，或点「自动识别」从视频转写。"
					}
					return "在每行句尾的「+」插入台词，或点「自动识别」从视频转写台词与角色。"
				}).Style(s.FontSize(fsMicro), s.TextColor(ink2), s.LineHeight(1.4))
			})
		})
}

// lane 是一位说话人的一条轨道。

func (a *app) lane(sp speaker) {
	ui.Row().Style(s.Height(28), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(timelineLabelW), s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			dot(speakerColor(sp.Color), 6)
			ui.Text(func() string { return a.speakerGet(sp.ID).Name }).
				Style(s.FontSize(fsMicro), s.TextColor(ink2), s.MaxLines(1), s.Ellipsis("…"), s.NoWrap(true))
		})

		ui.Box().
			Style(s.Grow(1), s.Height(s.Fill), s.Position(s.Relative), s.Radius(6), s.Background(surfaceSubtle)).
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
			a.selectLine(ln.ID)
			a.revealLine(ln.ID)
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
					return s.Of(s.Background(badSurface), s.BorderWidth(1), s.BorderColor(badBorder))
				case hover.Get():
					return s.Of(s.Background(surfaceSubtle), s.BorderWidth(1), s.BorderColor(ruleStrong))
				default:
					return s.Of(s.Background(surfaceSubtle), s.BorderWidth(1), s.BorderColor(surfacePress))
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
				s.FontSize(fsMicro), s.NoWrap(true), s.MaxLines(1),
				s.Dynamic(func() s.Attr {
					switch {
					case selected():
						return s.TextColor(accentInk)
					case ln.Status == takeReady:
						return s.TextColor(okInk)
					case ln.Status == takeWorking:
						return s.TextColor(accentInk)
					default:
						return s.TextColor(ink3)
					}
				}),
			)
		})
}

// videoAspect 返回视频的宽高比；还没拿到元数据时按 16:9。
func (a *app) videoAspect() float32 {
	if p := a.player.Get(); p != nil {
		if w, h := p.Size(); w > 0 && h > 0 {
			return float32(w) / float32(h)
		}
	}
	return 16.0 / 9.0
}

// ---------- 右侧：检查器 ----------
