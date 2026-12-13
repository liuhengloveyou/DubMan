package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"DubMan/internal/download"
	"DubMan/internal/engine"
	"DubMan/internal/jobs"
	"DubMan/internal/media"

	"github.com/egoist/mygo/ui"

	s "github.com/egoist/mygo/style"
)

func (a *app) voicesPage() {
	ui.Column().Style(fill).Children(func() {
		a.pageHeader("声音库", func() {
			primaryWithIcon("克隆新声音", icoMic, func() { a.startClone("") })
		})

		a.onboardingStrip()

		// 工具条单独成一条浮条，和下面的卡片网格同一套语言；
		// 之前它直接漂在灰底上，看上去像无主的输入框。
		ui.Column().Style(s.Padding(18, 36, 0, 36), s.NoShrink(true)).Children(func() {
			ui.Row().
				Style(
					s.Width(s.Fill), s.MaxWidth(1180), s.AlignSelf(s.Center),
					s.Padding(8, 10), s.Gap(10), s.Align(s.Center),
					s.Background(card), s.Radius(10),
					s.BorderWidth(1), s.BorderColor(rule), s.Shadow(shadowCard),
				).
				Children(func() {
					ui.Icon(icoSearch).Style(s.Width(14), s.Height(14), s.TextColor(ink3), s.NoShrink(true))
					ui.TextInput(a.query).
						Placeholder("搜索名字或风格").
						Label("搜索声音").
						Style(s.Width(230), s.FontSize(fsCaption), s.Padding(6, 4), s.Radius(7),
							s.Background(s.Transparent), s.BorderWidth(0))
					ui.Box().Style(s.Grow(1))
					ui.Text(func() string {
						return fmt.Sprintf("%d 个声音", len(a.filteredVoices()))
					}).Style(s.FontSize(fsMicro), s.TextColor(ink3), s.NoShrink(true))
				})
		})

		ui.ScrollView().Style(s.Grow(1)).Children(func() {
			ui.Column().
				Style(s.Padding(12, 36, 40, 36), s.Gap(16), s.Width(s.Fill), s.MaxWidth(1180), s.AlignSelf(s.Center)).
				Children(func() {
					ui.Box().
						Style(s.Columns(s.Repeat(3, s.Fr(1))), s.Gap(16)).
						Children(func() {
							ui.For(
								func() []voice { return a.filteredVoices() },
								func(v voice) string { return v.ID },
								func(v voice) { a.voiceCard(v) },
							)
						})
					ui.Show(func() bool { return len(a.filteredVoices()) == 0 }, func() {
						ui.Column().Style(s.Padding(40), s.Align(s.Center), s.Gap(8)).Children(func() {
							ui.Icon(icoSearch).Style(s.Width(26), s.Height(26), s.TextColor(ink3))
							ui.Text("没有找到匹配的声音").Style(s.FontSize(fsBody), s.FontWeight(s.Medium), s.TextColor(ink2))
							ui.Text("换个关键词，或者克隆一个新声音。").Style(s.FontSize(fsMicro), s.TextColor(ink3))
						})
					})
				})
		})
	})
}

// voiceUsage 统计有多少个项目把这个声音分配给了说话人。
// onboardingStrip 只在新装（无声音、无项目、无已下载模型）时出现，
// 用三步把用户从「声音库」带到两种用法之一。
func (a *app) onboardingStrip() {
	ui.Show(func() bool {
		return len(a.voices.Get()) == 0 && len(a.projects.Get()) == 0 && len(a.modelAvailableIDs.Get()) == 0
	}, func() {
		ui.Column().Style(s.Padding(18, 36, 0, 36), s.NoShrink(true)).Children(func() {
			ui.Column().Style(cardStyle, s.Padding(14), s.Gap(10), s.Width(s.Fill), s.MaxWidth(1180), s.AlignSelf(s.Center)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Icon(icoSpark).Style(s.Width(15), s.Height(15), s.TextColor(accent))
					ui.Text("第一次使用？三步开始本地配音").Style(s.FontSize(fsCard), s.FontWeight(s.Semibold), s.TextColor(ink))
				})
				ui.Box().Style(s.Columns(s.Repeat(3, s.Fr(1))), s.Gap(12)).Children(func() {
					a.onboardingStep("1", "克隆一个声音", "上传样本或朗读录音", "去克隆", func() { a.startClone("") })
					a.onboardingStep("2", "下载语音模型", "选一个模型并等它下载完", "去下载", func() { a.openModelDialog("tts") })
					a.onboardingStep("3", "选一种用法", "读文字，或直接换视频音色", "转语音", func() { a.goPage(pageTTS) })
				})
			})
		})
	})
}

func (a *app) onboardingStep(num, title, desc, action string, onClick func()) {
	ui.Column().Style(s.Padding(12), s.Gap(6), s.Radius(9), s.Background(surfaceSubtle)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Box().Style(s.Width(20), s.Height(20), s.Radius(10), s.Background(accent),
				s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text(num).Style(s.FontSize(fsMicro), s.FontWeight(s.Semibold), s.TextColor(card))
			})
			ui.Text(title).Style(s.FontSize(fsBody), s.FontWeight(s.Medium), s.TextColor(ink))
		})
		ui.Text(desc).Style(s.FontSize(fsMicro), s.TextColor(ink3))
		ui.Box().Style(s.Grow(1))
		ui.Button(action).OnClick(onClick).
			Style(s.Padding(4, 8), s.FontSize(fsMicro), s.Background(card),
				s.BorderWidth(1), s.BorderColor(rule), s.TextColor(accentInk))
	})
}

func (a *app) voiceUsage(id string) int {
	n := 0
	for _, p := range a.projects.Get() {
		for _, sp := range p.Speakers {
			if sp.VoiceID == id {
				n++
				break
			}
		}
	}
	return n
}

func (a *app) filteredVoices() []voice {
	q := strings.ToLower(strings.TrimSpace(a.query.Get()))
	out := make([]voice, 0, len(a.voices.Get()))
	for _, v := range a.voices.Get() {
		if q != "" && !strings.Contains(strings.ToLower(v.Name+" "+v.Desc+" "+v.Lang), q) {
			continue
		}
		out = append(out, v)
	}
	return out
}

func (a *app) voiceCard(v voice) {
	hover := ui.NewSignal(false)
	ui.Column().
		Style(
			cardStyle, s.Padding(14), s.Gap(10),
			s.Background(card), s.Cursor(s.CursorPointer),
			cardHover(hover),
		).
		OnHover(func(in bool) { hover.Set(in) }).
		OnClick(func() { a.voiceDetail.Set(&v) }).
		Children(func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Box().
					Style(
						s.Width(42), s.Height(42), s.Radius(12), s.NoShrink(true),
						s.Background(s.RGBA(speakerColor(v.Color).R, speakerColor(v.Color).G, speakerColor(v.Color).B, 0.13)),
						s.Align(s.Center), s.Justify(s.Center),
					).
					Children(func() {
						ui.Icon(icoWave).Style(s.Width(19), s.Height(19), s.TextColor(speakerColor(v.Color)))
					})
				ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
					ui.Text(v.Name).Style(s.FontSize(fsCard), s.FontWeight(s.Semibold), s.TextColor(ink), s.MaxLines(1), s.Ellipsis("…"))
					ui.Text(v.Desc).Style(s.FontSize(fsCaption), s.TextColor(ink3), s.MaxLines(1), s.Ellipsis("…"))
				})
				pill(v.Lang, ink2, line2)
			})

			ui.Box().
				Style(s.Height(44), s.Width(s.Fill), s.Radius(9), s.Background(surfaceSubtle),
					s.BorderWidth(1), s.BorderColor(rule), s.Shadow(shadowInset), s.Padding(6, 8)).
				Draw(func(pt *ui.Painter, r ui.Rect) {
					drawAudioPeaks(pt, r, v.Peaks, speakerColor(v.Color).Alpha(0.85), s.RGBA(25, 28, 35, 0.12))
				})

			ui.Row().Style(s.Align(s.Center)).Children(func() {
				ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
					ui.Icon(icoFolder).Style(s.Width(12), s.Height(12), s.TextColor(ink3))
					ui.Text(func() string {
						switch n := a.voiceUsage(v.ID); n {
						case 0:
							return "还没用过"
						case 1:
							return "用于 1 个项目"
						default:
							return fmt.Sprintf("用于 %d 个项目", n)
						}
					}).Style(s.FontSize(fsCaption), s.TextColor(ink3))
				})
				ui.Box().Style(s.Grow(1))
				ui.Button("").
					Label(func() string {
						if a.ttsSamplePlaying(v.ID) {
							return "停止试听"
						}
						return "试听"
					}).
					OnClick(func() {
						a.toggleTTSSample(v)
						a.voiceDetail.Set(nil)
					}).
					Style(s.Padding(4, 8), s.FontSize(fsMicro), s.Background(s.Transparent),
						s.BorderWidth(0), s.TextColor(accentInk))
				ui.Text("详情").Style(s.FontSize(fsCaption), s.FontWeight(s.Medium), s.TextColor(accentInk))
				ui.Icon(icoChevR).Style(s.Width(12), s.Height(12), s.TextColor(accentInk))
			})
		})
}

// voiceDetailDialog 是声音的管理面板：改名、描述、语言、样本台词、
// 克隆试听与删除（带确认）。
func (a *app) voiceDetailDialog() {
	// 换一个声音或关闭弹窗时，清掉上一个声音的试听状态与播放。
	ui.Watch(func() *voice { return a.voiceDetail.Get() }, func(v, prev *voice) {
		if v == nil || prev == nil || prev.ID != v.ID {
			a.resetVoicePreview()
		}
	})
	ui.DialogFor(a.voiceDetail, func(v *voice, panel ui.Element) {
		name := ui.NewSignal(v.Name)
		desc := ui.NewSignal(v.Desc)
		lang := ui.NewSignal(v.Lang)
		sampleText := ui.NewSignal(v.SampleText)
		// 自动识别样本台词（本弹窗内的局部状态，弹窗每次打开重建）。
		asrRunning := ui.NewSignal(false)
		asrErr := ui.NewSignal("")
		runASR := func() {
			// 显式动作：点「自动识别」重新转写并覆盖现有文本。
			if asrRunning.Peek() || v.SamplePath == "" {
				return
			}
			if !a.asrModelAvailable() {
				asrErr.Set("先下载「自动识别」模型，才能自动识别样本台词。")
				return
			}
			asrRunning.Set(true)
			asrErr.Set("")
			sample := v.SamplePath
			c := ui.Current()
			go func() {
				text, err := a.transcribeSampleText(sample)
				c.Post(func() {
					asrRunning.Set(false)
					if err != nil {
						asrErr.Set(err.Error())
						return
					}
					if text != "" {
						sampleText.Set(text)
					} else {
						asrErr.Set("没有识别出台词；样本里可能没有人声。")
					}
				})
			}()
		}

		panel.Style(
			s.Width(470), s.MaxHeight(740), s.Padding(0), s.Gap(0),
			s.Radius(16), s.Background(card), s.Overflow(s.Clip),
		)

		// 固定头部：头像 + 名字 + 关闭。
		ui.Row().Style(s.Padding(14, 20, 10, 20), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Box().
				Style(
					s.Width(50), s.Height(50), s.Radius(14),
					s.Background(s.RGBA(speakerColor(v.Color).R, speakerColor(v.Color).G, speakerColor(v.Color).B, 0.13)),
					s.Align(s.Center), s.Justify(s.Center),
				).
				Children(func() {
					ui.Icon(icoWave).Style(s.Width(23), s.Height(23), s.TextColor(speakerColor(v.Color)))
				})
			ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
				ui.Text(func() string { return name.Peek() }).
					Style(s.FontSize(fsDialog), s.FontWeight(s.Bold), s.TextColor(ink))
				ui.Text(func() string {
					if d := strings.TrimSpace(desc.Peek()); d != "" {
						return d
					}
					return "我的克隆 · " + lang.Peek()
				}).Style(s.FontSize(fsCaption), s.TextColor(ink3))
			})
			ghostIconButton("关闭", icoClose, func() { a.voiceDetail.Set(nil) })
		})

		// 中间内容可滚动；下面按功能分块，每块一张卡。
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
			ui.Column().Style(s.Padding(0, 20, 14, 20), s.Gap(8), s.Width(s.Fill)).Children(func() {

				// ── 卡 1：样本（波形 + 试听/停止 + 用途）──
				ui.Column().Style(cardStyle, s.Padding(10), s.Gap(7), s.Background(card)).Children(func() {
					ui.Text("声音样本").Style(s.FontSize(fsCaption), s.FontWeight(s.Semibold), s.TextColor(ink))
					ui.Box().
						Style(s.Height(44), s.Width(s.Fill), s.Radius(9), s.Background(surfaceSubtle), s.Padding(8, 10)).
						Draw(func(pt *ui.Painter, r ui.Rect) {
							drawAudioPeaks(pt, r, v.Peaks, speakerColor(v.Color).Alpha(0.9), s.RGBA(25, 28, 35, 0.12))
						})
					ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
						playing := func() bool { return a.audioPlayingLabel.Get() == "声音样本" }
						ui.Row().
							Role(ui.RoleButton).
							Focusable().
							Label(func() string {
								if playing() {
									return "停止"
								}
								return "试听"
							}).
							Tooltip("播放这条声音样本，播放中点同一按钮停止").
							OnClick(func() {
								if playing() {
									a.closeAudioPlayer()
									return
								}
								a.playAudio(v.SamplePath, "声音样本")
							}).
							Style(
								s.PaddingX(13), s.PaddingY(7), s.Radius(9), s.Gap(7),
								s.FontSize(fsCaption), s.FontWeight(s.Medium), s.Cursor(s.CursorPointer),
								s.Dynamic(func() s.Attr {
									if playing() {
										return s.Of(s.Background(badSurface), s.BorderWidth(1), s.BorderColor(s.Transparent), s.TextColor(badCol))
									}
									return s.Of(s.Background(card), s.BorderWidth(1), s.BorderColor(rule), s.TextColor(ink))
								}),
							).
							Children(func() {
								ui.Icon(func() *ui.SVG {
									if playing() {
										return icoPause
									}
									return icoPlay
								}()).Style(s.Width(13), s.Height(13),
									s.Dynamic(func() s.Attr {
										if playing() {
											return s.TextColor(badCol)
										}
										return s.TextColor(ink2)
									}))
								ui.Text(func() string {
									if playing() {
										return "停止"
									}
									return "试听"
								}).Style(s.NoWrap(true))
							})
						ui.Text(fmt.Sprintf("已用于 %d 个项目", a.voiceUsage(v.ID))).
							Style(s.FontSize(fsCaption), s.TextColor(ink3))
					})
				})

				// ── 卡 2：基本信息（名字、风格描述并排）──
				ui.Column().Style(cardStyle, s.Padding(10), s.Gap(7), s.Background(card)).Children(func() {
					ui.Row().Style(s.Gap(8)).Children(func() {
						ui.Column().Style(s.Gap(5), s.Width(s.Fill)).Children(func() {
							ui.Text("名字").Style(label)
							ui.TextInput(name).
								Placeholder("给这个声音起个名字").
								Label("声音名字").
								Style(s.Width(s.Fill), s.FontSize(fsCaption), s.Padding(7, 9), s.Radius(8), s.BorderWidth(1), s.BorderColor(rule))
						})
						ui.Column().Style(s.Gap(5), s.Width(s.Fill)).Children(func() {
							ui.Text("风格描述").Style(label)
							ui.TextInput(desc).
								Placeholder("例如：温和男声").
								Label("风格描述").
								Style(s.Width(s.Fill), s.FontSize(fsCaption), s.Padding(7, 9), s.Radius(8), s.BorderWidth(1), s.BorderColor(rule))
						})
					})
				})

				// ── 卡 3：样本台词（语言 + 台词 + 自动识别）──
				ui.Column().Style(cardStyle, s.Padding(10), s.Gap(7), s.Background(card)).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text("样本台词").Style(s.FontSize(fsCaption), s.FontWeight(s.Semibold), s.TextColor(ink))
						ui.Select(lang, cloneLangs).
							Label("样本语言").
							Style(s.Width(112), s.FontSize(fsMicro), s.NoShrink(true))
						ui.Box().Style(s.Grow(1))
						ui.Show(func() bool { return asrRunning.Get() }, func() {
							ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
								ui.Spinner().Style(s.Width(11), s.Height(11))
								ui.Text("识别中…").Style(s.FontSize(fsMicro), s.TextColor(ink3))
							})
						}, func() {
							ui.Show(func() bool { return a.asrModelAvailable() && v.SamplePath != "" }, func() {
								ui.Button("").
									Label("自动识别").
									Tooltip("用「自动识别」模型转写样本音频，识别结果会覆盖现有内容").
									OnClick(runASR).
									Style(s.PaddingX(8), s.PaddingY(3), s.Radius(7), s.Gap(5), s.FontSize(fsMicro),
										s.Background(accentSoft), s.BorderWidth(0), s.TextColor(accentInk), s.NoShrink(true)).
									Children(func() {
										ui.Icon(icoSpark).Style(s.Width(11), s.Height(11), s.TextColor(accentInk))
										ui.Text("自动识别").Style(s.NoWrap(true))
									})
							})
						})
					})
					ui.Show(func() bool {
						return sampleTextRequiredForFamily(familyFor(a.modelID.Peek()))
					}, func() {
						ui.Text("这个模型需要样本台词：填参考音频里说的那句话，克隆才会对上文案。").
							Style(s.FontSize(fsMicro), s.TextColor(warnInk), s.LineHeight(1.45))
					})
					ui.TextArea(sampleText).Lines(2, 3).
						Placeholder("样本里念的那句话，例如：大家好，欢迎来到我的频道。").
						Label("声音样本的对应台词").
						Style(s.Width(s.Fill), s.FontSize(fsMicro), s.LineHeight(1.4), s.Padding(6, 8), s.Radius(8), s.BorderWidth(1), s.BorderColor(rule))
					ui.Show(func() bool { return asrErr.Get() != "" }, func() {
						ui.Text(func() string { return asrErr.Get() }).
							Style(s.FontSize(fsMicro), s.TextColor(badCol), s.LineHeight(1.4))
					})
				})

				// ── 卡 4：克隆试听（选模型 + 生成/停止）──
				ui.Column().Style(cardStyle, s.Padding(10), s.Gap(7), s.Background(card)).Children(func() {
					genLabel := func() string {
						if a.voicePreviewPath.Get() != "" {
							return "再生成一次"
						}
						return "生成试听"
					}
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text("克隆试听").Style(s.FontSize(fsCaption), s.FontWeight(s.Semibold), s.TextColor(ink), s.NoWrap(true), s.NoShrink(true))
						ui.Box().Style(s.Grow(1))
						ui.Button("").
							Label("选择模型").
							Tooltip(func() string {
								return "试听用 " + a.modelName(a.modelID.Peek())
							}).
							OnClick(func() { a.openModelDialog("tts") }).
							Style(s.PaddingX(9), s.PaddingY(4), s.Radius(8), s.Gap(5), s.FontSize(fsMicro),
								s.Background(card), s.BorderWidth(1), s.BorderColor(ruleStrong),
								s.TextColor(ink), s.NoShrink(true)).
							Children(func() {
								ui.Icon(icoWave).Style(s.Width(11), s.Height(11), s.TextColor(ink2))
								ui.Text(func() string { return a.modelName(a.modelID.Peek()) }).
									Style(s.NoWrap(true), s.MaxLines(1), s.Ellipsis("…"))
							})
						ui.Button("").
							Label(genLabel).
							Disabled(func() bool {
								return a.voicePreviewID.Get() != "" || len(a.downloadedTTSModelNames()) == 0
							}).
							OnClick(func() { a.generateVoicePreview(v.ID, lang.Peek(), sampleText.Peek()) }).
							Style(
								s.PaddingX(13), s.PaddingY(7), s.Radius(9), s.Gap(7),
								s.FontSize(fsCaption), s.FontWeight(s.Medium), s.NoShrink(true),
								s.Background(accentSoft), s.BorderWidth(1), s.BorderColor(s.Transparent),
								s.TextColor(accentInk),
							).
							Children(func() {
								ui.Icon(icoSpark).Style(s.Width(15), s.Height(15), s.TextColor(accent))
								ui.Text(genLabel).Style(s.NoWrap(true))
							})
					})
					ui.Show(func() bool { return len(a.downloadedTTSModelNames()) == 0 }, func() {
						ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
							ui.Text("还没下载语音模型，下载后才能在这里生成试听。").
								Style(s.FontSize(fsMicro), s.TextColor(warnCol), s.LineHeight(1.4), s.Grow(1))
							ui.Button("去设置").OnClick(func() { a.goPage(pageSettings) }).
								Style(s.PaddingX(9), s.PaddingY(4), s.FontSize(fsMicro), s.TextColor(accentInk))
						})
					})
					ui.Show(func() bool { return a.voicePreviewID.Get() != "" }, func() {
						ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
							ui.Spinner().Style(s.Width(12), s.Height(12))
							ui.Text("正在生成试听，完成后自动播放。").Style(s.FontSize(fsMicro), s.TextColor(ink2))
							ui.Box().Style(s.Grow(1))
							ui.Button("取消").OnClick(a.cancelVoicePreview).
								Style(s.Padding(4, 7), s.FontSize(fsMicro))
						})
					}, func() {
						ui.Show(func() bool { return a.voicePreviewPath.Get() != "" }, func() {
							previewPlaying := func() bool { return a.audioPlayingLabel.Get() == "克隆试听" }
							ui.Row().
								Role(ui.RoleButton).
								Focusable().
								Label(func() string {
									if previewPlaying() {
										return "停止"
									}
									return "再听一次"
								}).
								OnClick(func() {
									if previewPlaying() {
										a.closeAudioPlayer()
										return
									}
									a.playVoicePreview()
								}).
								Style(
									s.PaddingX(13), s.PaddingY(7), s.Radius(9), s.Gap(7),
									s.FontSize(fsCaption), s.FontWeight(s.Medium), s.Cursor(s.CursorPointer),
									s.Background(card), s.BorderWidth(1), s.BorderColor(rule),
									s.Dynamic(func() s.Attr {
										if previewPlaying() {
											return s.Of(s.Background(badSurface), s.BorderColor(s.Transparent), s.TextColor(badCol))
										}
										return s.Attr{}
									}),
								).
								Children(func() {
									ui.Icon(func() *ui.SVG {
										if previewPlaying() {
											return icoPause
										}
										return icoPlay
									}()).Style(s.Width(13), s.Height(13),
										s.Dynamic(func() s.Attr {
											if previewPlaying() {
												return s.TextColor(badCol)
											}
											return s.TextColor(ink2)
										}))
									ui.Text(func() string {
										if previewPlaying() {
											return "停止"
										}
										return "再听一次"
									}).Style(s.NoWrap(true))
								})
						})
					})
					ui.Show(func() bool { return a.voicePreviewErr.Get() != "" }, func() {
						ui.Text(func() string { return a.voicePreviewErr.Get() }).
							Style(s.FontSize(fsMicro), s.TextColor(badCol), s.LineHeight(1.4))
					})
				})
			})
		})

		// 固定在弹窗底部的操作行：删除 / 取消 / 保存。
		ui.Row().Style(s.Padding(12, 20, 16, 20), s.Gap(8), s.Align(s.Center),
			s.BorderWidth(1, 0, 0, 0), s.BorderColor(rule)).Children(func() {
			ui.Button("删除声音").
				Style(s.Background(s.Transparent), s.BorderWidth(0), s.FontSize(fsMicro), s.TextColor(badCol), s.Padding(6, 8)).
				OnClick(func() {
					a.voiceDeleteID = v.ID
					a.voiceDeleteAsk.Set(true)
				})
			ui.Box().Style(s.Grow(1))
			ui.Button("取消").OnClick(func() { a.voiceDetail.Set(nil) })
			ui.PrimaryButton("保存").OnClick(func() {
				n := strings.TrimSpace(name.Peek())
				if n == "" {
					ui.Current().Toast("名字不能为空")
					return
				}
				d := strings.TrimSpace(desc.Peek())
				if d == "" {
					d = "我的克隆 · " + lang.Peek()
				}
				a.updateVoice(v.ID, func(x *voice) {
					x.Name = n
					x.Desc = d
					x.Lang = lang.Peek()
					x.SampleText = strings.TrimSpace(sampleText.Peek())
				})
				a.voiceDetail.Set(nil)
				ui.Current().Toast("已保存")
			})
		})
	})
}

// modelName 返回模型 ID 的展示名；未知 ID 原样返回。
func (a *app) modelName(id string) string {
	for _, m := range download.Models {
		if m.ID == id {
			return m.Name
		}
	}
	return id
}

// downloadedTTSModelNames 返回已下载的转语音模型名，供试听选择。
func (a *app) downloadedTTSModelNames() []string {
	names := make([]string, 0, 4)
	for _, m := range download.Models {
		if m.Task != "tts" || !a.modelIsAvailable(m.ID) {
			continue
		}
		names = append(names, m.Name)
	}
	return names
}

// ttsModelIDByName 按展示名找转语音模型 ID；找不到返回空。
func (a *app) ttsModelIDByName(name string) string {
	for _, m := range download.Models {
		if m.Task == "tts" && m.Name == name {
			return m.ID
		}
	}
	return ""
}

func (a *app) updateVoice(id string, fn func(v *voice)) {
	list := append([]voice(nil), a.voices.Peek()...)
	for i := range list {
		if list[i].ID == id {
			fn(&list[i])
		}
	}
	a.voices.Set(list)
	a.persist()
}

// voiceDeleteDialog 是删除声音的确认框：删除会解除所有项目里的引用。
func (a *app) voiceDeleteDialog() {
	ui.AlertDialog(a.voiceDeleteAsk, "删除这个声音？",
		"所有项目里对它的引用会被清除，用它生成的配音会回到待生成。",
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: "删除声音", Destructive: true, OnClick: func() {
			if id := a.voiceDeleteID; id != "" {
				a.deleteVoice(id)
			}
			a.voiceDetail.Set(nil)
		}},
	)
}

// hydrateVoicePeaks 给没有波形数据的旧声音补算一次波形（仅启动后首帧）。
func (a *app) hydrateVoicePeaks() {
	if a.voicePeaksDone || a.media == nil {
		return
	}
	a.voicePeaksDone = true
	list := append([]voice(nil), a.voices.Peek()...)
	missing := false
	for _, v := range list {
		if len(v.Peaks) == 0 && v.SamplePath != "" {
			missing = true
			break
		}
	}
	if !missing {
		return
	}
	c := ui.Current()
	go func() {
		for i := range list {
			if len(list[i].Peaks) > 0 || list[i].SamplePath == "" {
				continue
			}
			peaks, err := a.media.Peaks(list[i].SamplePath)
			if err != nil || len(peaks) == 0 {
				continue
			}
			list[i].Peaks = peaks
		}
		c.Post(func() {
			// 补算波形可能花好几秒，期间用户可能增删改过声音：
			// 只把波形按 ID 合并进当前列表，绝不整表覆盖（会丢掉新数据）。
			changed := false
			current := append([]voice(nil), a.voices.Peek()...)
			for i := range current {
				if len(current[i].Peaks) > 0 {
					continue
				}
				for j := range list {
					if list[j].ID == current[i].ID && len(list[j].Peaks) > 0 {
						current[i].Peaks = list[j].Peaks
						changed = true
						break
					}
				}
			}
			if !changed {
				return
			}
			a.voices.Set(current)
			a.persist()
		})
	}()
}

// generateVoicePreview 用声音的样本现场生成一句克隆试听；语言与台词取
// 详情弹窗里的当前编辑值（不必先保存），和界面上的说明保持一致。
func (a *app) generateVoicePreview(id, language, referenceText string) {
	if a.voicePreviewID.Peek() != "" {
		return
	}
	v, ok := a.findVoice(id)
	if !ok || v.SamplePath == "" {
		return
	}
	referenceText = strings.TrimSpace(referenceText)
	if !a.modelAvailable.Peek() && len(a.downloadedTTSModelNames()) == 0 {
		a.voicePreviewErr.Set("还没下载语音模型，下载后才能在这里生成试听。")
		return
	}
	if !a.prepareEngine() {
		return
	}
	a.closeAudioPlayer()
	if old := a.voicePreviewPath.Peek(); old != "" {
		_ = os.Remove(old)
	}
	a.voicePreviewPath.Set("")
	a.voicePreviewErr.Set("")
	a.voicePreviewID.Set(v.ID)
	ctx, cancel := context.WithCancel(context.Background())
	a.voicePreviewCancel = cancel
	a.voicePreviewJob++
	job := a.voicePreviewJob
	text := clonePreviewText(language)
	outputPath := filepath.Join(a.userData, "runtime", fmt.Sprintf("voice-preview-%s-%d.wav", v.ID, time.Now().UnixNano()))
	c := ui.Current()
	go func() {
		data, err := a.synthesizeTask(ctx, engine.Synthesis{
			Text: text, ReferencePath: v.SamplePath, ReferenceText: referenceText,
			Language: languageCode(language), ModelFamily: familyFor(a.modelID.Peek()), ModelID: "DubMan",
		}, "", jobs.PriorityForeground)
		if err == nil {
			err = media.ValidateWAV(data)
		}
		if err == nil {
			_, err = media.WAVDuration(data)
		}
		if err == nil {
			if err = os.MkdirAll(filepath.Dir(outputPath), 0o700); err == nil {
				tmp := outputPath + ".partial"
				err = os.WriteFile(tmp, data, 0o600)
				if err == nil {
					err = os.Rename(tmp, outputPath)
				}
				if err != nil {
					_ = os.Remove(tmp)
				}
			}
		}
		c.Post(func() {
			if a.voicePreviewJob != job {
				_ = os.Remove(outputPath)
				return
			}
			a.voicePreviewCancel = nil
			a.voicePreviewID.Set("")
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				a.voicePreviewErr.Set(err.Error())
				a.engineState.Set("failed")
				a.engineError.Set(err.Error())
				return
			}
			a.voicePreviewPath.Set(outputPath)
			a.engineState.Set("ready")
			a.engineError.Set("")
			a.playAudio(outputPath, "克隆试听")
		})
	}()
}

func (a *app) cancelVoicePreview() {
	if a.voicePreviewCancel == nil {
		return
	}
	a.voicePreviewCancel()
	a.voicePreviewCancel = nil
	a.voicePreviewJob++
	a.voicePreviewID.Set("")
}

// resetVoicePreview 在关闭详情或换声音时清掉试听状态与产物。
func (a *app) resetVoicePreview() {
	a.cancelVoicePreview()
	a.closeAudioPlayer()
	if path := a.voicePreviewPath.Peek(); path != "" {
		_ = os.Remove(path)
	}
	a.voicePreviewPath.Set("")
	a.voicePreviewErr.Set("")
}

func (a *app) playVoicePreview() {
	a.playAudio(a.voicePreviewPath.Peek(), "克隆试听")
}

func (a *app) deleteVoice(id string) {
	list := append([]voice(nil), a.voices.Peek()...)
	out := list[:0]
	for _, v := range list {
		if v.ID != id {
			out = append(out, v)
		}
	}
	a.voices.Set(out)
	// 清掉所有项目里对它的引用。
	projs := append([]project(nil), a.projects.Peek()...)
	for i := range projs {
		for j := range projs[i].Speakers {
			if projs[i].Speakers[j].VoiceID == id {
				projs[i].Speakers[j].VoiceID = ""
			}
		}
		// 用这个声音生成的 Take 保留为历史记录，但不再作为当前活动候选。
		for j := range projs[i].Lines {
			ln := &projs[i].Lines[j]
			for k := range ln.Takes {
				if ln.Takes[k].VoiceID == id {
					ln.Takes[k].Stale = true
					if ln.Takes[k].ID == ln.ActiveTakeID {
						ln.ActiveTakeID = ""
						ln.Status = takePending
					}
				}
			}
		}
		a.syncTakesToTimeline(&projs[i])
	}
	a.projects.Set(projs)
	a.persist()
	ui.Current().Toast("声音已删除")
}
