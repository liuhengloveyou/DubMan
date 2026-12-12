package app

import (
	"fmt"

	"DubMan/internal/download"
	"DubMan/internal/model"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// dubPage 对应左侧导航的「视频改音色」：选视频 → 选声音 → 换声 → 导出成片。
// 与声音库 / 项目页共用 1180 的内容宽度，不再用 820 的窄单列加两侧大留白。
// 左右双栏：左列是输入（视频 + 声音），右列是配置与执行（模型 + 换声/结果）。
func (a *app) dubPage() {
	a.watchDub()
	ui.Column().Style(fill).Children(func() {
		a.pageHeader("视频改音色", func() {
			secondaryWithIcon("声音库", icoWave, func() { a.goPage(pageVoices) })
		})

		ui.ScrollView().Style(s.Grow(1)).Children(func() {
			ui.Column().
				Style(s.Padding(20, 36, 32, 36), s.Width(s.Fill), s.MaxWidth(1180), s.AlignSelf(s.Center)).
				Children(func() {
					ui.Show(func() bool { return a.dub.Get() == nil }, func() {
						a.dubEmptyState()
					}, func() {
						a.dubSteps()
					})
				})
		})
	})
}

func (a *app) dubEmptyState() {
	ui.Column().
		Style(cardStyle, s.Padding(28), s.Gap(12), s.Align(s.Center), s.MaxWidth(560), s.AlignSelf(s.Center)).
		Children(func() {
			ui.Box().
				Style(s.Width(52), s.Height(52), s.Radius(16), s.Background(accentSoft), s.Align(s.Center), s.Justify(s.Center)).
				Children(func() {
					ui.Icon(icoFilm).Style(s.Width(26), s.Height(26), s.TextColor(accent))
				})
			ui.Text("选择一个视频，把里面的声音换成你的音色").Style(s.FontSize(fsCard), s.FontWeight(s.Semibold), s.TextColor(ink))
			ui.Text("台词、语气和节奏都会保留，只换音色。换声会替换整条音轨（包括背景音）。").
				Style(s.FontSize(fsMicro), s.TextColor(ink3), s.Align(s.Center), s.LineHeight(1.5))
			primaryWithIcon("选择视频", icoUpload, a.chooseDubVideo)
		})
}

func (a *app) dubSteps() {
	ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Start)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Gap(16), s.Width(s.Fill)).Children(func() {
			a.dubVideoCard()
			a.dubVoiceCard()
		})
		ui.Column().Style(s.Width(392), s.NoShrink(true), s.Gap(16)).Children(func() {
			a.dubModelCard()
			a.dubResultCard()
		})
	})
}

func (a *app) dubVideoCard() {
	ui.Column().Style(cardStyle, s.Padding(16), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Box().
				Style(s.Width(40), s.Height(40), s.Radius(11), s.Background(accentSoft), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).
				Children(func() {
					ui.Icon(icoFilm).Style(s.Width(20), s.Height(20), s.TextColor(accent))
				})
			ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
				ui.Text(func() string {
					if dub := a.dub.Get(); dub != nil {
						return dub.Video
					}
					return ""
				}).Style(s.FontSize(fsBody), s.FontWeight(s.Semibold), s.TextColor(ink), s.MaxLines(1), s.Ellipsis("…"))
				ui.Text(func() string {
					if dub := a.dub.Get(); dub != nil {
						return fmt.Sprintf("时长 %s · 换声按每 %g 秒一段进行", model.FmtClock(dub.Duration), dubSegmentSeconds)
					}
					return ""
				}).Style(s.FontSize(fsCaption), s.TextColor(ink3))
			})
			ui.Button("换个视频").
				OnClick(a.chooseDubVideo).
				Style(s.Padding(6, 10), s.FontSize(fsCaption))
		})
	})
}

func (a *app) dubVoiceCard() {
	ui.Column().Style(cardStyle, s.Padding(16), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Align(s.Center)).Children(func() {
			ui.Text("用哪个声音").Style(h3)
			ui.Box().Style(s.Grow(1))
			ui.Text(func() string { return fmt.Sprintf("%d 个可选", len(a.voices.Get())) }).
				Style(s.FontSize(fsMicro), s.TextColor(ink3))
		})
		ui.Show(func() bool { return len(a.voices.Get()) == 0 }, func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Padding(10), s.Radius(9), s.Background(canvas)).Children(func() {
				ui.Text("声音库是空的，先克隆一个音色。").Style(s.Grow(1), s.FontSize(fsCaption), s.TextColor(ink2))
				ui.Button("去克隆声音").
					OnClick(func() { a.startClone("") }).
					Style(s.Padding(5, 9), s.FontSize(fsMicro), s.Background(accentSoft), s.BorderWidth(0), s.TextColor(accentInk), s.Radius(8))
			})
		}, func() {
			ui.Column().Style(s.Gap(8)).Children(func() {
				ui.For(
					func() []voice { return a.voices.Get() },
					func(v voice) string { return v.ID },
					func(v voice) { a.dubVoiceItem(v) },
				)
			})
		})
	})
}

func (a *app) dubVoiceItem(v voice) {
	selected := func() bool { return a.dubVoiceID.Get() == v.ID }
	ui.Row().
		Style(
			s.Width(s.Fill), s.Padding(10), s.Gap(10), s.Radius(9),
			s.Align(s.Center), s.Cursor(s.CursorPointer), s.BorderWidth(1),
			s.Dynamic(func() s.Attr {
				if selected() {
					return s.Of(s.Background(accentSoft), s.BorderColor(accent))
				}
				return s.Of(s.Background(card), s.BorderColor(rule))
			}),
		).
		OnClick(func() { a.dubVoiceID.Set(v.ID) }).
		Children(func() {
			avatar(v.Name, v.Color, 32)
			ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
				ui.Text(v.Name).Style(s.FontSize(fsCaption), s.FontWeight(s.Semibold), s.TextColor(ink), s.MaxLines(1), s.Ellipsis("…"))
				ui.Text(v.Desc).Style(s.FontSize(fsMicro), s.TextColor(ink3), s.MaxLines(1), s.Ellipsis("…"))
			})
			ui.Show(func() bool { return v.SamplePath == "" }, func() {
				pill("缺样本", warnCol, warnSurface)
			}, func() {
				ui.Show(selected, func() {
					ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
						ui.Icon(icoCheck).Style(s.Width(12), s.Height(12), s.TextColor(accentInk))
						ui.Text("已选用").Style(s.FontSize(fsMicro), s.TextColor(accentInk))
					})
				}, func() {
					pill(v.Lang, ink2, line2)
				})
			})
		})
}

func (a *app) dubModelCard() {
	ui.Column().Style(cardStyle, s.Padding(16), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text("改音色模型").Style(h3)
			ui.Box().Style(s.Grow(1))
			ui.Button("选择模型").
				OnClick(func() { a.openModelDialog("vc") }).
				Style(s.Padding(6, 10), s.FontSize(fsCaption))
		})
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Show(func() bool { return a.dubModelID.Get() != "" }, func() {
				ui.Text(func() string { return dubModelDisplayName(a.dubModelID.Get()) }).
					Style(s.FontSize(fsCaption), s.FontWeight(s.Medium), s.TextColor(ink))
			}, func() {
				ui.Text("还没有可选的改音色模型").Style(s.FontSize(fsCaption), s.TextColor(ink2))
			})
			ui.Show(func() bool { return a.dubModelID.Get() != "" && a.dubModelAvailable() }, func() {
				pill("已下载", okCol, okSurface)
			}, func() {
				ui.Show(func() bool { return a.dubModelID.Get() != "" }, func() {
					pill("未下载", warnCol, warnSurface)
				})
			})
		})
		// 未下载时把动作放在这里（换声卡只说明禁用原因），避免同一句警告在两张卡里重复。
		ui.Show(func() bool { return a.dubModelID.Get() != "" && !a.dubModelAvailable() }, func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("模型未下载，换声还不能开始").Style(s.Grow(1), s.FontSize(fsMicro), s.TextColor(warnCol))
				ui.Button("去下载").
					OnClick(func() { a.openModelDialog("vc") }).
					Style(s.Padding(5, 9), s.FontSize(fsMicro), s.Background(warnSurface),
						s.BorderWidth(0), s.TextColor(warnInk), s.Radius(8))
			})
		})
	})
}

func (a *app) dubResultCard() {
	allReady := func() bool {
		d := a.dub.Get()
		return d != nil && d.AllReady()
	}
	// 生成控制行
	ui.Column().Style(cardStyle, s.Padding(16), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text("换声").Style(h3)
			ui.Show(func() bool {
				d := a.dub.Get()
				return d != nil && len(d.Segments) > 0 && d.ReadySegments() > 0 && !d.AllReady()
			}, func() {
				ui.Text(func() string {
					d := a.dub.Get()
					return fmt.Sprintf("已完成 %d / %d 段", d.ReadySegments(), len(d.Segments))
				}).Style(s.FontSize(fsCaption), s.TextColor(ink3))
			})
			ui.Box().Style(s.Grow(1))
			ui.Show(func() bool { return a.dubWorking.Get() }, func() {
				ui.Button("取消").OnClick(a.cancelDub).Style(s.Padding(6, 10), s.FontSize(fsCaption), s.TextColor(badCol))
			}, func() {
				label := func() string {
					d := a.dub.Get()
					if d != nil && (d.AllReady() || d.TrackPath != "") {
						return "重新换声"
					}
					return "开始换声"
				}
				primaryWithIcon("", icoSpark, a.startDub).
					Disabled(func() bool {
						return a.dubWorking.Get() || a.dubBlockReason() != ""
					}).
					Children(func() {
						ui.Icon(icoSpark).Style(s.Width(16), s.Height(16))
						ui.Text(label).Style(s.NoWrap(true))
					})
			})
		})
		// 引擎未接入源分离时，必须先显式知悉"会替换整条音轨含 BGM"。
		ui.Show(func() bool {
			return !a.stemSeparationAvailable() && a.dub.Get() != nil
		}, func() {
			ui.Checkbox(a.dubStemAck, "我已知悉：未接入人声分离，换声会替换整条音轨（含背景音乐）").
				Style(s.FontSize(fsMicro), s.TextColor(ink3))
		})
		ui.Show(func() bool {
			return !a.dubWorking.Get() && a.dubBlockReason() != ""
		}, func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Icon(icoInfo).Style(s.Width(12), s.Height(12), s.TextColor(warnCol))
				ui.Text(a.dubBlockReason).Style(s.Grow(1), s.FontSize(fsMicro), s.TextColor(warnCol))
			})
		})
		ui.Show(func() bool { return a.dubWorking.Get() }, func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Spinner().Style(s.Width(13), s.Height(13))
				ui.Text(func() string { return a.dubProgress.Get() }).
					Style(s.Grow(1), s.FontSize(fsCaption), s.TextColor(ink2))
			})
			ui.ProgressBar(func() float64 { return a.dubRatio.Get() }).
				Style(s.Width(s.Fill), s.Height(5))
		})
		// 段状态明细：一格一段，长视频也不会溢出；失败段可点击单独重试。
		ui.Show(func() bool {
			d := a.dub.Get()
			return d != nil && len(d.Segments) > 0
		}, func() {
			ui.Column().Style(s.Gap(6)).Children(func() {
				ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
					ui.For(
						func() []model.DubSegment { return dubSegmentsOf(a.dub.Get()) },
						func(seg model.DubSegment) string {
							return fmt.Sprint(seg.ID) + "-" + fmt.Sprint(seg.Status) + "-" + seg.TakeError
						},
						func(seg model.DubSegment) {
							color, label := okCol, "完成"
							switch seg.Status {
							case takeWorking:
								color, label = accent, "换声中"
							case takeFailed:
								color, label = badCol, "失败（点击重试）"
							case takePending:
								color, label = ruleStrong, "待换声"
							}
							tip := fmt.Sprintf("第 %d 段 · %s", seg.ID, label)
							if seg.TakeError != "" {
								tip += "：" + seg.TakeError
							}
							failed := seg.Status == takeFailed
							segBox := ui.Box().Style(
								s.Grow(1), s.Height(10), s.Radius(5), s.Background(color),
								s.Dynamic(func() s.Attr {
									if failed {
										return s.Cursor(s.CursorPointer)
									}
									return s.Attr{}
								}),
							).Tooltip(tip)
							if failed {
								segBox.OnClick(func() { a.retryDubSegment(seg.ID) })
							}
						},
					)
				})
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Text(func() string {
						d := a.dub.Get()
						if d == nil {
							return ""
						}
						failed := 0
						for _, seg := range d.Segments {
							if seg.Status == takeFailed {
								failed++
							}
						}
						return fmt.Sprintf("共 %d 段 · 完成 %d · 失败 %d", len(d.Segments), d.ReadySegments(), failed)
					}).Style(s.FontSize(fsMicro), s.TextColor(ink3), s.Grow(1))
					ui.Show(func() bool {
						d := a.dub.Get()
						return d != nil && !d.AllReady()
					}, func() {
						ui.Text("点击红色失败段可单独重试").Style(s.FontSize(fsMicro), s.TextColor(ink3))
					})
				})
			})
		})
		// 错误与重试
		ui.Show(func() bool { return a.dubError.Get() != "" }, func() {
			ui.Row().Style(s.Padding(9, 10), s.Radius(8), s.Background(badSurface), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(func() string { return a.dubError.Get() }).
					Style(s.Grow(1), s.FontSize(fsMicro), s.TextColor(badCol), s.LineHeight(1.45))
				ui.Show(func() bool { return !a.dubWorking.Get() }, func() {
					ui.Button("重试").OnClick(a.retryDub).Style(s.Padding(5, 9), s.FontSize(fsMicro), s.TextColor(accentInk))
				})
			})
		})
		// 结果区：窄列里标题与动作分两行，避免挤成一排。
		ui.Show(allReady, func() {
			ui.Divider().Style(s.Background(rule))
			ui.Column().Style(s.Gap(10)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text("换声结果").Style(h3)
					ui.Box().
						Style(s.PaddingX(7), s.PaddingY(2.5), s.Radius(999), s.Background(line2), s.NoShrink(true)).
						Children(func() {
							ui.Text(func() string {
								d := a.dub.Get()
								return fmt.Sprintf("%s", model.FmtClock(d.Duration))
							}).Style(s.FontSize(fsMicro), s.FontWeight(s.Semibold), s.TextColor(ink2), s.NoWrap(true))
						})
				})
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Button("").
						Label(func() string {
							if a.dubPlaying.Get() {
								return "停止播放"
							}
							return "试听整轨"
						}).
						OnClick(a.toggleDubTrack).
						Style(s.Grow(1), s.PaddingX(13), s.PaddingY(7), s.Radius(9), s.Gap(7),
							s.FontSize(fsCaption), s.FontWeight(s.Medium),
							s.Background(card), s.BorderWidth(1), s.BorderColor(rule), s.TextColor(ink)).
						Children(func() {
							ui.Icon(func() *ui.SVG {
								if a.dubPlaying.Get() {
									return icoPause
								}
								return icoPlay
							}).Style(s.Width(15), s.Height(15), s.TextColor(ink2))
							ui.Text(func() string {
								if a.dubPlaying.Get() {
									return "停止播放"
								}
								return "试听整轨"
							}).Style(s.NoWrap(true))
						})
					primaryWithIcon("导出成片", icoExport, a.exportDubVideo).
						Disabled(func() bool { return a.dubExporting.Get() })
				})
			})
			ui.Show(func() bool { return a.dubExporting.Get() }, func() {
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Spinner().Style(s.Width(13), s.Height(13))
					ui.Text(func() string { return a.dubExportText.Get() }).Style(s.FontSize(fsCaption), s.TextColor(ink2))
					ui.Box().Style(s.Grow(1))
					ui.Button("取消").OnClick(a.cancelDubExport).Style(s.Padding(4, 8), s.FontSize(fsMicro), s.TextColor(badCol))
				})
				ui.ProgressBar(func() float64 { return a.dubExportRatio.Get() }).Style(s.Width(s.Fill), s.Height(5))
			})
			ui.Show(func() bool { return a.dubExportError.Get() != "" }, func() {
				ui.Row().Style(s.Padding(9, 10), s.Radius(8), s.Background(badSurface), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(func() string { return a.dubExportError.Get() }).
						Style(s.Grow(1), s.FontSize(fsMicro), s.TextColor(badCol), s.LineHeight(1.45))
					ui.Button("重试").OnClick(a.exportDubVideo).Style(s.Padding(5, 9), s.FontSize(fsMicro), s.TextColor(accentInk))
				})
			})
			ui.Show(func() bool {
				d := a.dub.Get()
				return d != nil && d.Exported && d.ExportPath != ""
			}, func() {
				ui.Text(func() string {
					d := a.dub.Get()
					return "已导出：" + d.ExportPath
				}).Style(s.FontSize(fsMicro), s.TextColor(ink3), s.MaxLines(1), s.Ellipsis("…"))
			})
		})
	})
}

// dubModelDisplayName 返回模型展示名。
func dubModelDisplayName(id string) string {
	for _, m := range download.Models {
		if m.ID == id {
			return m.Name
		}
	}
	return id
}

// dubSegmentsOf 把 nil 任务转成空切片，供 ui.For 使用。
func dubSegmentsOf(dub *model.Dub) []model.DubSegment {
	if dub == nil {
		return nil
	}
	return dub.Segments
}
