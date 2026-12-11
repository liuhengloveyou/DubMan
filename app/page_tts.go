package app

import (
	"fmt"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ttsPage 对应左侧导航的「转语音」：大文本框 + 语言/声音选择 + 结果区。
func (a *app) ttsPage() {
	a.watchTTS()
	ui.Column().Style(fill).Children(func() {
		a.pageHeader(1252, "文本转语音", func() {
			secondaryWithIcon("声音库", icoWave, func() { a.goPage(pageVoices) })
		})

		ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.Padding(18, 36, 16, 36), s.MaxWidth(1252), s.AlignSelf(s.Center),
			s.Gap(16), s.Overflow(s.Clip)).Children(func() {
			a.ttsTextPanel()
			a.ttsVoicePanel()
		})

		a.ttsResultPanel()
	})
}

func (a *app) ttsTextPanel() {
	ui.Column().
		Style(s.Grow(1), s.Height(s.Fill), cardStyle, s.Padding(16), s.Gap(10)).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
				ui.Text("朗读文本").Style(h3)
				ui.Box().Style(s.Grow(1))
				ui.Text(func() string {
					used := utf8.RuneCountInString(a.ttsText.Get())
					left := ttsMaxChars - used
					if left < 0 {
						left = 0
					}
					return fmt.Sprintf("已输入 %d / %d 字", used, ttsMaxChars)
				}).Style(s.FontSize(fsCaption), s.TextColor(ink3))
				ui.Button("清空文本").
					OnClick(a.clearTTSInput).
					Style(s.Padding(5, 8), s.FontSize(fsMicro), s.Background(s.Transparent), s.BorderWidth(0), s.TextColor(ink2))
			})

			ui.TextArea(a.ttsText).
				Lines(10, 30).
				MaxLength(ttsMaxChars).
				Placeholder("输入要朗读的文字…").
				Label("朗读文本").
				Style(
					s.Grow(1), s.Width(s.Fill), s.FontSize(fsCard), s.LineHeight(1.75),
					s.Padding(14), s.Radius(10),
					// 输入槽做成「凹」面：灰底 + 描边，和白卡拉开一层，正文区也不刺眼。
					s.Background(surfaceSubtle), s.BorderWidth(1), s.BorderColor(rule),
				)

			ui.Row().Style(s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Icon(icoInfo).Style(s.Width(13), s.Height(13), s.TextColor(ink3))
				ui.Text("文字与声音样本都只在本机处理，不会上传。").Style(s.FontSize(fsMicro), s.TextColor(ink3))
			})
		})
}

func (a *app) ttsVoicePanel() {
	ui.Column().Style(s.Width(392), s.Height(s.Fill), s.NoShrink(true), s.Gap(12)).Children(func() {
		ui.Column().Style(cardStyle, s.Padding(14), s.Gap(7), s.NoShrink(true)).Children(func() {
			ui.Text("文本语言").Style(s.FontSize(fsCaption), s.FontWeight(s.Semibold), s.TextColor(ink))
			ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
				ui.Box().
					Style(s.PaddingX(7), s.PaddingY(2.5), s.Radius(999), s.Background(accentSoft), s.NoShrink(true)).
					Children(func() {
						ui.Text(func() string { return a.ttsLanguage() }).
							Style(s.FontSize(fsMicro), s.FontWeight(s.Semibold), s.TextColor(accentInk), s.NoWrap(true))
					})
				ui.Text("跟随所选声音的样本语言").Style(s.FontSize(fsMicro), s.TextColor(ink3))
			})
		})

		ui.Column().Style(s.Grow(1), cardStyle, s.Padding(14), s.Gap(9)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Text("声音库").Style(s.FontSize(fsCaption), s.FontWeight(s.Semibold), s.TextColor(ink))
				ui.Box().Style(s.Grow(1))
				ui.Text(func() string { return fmt.Sprintf("%d 个", len(a.voices.Get())) }).
					Style(s.FontSize(fsMicro), s.TextColor(ink3))
			})

			ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Gap(8), s.PaddingRight(4)).Children(func() {
					ui.For(
						func() []voice { return a.voices.Get() },
						func(v voice) string { return v.ID },
						func(v voice) { a.ttsVoiceItem(v) },
					)
					ui.Show(func() bool { return len(a.voices.Get()) == 0 }, func() {
						ui.Column().Style(s.Padding(24, 16), s.Align(s.Center), s.Gap(8)).Children(func() {
							ui.Icon(icoMic).Style(s.Width(24), s.Height(24), s.TextColor(ink3))
							ui.Text("声音库是空的").Style(s.FontSize(fsCaption), s.FontWeight(s.Medium), s.TextColor(ink2))
							ui.Text("这个页面用你克隆过的声音来读文字，先去克隆一个。").
								Style(s.FontSize(fsMicro), s.TextColor(ink3), s.Align(s.Center))
							ui.Button("去克隆声音").
								OnClick(func() { a.startClone("") }).
								Style(s.Padding(6, 10), s.FontSize(fsCaption), s.Background(accentSoft),
									s.BorderWidth(0), s.TextColor(accentInk), s.Radius(8))
						})
					})
				})
			})

			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Button("选择模型").
					Tooltip("选择并下载语音模型").
					OnClick(func() { a.modelDialogOpen.Set(true) }).
					Style(s.Padding(8, 12), s.FontSize(fsMicro), s.FontWeight(s.Medium), s.Radius(9),
						s.Background(card), s.BorderWidth(1), s.BorderColor(rule), s.TextColor(ink2))
				ui.Box().Style(s.Grow(1))
				primaryWithIcon("生成语音", icoSpark, a.generateTTS).
					Disabled(func() bool {
						if a.ttsWorking.Get() || utf8.RuneCountInString(a.ttsText.Get()) == 0 || len(a.voices.Get()) == 0 {
							return true
						}
						v := pickTTSVoice(a.voices.Get(), a.ttsVoiceID.Get())
						return v == nil || v.SamplePath == "" || !a.modelAvailable.Get()
					})
			})
			ui.Show(func() bool {
				return !a.ttsWorking.Get() && a.ttsBlockReason() != ""
			}, func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					ui.Icon(icoInfo).Style(s.Width(12), s.Height(12), s.TextColor(warnCol))
					ui.Text(a.ttsBlockReason).Style(s.Grow(1), s.FontSize(fsMicro), s.TextColor(warnCol))
					ui.Show(func() bool { return len(a.voices.Get()) == 0 }, func() {
						ui.Button("去克隆声音").OnClick(func() { a.startClone("") }).
							Style(s.Padding(3, 6), s.FontSize(fsMicro), s.Background(accentSoft),
								s.BorderWidth(0), s.TextColor(accentInk), s.Radius(7))
					})
					ui.Show(func() bool {
						return a.ttsBlockReason() == "需先选择并下载模型后才能生成"
					}, func() {
						ui.Button("选择模型").OnClick(func() { a.modelDialogOpen.Set(true) }).
							Style(s.Padding(3, 6), s.FontSize(fsMicro), s.Background(accentSoft),
								s.BorderWidth(0), s.TextColor(accentInk), s.Radius(7))
					})
				})
			})
		})
	})
}

func (a *app) ttsVoiceItem(v voice) {
	selected := func() bool { return a.ttsVoiceID.Get() == v.ID }
	ui.Column().
		Style(
			s.Width(s.Fill), s.Padding(10), s.Gap(8), s.Radius(9),
			s.Cursor(s.CursorPointer), s.BorderWidth(1),
			s.Dynamic(func() s.Attr {
				if selected() {
					return s.Of(s.Background(accentSoft), s.BorderColor(accent))
				}
				return s.Of(s.Background(surfaceSubtle), s.BorderColor(s.Transparent))
			}),
		).
		OnClick(func() { a.ttsVoiceID.Set(v.ID) }).
		Children(func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				avatar(v.Name, v.Color, 34)
				ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
					ui.Text(v.Name).Style(s.FontSize(fsCaption), s.FontWeight(s.Semibold), s.TextColor(ink),
						s.MaxLines(1), s.Ellipsis("…"))
					ui.Text(v.Desc).Style(s.FontSize(fsMicro), s.TextColor(ink3), s.MaxLines(1), s.Ellipsis("…"))
				})
				pill(v.Lang, ink2, line2)
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				playing := func() bool { return a.ttsSamplePlaying(v.ID) }
				label := func() string {
					if playing() {
						return "停止试听"
					}
					return "试听样本"
				}
				ui.Button("").
					Label(label).
					OnClick(func() { a.toggleTTSSample(v) }).
					Style(s.Padding(4, 8), s.FontSize(fsMicro), s.Background(s.Transparent),
						s.BorderWidth(0), s.TextColor(accentInk)).
					Children(func() {
						ui.Icon(func() *ui.SVG {
							if playing() {
								return icoPause
							}
							return icoPlay
						}).Style(s.Width(11), s.Height(11), s.TextColor(accentInk))
						ui.Text(label).Style(s.NoWrap(true))
					})
				ui.Box().Style(s.Grow(1))
				ui.Show(selected, func() {
					ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
						ui.Icon(icoCheck).Style(s.Width(12), s.Height(12), s.TextColor(accentInk))
						ui.Text("已选用").Style(s.FontSize(fsMicro), s.TextColor(accentInk))
					})
				})
			})
		})
}

// ttsState 决定底部状态栏显示哪一态：生成中 > 错误 > 结果。
// 三态共用同一条栏，避免状态切换时把上方内容往下挤。
func (a *app) ttsState() int {
	switch {
	case a.ttsWorking.Get():
		return 1
	case a.ttsError.Get() != "":
		return 2
	case a.ttsResultPath.Get() != "":
		return 3
	default:
		return 0
	}
}

// ttsResultPanel 是页面底部的固定状态栏：白底 + 顶部分隔线，
// 与上面的灰画布断开，看起来是「底板」而不是又一张卡片。
func (a *app) ttsResultPanel() {
	ui.DynamicOn(a.ttsState, func(state int) {
		if state == 0 {
			// 待命时不占位，让内容区铺满。
			ui.Box().Style(s.Height(0), s.NoShrink(true))
			return
		}

		ui.Box().
			Style(
				s.Width(s.Fill), s.NoShrink(true),
				s.Background(card),
				s.BorderWidth(1, 0, 0, 0), s.BorderColor(rule),
			).
			Children(func() {
				ui.Row().
					Style(
						s.Width(s.Fill), s.MaxWidth(1252), s.AlignSelf(s.Center),
						s.Padding(13, 36), s.Gap(12), s.Align(s.Center),
					).
					Children(func() {
						switch state {
						case 1:
							ui.Box().
								Style(s.Width(30), s.Height(30), s.Radius(9), s.Background(accentSoft),
									s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).
								Children(func() {
									ui.Spinner().Style(s.Width(15), s.Height(15))
								})
							ui.Column().Style(s.Gap(1), s.Grow(1)).Children(func() {
								ui.Text("正在生成语音").Style(s.FontSize(fsBody), s.FontWeight(s.Medium), s.TextColor(ink))
								ui.Text("完成后会自动播放，先去别的页面也没关系。").
									Style(s.FontSize(fsMicro), s.TextColor(ink3))
							})
							ui.Button("取消").OnClick(a.cancelTTS).
								Style(s.Padding(7, 12), s.FontSize(fsMicro), s.Radius(8),
									s.Background(card), s.BorderWidth(1), s.BorderColor(rule), s.TextColor(ink2))

						case 2:
							ui.Box().
								Style(s.Width(30), s.Height(30), s.Radius(9), s.Background(badSurface),
									s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).
								Children(func() {
									ui.Icon(icoInfo).Style(s.Width(15), s.Height(15), s.TextColor(badCol))
								})
							ui.Column().Style(s.Gap(1), s.Grow(1)).Children(func() {
								ui.Text("生成失败").Style(s.FontSize(fsBody), s.FontWeight(s.Medium), s.TextColor(ink))
								ui.Text(func() string { return a.ttsError.Get() }).
									Style(s.FontSize(fsMicro), s.TextColor(badCol), s.LineHeight(1.4), s.MaxLines(2), s.Ellipsis("…"))
							})
							ui.Button("重试").OnClick(a.generateTTS).
								Style(s.Padding(7, 14), s.FontSize(fsMicro), s.FontWeight(s.Medium), s.Radius(8),
									s.Background(card), s.BorderWidth(1), s.BorderColor(badBorder), s.TextColor(badCol))

						case 3:
							ui.Box().
								Style(s.Width(30), s.Height(30), s.Radius(9), s.Background(okSurface),
									s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).
								Children(func() {
									ui.Icon(icoCheck).Style(s.Width(15), s.Height(15), s.TextColor(okCol))
								})
							ui.Column().Style(s.Gap(2), s.NoShrink(true)).Children(func() {
								ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
									ui.Text("已生成").Style(s.FontSize(fsBody), s.FontWeight(s.Medium), s.TextColor(ink))
									ui.Box().
										Style(s.PaddingX(7), s.PaddingY(2.5), s.Radius(999), s.Background(line2), s.NoShrink(true)).
										Children(func() {
											ui.Text(func() string { return fmt.Sprintf("%.1f 秒", a.ttsDuration.Get()) }).
												Style(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(ink2), s.NoWrap(true))
										})
								})
								ui.Text(func() string { return a.ttsText.Get() }).
									Style(s.FontSize(fsMicro), s.TextColor(ink3), s.MaxLines(1), s.Ellipsis("…"))
							})
							// 波形夹在中间，吃掉剩余宽度；结果条本身不再是一张大卡片。
							wave := ui.Box().
								Style(
									s.Grow(1), s.Height(38), s.MaxWidth(420),
									s.Radius(9), s.Background(surfaceSubtle), s.Padding(5, 9),
									s.BorderWidth(1), s.BorderColor(rule), s.NoShrink(true),
								).
								Draw(func(pt *ui.Painter, r ui.Rect) {
									drawAudioPeaks(pt, r, a.ttsPeaks.Peek(), accent.Alpha(0.85), s.RGBA(25, 28, 35, 0.14))
								})
							ui.Effect(func() { a.ttsPeaks.Get(); wave.Repaint() })
							ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
								ui.Button("").
									Label(func() string {
										if a.resultPlaying() {
											return "停止播放"
										}
										return "再听一次"
									}).
									OnClick(a.toggleTTSResult).
									Style(s.PaddingX(12), s.PaddingY(6), s.Radius(8), s.Gap(6),
										s.FontSize(fsMicro), s.FontWeight(s.Medium),
										s.Background(s.Transparent), s.BorderWidth(0), s.TextColor(ink2)).
									Children(func() {
										ui.Icon(func() *ui.SVG {
											if a.resultPlaying() {
												return icoPause
											}
											return icoPlay
										}).Style(s.Width(13), s.Height(13), s.TextColor(ink2))
										ui.Text(func() string {
											if a.resultPlaying() {
												return "停止播放"
											}
											return "再听一次"
										}).Style(s.NoWrap(true))
									})
								primaryWithIcon("保存音频", icoExport, a.saveTTS)
							})
						}
					})
			})
	})
}
