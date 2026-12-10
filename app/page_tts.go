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
	ui.Column().Style(fill, s.Background(canvas)).Children(func() {
		ui.Row().
			Style(s.Padding(24, 36, 16, 36), s.Align(s.End), s.Justify(s.SpaceBetween), s.NoShrink(true)).
			Children(func() {
				ui.Column().Style(s.Gap(5)).Children(func() {
					ui.Text("文本转语音").Style(h1)
					ui.Text("输入文字，选一个克隆好的声音，生成本地语音。").Style(s.FontSize(13), s.TextColor(ink2))
				})
				secondaryWithIcon("声音库", icoWave, func() { a.goPage(1) })
			})

		ui.Row().Style(s.Grow(1), s.Padding(0, 36, 14, 36), s.Gap(16), s.Overflow(s.Clip)).Children(func() {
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
			ui.Row().Style(s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Text("朗读文本").Style(h3)
				ui.Box().Style(s.Grow(1))
				ui.Text(func() string {
					used := utf8.RuneCountInString(a.ttsText.Get())
					left := ttsMaxChars - used
					if left < 0 {
						left = 0
					}
					return fmt.Sprintf("已输入 %d / %d 字", used, ttsMaxChars)
				}).Style(s.FontSize(10.5), s.TextColor(ink3))
				ui.Button("清空文本").
					OnClick(a.clearTTSInput).
					Style(s.Padding(5, 8), s.FontSize(10), s.Background(s.Transparent), s.BorderWidth(0), s.TextColor(ink2))
			})

			ui.TextArea(a.ttsText).
				Lines(10, 30).
				MaxLength(ttsMaxChars).
				Placeholder("输入要朗读的文字…").
				Label("朗读文本").
				Style(
					s.Grow(1), s.Width(s.Fill), s.FontSize(14), s.LineHeight(1.7),
					s.Padding(14), s.Radius(9), s.BorderWidth(1), s.BorderColor(rule),
				)

			ui.Row().Style(s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Icon(icoInfo).Style(s.Width(13), s.Height(13), s.TextColor(ink3))
				ui.Text("文字与声音样本都只在本机处理，不会上传。").Style(s.FontSize(10), s.TextColor(ink3))
			})
		})
}

func (a *app) ttsVoicePanel() {
	ui.Column().Style(s.Width(392), s.Height(s.Fill), s.NoShrink(true), s.Gap(12)).Children(func() {
		ui.Column().Style(cardStyle, s.Padding(14), s.Gap(7), s.NoShrink(true)).Children(func() {
			ui.Text("文本语言").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(ink))
			ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
				ui.Box().
					Style(s.PaddingX(7), s.PaddingY(2.5), s.Radius(999), s.Background(accentSoft), s.NoShrink(true)).
					Children(func() {
						ui.Text(func() string { return a.ttsLanguage() }).
							Style(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(accentInk), s.NoWrap(true))
					})
				ui.Text("跟随所选声音的样本语言").Style(s.FontSize(10), s.TextColor(ink3))
			})
		})

		ui.Column().Style(s.Grow(1), cardStyle, s.Padding(14), s.Gap(10)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Text("声音库").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(ink))
				ui.Box().Style(s.Grow(1))
				ui.Text(func() string { return fmt.Sprintf("%d 个", len(a.voices.Get())) }).
					Style(s.FontSize(10), s.TextColor(ink3))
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
							ui.Text("声音库是空的").Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(ink2))
							ui.Text("这个页面用你克隆过的声音来读文字，先去克隆一个。").
								Style(s.FontSize(10), s.TextColor(ink3), s.Align(s.Center))
							ui.Button("去克隆声音").
								OnClick(func() { a.startClone("") }).
								Style(s.Padding(6, 10), s.FontSize(10.5), s.Background(accentSoft),
									s.BorderWidth(0), s.TextColor(accentInk), s.Radius(8))
						})
					})
				})
			})

			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Button("选择模型").
					Tooltip("选择并下载语音模型").
					OnClick(func() { a.modelDialogOpen.Set(true) }).
					Style(s.Padding(8, 12), s.FontSize(11), s.FontWeight(s.Medium), s.Radius(9),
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
			ui.Show(func() bool { return !a.modelAvailable.Get() }, func() {
				ui.Text("需先选择并下载模型后才能生成。").
					Style(s.FontSize(9.5), s.TextColor(warnCol))
			})
			ui.Show(func() bool {
				v := pickTTSVoice(a.voices.Get(), a.ttsVoiceID.Get())
				return v != nil && v.SamplePath == ""
			}, func() {
				ui.Text("所选声音缺少样本，请重新克隆后再生成。").
					Style(s.FontSize(9.5), s.TextColor(warnCol))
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
				return s.Of(s.Background(card), s.BorderColor(rule))
			}),
		).
		OnClick(func() { a.ttsVoiceID.Set(v.ID) }).
		Children(func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				avatar(v.Name, v.Color, 34)
				ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
					ui.Text(v.Name).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(ink),
						s.MaxLines(1), s.Ellipsis("…"))
					ui.Text(v.Desc).Style(s.FontSize(10), s.TextColor(ink3), s.MaxLines(1), s.Ellipsis("…"))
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
					Style(s.Padding(4, 8), s.FontSize(10), s.Background(s.Transparent),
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
						ui.Text("已选用").Style(s.FontSize(10), s.TextColor(accentInk))
					})
				})
			})
		})
}

func (a *app) ttsResultPanel() {
	ui.Show(func() bool { return a.ttsWorking.Get() }, func() {
		ui.Row().Style(s.Padding(0, 36, 10, 36), s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Spinner().Style(s.Width(13), s.Height(13))
			ui.Text("正在生成语音，完成后会自动播放。").Style(s.FontSize(11), s.TextColor(ink2))
			ui.Box().Style(s.Grow(1))
			ui.Button("取消").OnClick(a.cancelTTS).Style(s.Padding(4, 8), s.FontSize(10))
		})
	})
	ui.Show(func() bool { return a.ttsError.Get() != "" }, func() {
		ui.Row().Style(s.Padding(0, 36, 10, 36), s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Text(func() string { return a.ttsError.Get() }).
				Style(s.FontSize(10.5), s.TextColor(badCol), s.Grow(1))
			ui.Button("重试").OnClick(a.generateTTS).Style(s.Padding(4, 8), s.FontSize(10), s.TextColor(accentInk))
		})
	})
	ui.Show(func() bool { return a.ttsResultPath.Get() != "" }, func() {
		ui.Column().
			Style(s.Padding(0, 36, 22, 36), s.NoShrink(true)).
			Children(func() {
				ui.Column().Style(cardStyle, s.Padding(14), s.Gap(10)).Children(func() {
					ui.Row().Style(s.Align(s.Center)).Children(func() {
						ui.Text("生成结果").Style(h3)
						ui.Box().
							Style(s.PaddingX(7), s.PaddingY(2.5), s.Radius(999), s.Background(line2), s.NoShrink(true)).
							Children(func() {
								ui.Text(func() string { return fmt.Sprintf("%.1f 秒", a.ttsDuration.Get()) }).
									Style(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(ink2), s.NoWrap(true))
							})
						ui.Box().Style(s.Grow(1))
						ui.Button("").
							Label(func() string {
								if a.resultPlaying() {
									return "停止播放"
								}
								return "再听一次"
							}).
							OnClick(a.toggleTTSResult).
							Style(s.PaddingX(13), s.PaddingY(7), s.Radius(9), s.Gap(7),
								s.FontSize(12), s.FontWeight(s.Medium),
								s.Background(card), s.BorderWidth(1), s.BorderColor(rule), s.TextColor(ink)).
							Children(func() {
								ui.Icon(func() *ui.SVG {
									if a.resultPlaying() {
										return icoPause
									}
									return icoPlay
								}).Style(s.Width(15), s.Height(15), s.TextColor(ink2))
								ui.Text(func() string {
									if a.resultPlaying() {
										return "停止播放"
									}
									return "再听一次"
								}).Style(s.NoWrap(true))
							})
						secondaryWithIcon("保存音频", icoExport, a.saveTTS)
					})
					wave := ui.Box().
						Style(s.Height(46), s.Width(s.Fill), s.Radius(8), s.Background(s.Hex("#F8F9FB")), s.Padding(5, 8)).
						Draw(func(pt *ui.Painter, r ui.Rect) {
							drawAudioPeaks(pt, r, a.ttsPeaks.Peek(), accent.Alpha(0.85), s.RGBA(25, 28, 35, 0.12))
						})
					ui.Effect(func() { a.ttsPeaks.Get(); wave.Repaint() })
					ui.Text(func() string { return a.ttsText.Get() }).
						Style(s.FontSize(11), s.TextColor(ink2), s.LineHeight(1.5), s.MaxLines(3), s.Ellipsis("…"))
				})
			})
	})
}
