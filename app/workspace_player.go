package app

import (
	"fmt"
	"strconv"
	"strings"

	"DubMan/internal/model"
	mediaPlayer "DubMan/player"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
)

func (a *app) screen() {
	// 窗口尺寸信号在视图构建时取（此时 ui.Current() 合法）；绑定闭包里
	// 只读信号值，重算时不再碰 ui.Current() —— reactive 排空时当前窗口
	// 可能为空，直接调用会 panic。
	size := ui.Current().Size()
	// 预览高度 = 窗口高度减去顶栏、底部时间线和工作区留白。主工作区不滚动，
	// 画面必须按剩余空间收缩；下限只防极端窗口把画面压成 0，不再用 420 这种
	// 会把小窗口顶出滚动条的大值。
	maxH := func() float32 { return max(120, size.Get().Height-310) }
	ui.Box().
		Style(
			// 盒子的宽高比跟着视频走（元数据未知时按 16:9），尺寸被剩余
			// 空间同时约束：竖屏视频按高度收宽并居中，横屏视频按宽度收高，
			// 都不会把主工作区顶出滚动条。
			s.Width(s.Fill),
			s.AspectRatio(func() float32 { return a.videoAspect() }),
			s.MaxHeight(maxH),
			s.MaxWidth(func() float32 { return maxH() * a.videoAspect() }),
			s.AlignSelf(s.Center),
			s.Radius(14), s.Overflow(s.Clip),
			s.Background(videoBg),
		).
		Children(func() {
			ui.DynamicOn(func() *mediaPlayer.Player { return a.player.Get() }, func(player *mediaPlayer.Player) {
				if player != nil {
					mediaPlayer.View(ui.Current(), player)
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
						Tooltip("播放或暂停").
						OnClick(a.togglePlay).
						Style(
							s.Width(52), s.Height(52), s.Radius(26), s.Padding(0),
							s.Background(s.RGBA(255, 255, 255, 0.14)),
							// 覆盖 Button 默认的浅色 Hover：在视频画面上保持玻璃质感，
							// 只是更亮、描边更清楚，白色图标不会陷进浅灰底里。
							s.Hover(
								s.Background(s.RGBA(255, 255, 255, 0.26)),
								s.BorderColor(s.RGBA(255, 255, 255, 0.42)),
							),
							s.Pressed(
								s.Background(s.RGBA(255, 255, 255, 0.34)),
								s.BorderColor(s.RGBA(255, 255, 255, 0.52)),
							),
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

			// 刻度、轨道、播放头放进同一个可横向滚动的画布；每行最左侧的
			// 标签（含选择框、删除按钮）用 Sticky 定位钉在视口左缘：
			// 逐行天然对齐，横向滚动/缩放时标签固定不动。播放头从刻度
			// 一直贯穿到轨道底，顶上有抓手，按住左右拖即可搓动播放。
			// 刻度、轨道、播放头放进同一个可横向滚动的画布；每行最左侧的
			// 标签用 Sticky 定位钉在视口左缘，滚动/缩放时都保持对齐。
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(156), s.NoShrink(true)).TrackScroll(a.timelineScroll).Children(func() {
				ui.DynamicOn(func() string {
					cur := a.currentGet()
					return fmt.Sprintf("%.6f|%d|%d|%.2f", cur.Duration, cur.Timeline.Version, len(cur.Lines), a.timelineZoom.Get())
				}, func(_ string) {
					ui.Box().Style(s.Width(a.timelineCanvasWidth()), s.Position(s.Relative)).Children(func() {
						ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
							a.rulerRow()
							ui.For( // 视频轨固定在第一行
								func() []model.Track { return a.videoTimelineTracks(a.currentGet()) },
								func(tr model.Track) string { return tr.ID },
								func(tr model.Track) { a.videoTimelineLane(tr) },
							)
							a.originalLineLane()
							ui.For(
								func() []model.Track { return a.visibleTimelineTracks(a.currentGet()) },
								func(tr model.Track) string { return tr.ID },
								func(tr model.Track) { a.timelineTrackLane(tr) },
							)
							ui.Show(func() bool { return len(a.currentGet().Lines) == 0 }, func() { a.timelineEmpty() })
						})
						a.playheadOverlay()
					})
				})
			})
		})
}

// visibleTimelineTracks 返回当前需要在画布和标签列中同时显示的轨道。
// 两列必须用同一份数据，否则横向滚动/缩放后会错位。
func (a *app) visibleTimelineTracks(p project) []model.Track {
	visible := make([]model.Track, 0, len(p.Timeline.Tracks))
	for _, tr := range p.Timeline.Tracks {
		// 视频轨固定在第一行单独渲染；其余音频轨都要能看到并选择播放。
		if tr.Type == model.TrackVideo || tr.ID == "track_video" {
			continue
		}
		// 「逐句」工作轨是取当前 Take 的内部编辑层，不参与混音与播放，
		// 不对用户展示。用户看到的是一条条按说话人命名的配音音轨。
		if strings.HasPrefix(tr.ID, "track_dub_") {
			continue
		}
		visible = append(visible, tr)
	}
	return visible
}

func (a *app) videoTimelineTracks(p project) []model.Track {
	for i := range p.Timeline.Tracks {
		if p.Timeline.Tracks[i].Type == model.TrackVideo || p.Timeline.Tracks[i].ID == "track_video" {
			return []model.Track{p.Timeline.Tracks[i]}
		}
	}
	return nil
}

// videoTimelineLane 是固定的第一行视频轨：只展示画面范围，不提供拖动/裁剪。
func (a *app) videoTimelineLane(tr model.Track) {
	ui.Row().Style(s.Height(28), s.Align(s.Center), s.Gap(8)).Children(func() {
		stickyLabel(func() {
			if tr.Enabled {
				dot(okCol, 6)
			} else {
				dot(ink3, 6)
			}
			ui.Text(tr.Name).Style(s.FontSize(fsMicro), s.TextColor(ink2), s.MaxLines(1), s.Ellipsis("…"), s.NoWrap(true), s.Grow(1))
		})
		ui.Box().Style(s.Grow(1), s.Height(s.Fill), s.Position(s.Relative), s.Radius(6), s.Background(surfaceSubtle)).Children(func() {
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Bottom(0),
				s.Width(s.Fill), s.Radius(6), s.Background(s.RGBA(18, 166, 111, 0.12))).
				Children(func() {
					ui.Text("视频画面").Style(s.FontSize(fsMicro), s.TextColor(okInk), s.NoWrap(true))
				})
		})
	})
}

// timelineHeader 是传输行：左边播放键 + 时间码（当前时间醒目，总长弱化），
// 右边是「时间线 · N 句台词」的说明。撤销/重做紧挨播放键，
// 时间轴编辑的全部入口都在底部面板内（方案 §9.5）。
func (a *app) timelineHeader() {
	ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
		a.playButton()
		rowActionIcon("撤销上一步编辑", icoUndo, func() { a.undoTimelineEdit() })
		rowActionIcon("重做被撤销的编辑", icoRedo, func() { a.redoTimelineEdit() })
		ui.Text(func() string {
			return model.FmtClock(a.displayPosition())
		}).Style(s.FontSize(fsCaption), s.FontWeight(s.Semibold), s.TextColor(accentInk), s.NoWrap(true), s.NoShrink(true))
		ui.Text(func() string {
			return "/ " + model.FmtClock(a.currentGet().Duration)
		}).Style(s.FontSize(fsMicro), s.TextColor(ink3), s.NoWrap(true), s.NoShrink(true))
		// 重建期间明确告知用户：此时播放器仍是旧源，但不会冒充“当前选择已生效”。
		ui.Text(func() string {
			if a.playbackError.Get() != "" {
				return "音轨切换失败"
			}
			return ""
		}).Style(s.FontSize(fsMicro), s.TextColor(func() s.Color {
			if a.playbackError.Get() != "" {
				return warnInk
			}
			return ink3
		}), s.NoWrap(true))
		ui.Box().Style(s.Grow(1))
		ui.Text(func() string { return fmt.Sprintf("时间线 · %d 句台词", len(a.currentGet().Lines)) }).Style(s.FontSize(fsCaption), s.TextColor(ink3))
		ui.Button("−").OnClick(func() { a.setTimelineZoom(a.timelineZoom.Peek() / 1.25) }).Style(s.Width(24), s.Height(24), s.Padding(0))
		ui.Text(func() string { return fmt.Sprintf("%.0f%%", a.timelineZoom.Get()*100) }).Style(s.FontSize(fsMicro), s.TextColor(ink3), s.NoWrap(true))
		ui.Button("+").OnClick(func() { a.setTimelineZoom(a.timelineZoom.Peek() * 1.25) }).Style(s.Width(24), s.Height(24), s.Padding(0))
		ui.Button("100%").OnClick(func() { a.setTimelineZoom(1) }).Style(s.Height(24), s.PaddingX(6), s.FontSize(fsMicro))
		a.timelineClipTimeEditor()
	})
}

// rulerRow 是时间刻度：点按跳到该处，按住左右拖可连续搓动播放。
// 左侧留一个与各轨标签等宽的固定占位，刻度和台词块对齐。
func (a *app) rulerRow() {
	ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
		stickyLabel(func() {})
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
		// 播放头只覆盖轨道区（标签右侧）：Left 跳过标签列和行间距，
		// 百分比定位才和 Clip 的百分比对应同一时间坐标。
		Style(s.Position(s.Absolute), s.Left(timelineLabelW+8), s.Right(0), s.Top(0), s.Bottom(0)).
		Children(func() {
			var fromX, fromPos, w float32
			ui.Box().
				Style(
					s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Width(11),
					s.Cursor(s.CursorPointer),
					s.Dynamic(func() s.Attr {
						// Subscribe to the media-clock signal so the playhead is
						// repositioned on every throttled Player time-pos update.
						_ = a.playhead.Get()
						p := a.currentPeek()
						if p.Duration <= 0 {
							return s.Of(s.Background(s.Transparent))
						}
						left := float32(a.displayPosition()/p.Duration) * 100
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

// timelineClipTimeEditor 为当前选中台词对应的配音片段提供精确开始/结束时间输入。
// 这里只修改 Timeline Clip，不会修改 Line 的原始识别时间。
func (a *app) timelineClipTimeEditor() {
	ui.DynamicOn(func() string { return fmt.Sprintf("%d|%s", a.selLine.Get(), a.audioTrackSel.Get()) }, func(key string) {
		parts := strings.SplitN(key, "|", 2)
		if len(parts) != 2 {
			return
		}
		lineID, err := strconv.Atoi(parts[0])
		if err != nil || lineID <= 0 || parts[1] == audioTrackOriginal {
			return
		}
		cur := a.currentPeek()
		trackID := selectionTrackID(&cur, parts[1])
		if trackID == "" {
			return
		}
		var clip model.Clip
		found := false
		for _, tr := range a.currentPeek().Timeline.Tracks {
			if tr.ID != trackID {
				continue
			}
			for _, cl := range tr.Clips {
				if cl.LineID == strconv.Itoa(lineID) {
					clip, found = cl, true
					break
				}
			}
			if found {
				break
			}
		}
		if !found {
			return
		}
		start := ui.NewSignal(fmt.Sprintf("%.3f", model.NStoSeconds(clip.StartNS)))
		end := ui.NewSignal(fmt.Sprintf("%.3f", model.NStoSeconds(clip.EndNS())))
		ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
			ui.Text("片段").Style(s.FontSize(fsMicro), s.TextColor(ink3), s.NoWrap(true))
			ui.TextInput(start).Placeholder("开始秒").Label("配音片段开始时间，秒").Style(s.Width(64), s.Height(24), s.FontSize(fsMicro), s.Padding(2, 4))
			ui.Text("—").Style(s.FontSize(fsMicro), s.TextColor(ink3))
			ui.TextInput(end).Placeholder("结束秒").Label("配音片段结束时间，秒").Style(s.Width(64), s.Height(24), s.FontSize(fsMicro), s.Padding(2, 4))
			ui.Button("应用").OnClick(func() {
				sv, es := strconv.ParseFloat(strings.TrimSpace(start.Peek()), 64)
				ev, ee := strconv.ParseFloat(strings.TrimSpace(end.Peek()), 64)
				if es != nil || ee != nil || sv < 0 || ev <= sv {
					ui.Current().Toast("请输入有效的开始和结束时间")
					return
				}
				updated := false
				a.updateTracked("调整片段时间", func(p *project) []string {
					updated = setTimelineClipRange(p, trackID, lineID, model.SecondsToNS(sv), model.SecondsToNS(ev))
					return nil
				})
				if !updated {
					ui.Current().Toast("时间范围超出素材或项目时长")
					return
				}
				a.rebuildTimelineVersionAudio(trackID)
			}).Style(s.PaddingX(6), s.Height(24), s.FontSize(fsMicro))
		})
	})
}

// timelineCanvasWidth 将项目时长映射为可横向滚动的像素宽度。
func (a *app) timelineCanvasWidth() float32 {
	current := a.currentPeek()
	duration := current.Duration
	if duration <= 0 {
		duration = model.NStoSeconds(current.Timeline.DurationNS)
	}
	width := duration * 100 * a.timelineZoom.Peek()
	if width < 320 {
		width = 320
	}
	// 加上标签列宽度：标签占画布前 150px，刻度/Clip/播放头的百分比
	// 都相对剩余区域计算，画布一旦被截断，三者就不再对应同一时间坐标。
	return float32(width) + timelineLabelW
}

// setTimelineZoom 限制缩放范围，避免过小无法编辑或过大导致布局溢出。
func (a *app) setTimelineZoom(value float64) {
	if value < 0.25 {
		value = 0.25
	}
	if value > 8 {
		value = 8
	}
	old := a.timelineZoom.Peek()
	if old <= 0 {
		old = 1
	}
	if value == old {
		return
	}
	// 以当前可视区域中心对应的时间为锚点缩放，避免每次点击 +/-
	// 都把用户正在编辑的片段甩出视口。ScrollTo 会在新布局完成后应用。
	canvasWidth := a.timelineCanvasWidth()
	viewportWidth := canvasWidth - a.timelineScroll.MaxX()
	if viewportWidth < 1 {
		viewportWidth = 1
	}
	anchorX := a.timelineScroll.X() + viewportWidth/2
	newX := anchorX*float32(value/old) - viewportWidth/2
	if newX < 0 {
		newX = 0
	}
	a.timelineZoom.Set(value)
	a.timelineScroll.ScrollTo(newX, a.timelineScroll.Y())
}

// timelineLabelW 是每行左侧 Sticky 标签宽度，刻度与台词块据此对齐。
// 需要容纳「选择框 + 较长轨道名 + 删除按钮」，过窄会导致轨道名被截断。
const timelineLabelW = 200

// stickyLabel 把一段内容钉在滚动视口左缘：Position Sticky + Left 0，
// 横向滚动/缩放时标签固定不动，各行标签天然对齐。不透明背景遮住
// 从其下滚过的片段。
func stickyLabel(children func()) ui.Element {
	return ui.Row().
		Style(s.Position(s.Sticky), s.Left(0), s.Width(timelineLabelW), s.NoShrink(true),
			s.Align(s.Center), s.Gap(5), s.PaddingX(4), s.Background(card)).
		Children(children)
}

// originalLineLabel 是「原始台词」一行的固定标签（含原声选择框）。
func (a *app) originalLineLabel() ui.Element {
	return stickyLabel(func() {
		a.audioTrackCheckbox(audioTrackOriginal, "原声")
		ui.Text("原始台词").Style(s.FontSize(fsMicro), s.TextColor(ink2), s.NoWrap(true))
	})
}

// trackStickyLabel 是一条轨道的固定标签（选择框 + 名称 + 删除）。
func (a *app) trackStickyLabel(tr model.Track) ui.Element {
	return stickyLabel(func() { a.trackLabelContent(tr) })
}

// originalLineLane 是原始台词参考轨：左侧固定标签 + 右侧逐句台词块。
func (a *app) originalLineLane() {
	ui.Row().Style(s.Height(28), s.Align(s.Center), s.Gap(8)).Children(func() {
		a.originalLineLabel()
		ui.Box().Style(s.Grow(1), s.Height(s.Fill), s.Position(s.Relative), s.Radius(6), s.Background(surfaceSubtle)).Children(func() {
			ui.For(
				func() []line { return a.currentGet().Lines },
				func(ln line) int { return ln.ID },
				func(ln line) { a.lineBlock(ln) },
			)
		})
	})
}

// audioTrackCheckbox 画出勾选框样式的播放音轨选择器：
// 样式是勾选框（✓），行为仍是单选——勾选哪条就播放哪条。
func (a *app) audioTrackCheckbox(trackID, name string) {
	checked := func() bool { return a.audioTrackSel.Get() == trackID }
	ui.Box().
		Role(ui.RoleButton).
		Focusable().
		Label("选择播放音轨："+name).
		Tooltip("勾选后播放该音轨").
		OnClick(func() { a.selectAudioTrack(trackID) }).
		Style(s.Width(14), s.Height(14), s.Radius(4), s.NoShrink(true), s.Cursor(s.CursorPointer),
			s.Align(s.Center), s.Justify(s.Center),
			s.Dynamic(func() s.Attr {
				if checked() {
					return s.Of(s.Background(accent), s.BorderWidth(1), s.BorderColor(accent))
				}
				return s.Of(s.Background(card), s.BorderWidth(1), s.BorderColor(ruleStrong))
			})).
		Children(func() {
			ui.Show(checked, func() {
				ui.Icon(icoCheck).Style(s.Width(10), s.Height(10), s.TextColor(s.RGB(255, 255, 255)))
			})
		})
}

// trackLabelContent 是轨道标签内容：每条音频轨前面都有播放选择框，
// 已保存的配音版本额外提供删除入口；视频轨没有声音，只显示状态点。
func (a *app) trackLabelContent(tr model.Track) {
	current := a.currentGet()
	key := playbackTrackKey(&current, tr.ID)
	if key == "" {
		if tr.Enabled {
			dot(okCol, 6)
		} else {
			dot(ink3, 6)
		}
		ui.Text(tr.Name).Style(s.FontSize(fsMicro), s.TextColor(ink2), s.MaxLines(1), s.Ellipsis("…"), s.NoWrap(true), s.Grow(1))
		return
	}
	a.audioTrackCheckbox(key, tr.Name)
	ui.Text(tr.Name).Style(s.FontSize(fsMicro), s.TextColor(ink2), s.MaxLines(1), s.Ellipsis("…"), s.NoWrap(true), s.Grow(1))
	if versionID := audioVersionTrackID(&current, tr.ID); versionID != "" {
		rowActionIcon("删除音轨", icoTrash, func() { a.deleteAudioTrack(versionID) })
	} else {
		rowActionIcon("删除音轨", icoTrash, func() { a.deleteTimelineTrack(tr.ID) })
	}
}

// timelineTrackLane 显示一条真实 Timeline 轨道及其 Clip。
// 最左侧是 Sticky 固定标签（选择框 + 名称 + 删除），其余是可滚动的片段区。
func (a *app) timelineTrackLane(tr model.Track) {
	ui.Row().Style(s.Height(28), s.Align(s.Center), s.Gap(8)).Children(func() {
		a.trackStickyLabel(tr)
		var lane ui.Element
		lane = ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative), s.Radius(6), s.Background(surfaceSubtle)).Children(func() {
			ui.For(
				func() []model.Clip { return tr.Clips },
				func(cl model.Clip) string { return cl.ID },
				func(cl model.Clip) {
					a.timelineClipBlock(tr.ID, cl, tr.Enabled, func() float32 { return lane.Bounds().W })
				},
			)
		})
	})
}

// timelineClipBlock 的几何位置完全由 Clip.StartNS / DurationNS 决定。
// 拖动只更新 Clip.StartNS，不触碰 Line.Start / Line.End。
func (a *app) timelineClipBlock(trackID string, cl model.Clip, trackEnabled bool, laneWidth func() float32) {
	var pressX, laneW float32
	var moved bool
	lineID, _ := strconv.Atoi(cl.LineID)
	fillColor, borderColor, labelColor := s.RGBA(18, 166, 111, 0.18), okBorder, okInk
	if !trackEnabled {
		fillColor, borderColor, labelColor = s.RGBA(120, 130, 140, 0.10), rule, ink3
	}
	ui.Box().
		Role(ui.RoleButton).
		Focusable().
		Label("配音片段，拖动可调整位置").
		Tooltip(fmt.Sprintf("开始 %.3fs · 结束 %.3fs · 时长 %.3fs", model.NStoSeconds(cl.StartNS), model.NStoSeconds(cl.EndNS()), model.NStoSeconds(cl.DurationNS()))).
		OnClick(func() {
			current := a.currentPeek()
			if key := playbackTrackKey(&current, trackID); key != "" && a.audioTrackSel.Peek() != key {
				a.selectAudioTrack(key)
			}
			if lineID > 0 {
				a.selectLine(lineID)
				a.revealLine(lineID)
			}
		}).
		OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button != 0 {
					return
				}
				pressX = ev.Window.X
				laneW = laneWidth()
				if laneW <= 0 {
					laneW = 1
				}
				moved = false
			case ui.PointerMove:
				if ev.Button == 0 && ev.Window.X != pressX {
					moved = true
				}
			case ui.PointerRelease:
				if !moved || laneW <= 0 {
					return
				}
				duration := a.currentPeek().Timeline.DurationNS
				if duration <= 0 {
					duration = model.SecondsToNS(a.currentPeek().Duration)
				}
				delta := int64(float64(ev.Window.X-pressX) / float64(laneW) * float64(duration))
				newStart := cl.StartNS + delta
				if newStart < 0 {
					newStart = 0
				}
				// 拖动松开时提交一条命令（方案 §9.5：一次用户操作 = 一条命令）。
				a.updateTracked("移动配音片段", func(p *project) []string {
					moveTimelineClip(p, trackID, cl.ID, newStart)
					return nil
				})
				a.rebuildTimelineVersionAudio(trackID)
			}
		}).
		Style(
			s.Position(s.Absolute), s.Top(3), s.Height(22), s.Radius(5),
			s.PaddingX(5), s.Overflow(s.Clip), s.Cursor(s.CursorPointer),
			s.Dynamic(func() s.Attr {
				p := a.currentPeek()
				duration := p.Timeline.DurationNS
				if duration <= 0 {
					duration = model.SecondsToNS(p.Duration)
				}
				if duration <= 0 {
					return s.Of(s.Left(s.Percent(0)), s.Width(s.Percent(0.5)))
				}
				left := float32(float64(cl.StartNS) / float64(duration) * 100)
				width := float32(float64(cl.DurationNS()) / float64(duration) * 100)
				if width < 0.35 {
					width = 0.35
				}
				if left+width > 100 {
					width = max(0.0, 100-left)
				}
				return s.Of(s.Left(s.Percent(left)), s.Width(s.Percent(width)), s.Background(fillColor), s.BorderWidth(1), s.BorderColor(borderColor))
			}),
		).
		Children(func() {
			ui.Text(func() string {
				if lineID > 0 {
					return fmt.Sprintf("台词 %02d", lineID)
				}
				return "音频片段"
			}).
				Style(s.FontSize(fsMicro-1), s.TextColor(labelColor), s.NoWrap(true), s.MaxLines(1))
			trimHandle := func(left bool) ui.Element {
				var fromX, width float32
				return ui.Box().
					Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Width(5), s.Cursor(s.CursorResizeEW), s.Background(s.RGBA(18, 166, 111, 0.75))).
					OnPointer(func(ev ui.PointerEvent) {
						switch ev.Kind {
						case ui.PointerPress:
							if ev.Button != 0 {
								return
							}
							fromX, width = ev.Window.X, laneWidth()
						case ui.PointerRelease:
							if width <= 0 {
								return
							}
							duration := a.currentPeek().Timeline.DurationNS
							if duration <= 0 {
								duration = model.SecondsToNS(a.currentPeek().Duration)
							}
							delta := int64(float64(ev.Window.X-fromX) / float64(width) * float64(duration))
							a.updateTracked("裁剪配音片段", func(p *project) []string {
								trimTimelineClip(p, trackID, cl.ID, delta, left)
								return nil
							})
							a.rebuildTimelineVersionAudio(trackID)
						}
					}).
					Style(s.Dynamic(func() s.Attr {
						if left {
							return s.Left(0)
						}
						return s.Right(0)
					}))
			}
			trimHandle(true)
			trimHandle(false)
		})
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
						p := a.currentPeek()
						out := make([]line, 0, 4)
						for _, ln := range p.Lines {
							if ln.SpeakerID == sp.ID {
								out = append(out, ln)
							}
						}
						return out
					},
					func(ln line) int { return ln.ID },
					func(ln line) { a.lineBlock(ln) },
				)
			})
	})
}

func (a *app) lineBlock(ln line) {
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
				p := a.currentPeek()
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
		snap := p.Snapshot()
		if w, h := snap.VideoWidth, snap.VideoHeight; w > 0 && h > 0 {
			return float32(w) / float32(h)
		}
	}
	return 16.0 / 9.0
}

// ---------- 右侧：检查器 ----------
