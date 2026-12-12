package app

import (
	"fmt"

	"DubMan/internal/model"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// recognizeDialog 是「自动识别台词」的确认/进度/下载引导弹窗。
// 模型缺失时在同一流程里下载并继续识别，不让用户跳去设置页再回来。
func (a *app) recognizeDialog() {
	// 弹窗被遮罩或 Esc 关掉时，取消正在进行的识别；模型下载继续，
	// 避免一次误关就让后台任务悄悄替换台词。
	ui.Watch(a.recognizeOpen.Get, func(open, was bool) {
		if was && !open {
			a.recognizeAfterDownload = false
			if a.recognizing.Peek() {
				a.cancelRecognition()
				a.recognizeStage.Set("")
			}
		}
	})

	ui.Dialog(a.recognizeOpen, func(panel ui.Element) {
		panel.Style(s.Width(540), s.Padding(0), s.Radius(16), s.Gap(0), s.Background(card), s.Overflow(s.Clip))

		ui.Row().Style(s.Padding(18, 22, 12), s.Align(s.Start), s.Gap(12)).Children(func() {
			ui.Box().
				Style(s.Width(34), s.Height(34), s.Radius(10), s.Background(accentSoft), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).
				Children(func() {
					ui.Icon(icoSpark).Style(s.Width(17), s.Height(17), s.TextColor(accentInk))
				})
			ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
				ui.Text("自动识别台词").Style(s.FontSize(fsDialog), s.FontWeight(s.Bold), s.TextColor(ink))
				ui.Text("从视频音轨转写台词、时间戳与说话人，全程在本机完成").
					Style(s.FontSize(fsCaption), s.TextColor(ink3))
			})
			ghostIconButton("关闭", icoClose, a.closeRecognitionDialog)
		})

		ui.Column().Style(s.Padding(0, 22, 16), s.Gap(12)).Children(func() {
			a.recognizeProjectRow()

			ui.Show(func() bool { return a.recognizing.Get() }, func() {
				a.recognizeProgress()
			}, func() {
				ui.Show(a.recognitionDownloadingGet, func() {
					a.recognizeDownloadProgress()
				}, func() {
					ui.Show(func() bool { return !a.asrModelAvailableGet() }, func() {
						a.recognizeMissingModel()
					}, func() {
						ui.Show(func() bool {
							p := a.currentGet()
							return len(p.Lines) > 0 || len(p.Speakers) > 0
						}, func() {
							a.recognizeWarning()
						}, func() {
							ui.Row().
								Style(s.Padding(11, 12), s.Gap(9), s.Align(s.Start), s.Radius(9), s.Background(infoSurface)).
								Children(func() {
									ui.Icon(icoInfo).Style(s.Width(15), s.Height(15), s.TextColor(info), s.NoShrink(true))
									ui.Text("识别时长与视频长度接近；视频较长时请保持窗口打开。识别结果会直接填入右侧台词表。").
										Style(s.FontSize(fsMicro), s.TextColor(info), s.LineHeight(1.5), s.Grow(1))
								})
						})
					})
				})
			})

			ui.Show(func() bool { return a.recognizeErrorText() != "" }, func() {
				ui.Row().
					Style(s.Padding(10, 11), s.Gap(8), s.Align(s.Start), s.Radius(8), s.Background(badSurface)).
					Children(func() {
						ui.Icon(icoInfo).Style(s.Width(14), s.Height(14), s.TextColor(badCol), s.NoShrink(true))
						ui.Text(func() string { return a.recognizeErrorText() }).
							Style(s.FontSize(fsMicro), s.TextColor(badCol), s.LineHeight(1.45), s.Grow(1))
					})
			})
		})

		ui.Row().
			Style(s.Padding(12, 22), s.Gap(8), s.Align(s.Center),
				s.BorderWidth(1, 0, 0, 0), s.BorderColor(line2)).Children(func() {
			ui.Text(func() string { return a.recognizeFooterHint() }).
				Style(s.FontSize(fsMicro), s.TextColor(ink3), s.Grow(1), s.MaxLines(2), s.LineHeight(1.4))
			ui.Button("").
				Label(func() string {
					switch {
					case a.recognizing.Get():
						return "取消识别"
					case a.recognitionDownloadingGet():
						return "关闭窗口"
					default:
						return "取消"
					}
				}).
				OnClick(a.closeRecognitionDialog).
				Style(s.Padding(6, 12), s.FontSize(fsCaption))
			a.recognizePrimaryButton()
		})
	})
}

func (a *app) recognizeProjectRow() {
	ui.Row().
		Style(s.Padding(9, 11), s.Gap(10), s.Align(s.Center), s.Radius(9),
			s.Background(surfaceSubtle), s.BorderWidth(1), s.BorderColor(rule)).
		Children(func() {
			ui.Icon(icoFilm).Style(s.Width(16), s.Height(16), s.TextColor(ink3), s.NoShrink(true))
			ui.Column().Style(s.Gap(1), s.Grow(1)).Children(func() {
				ui.Text(func() string { return a.currentGet().Video }).
					Style(s.FontSize(fsCaption), s.FontWeight(s.Medium), s.TextColor(ink), s.MaxLines(1), s.Ellipsis("…"))
				ui.Text(func() string {
					p := a.currentGet()
					return fmt.Sprintf("%s · 视频音轨", model.FmtDuration(p.Duration))
				}).Style(s.FontSize(fsMicro), s.TextColor(ink3))
			})
		})
}

func (a *app) recognizeProgress() {
	ui.Column().Style(s.Padding(12), s.Gap(9), s.Radius(9), s.Background(canvas), s.BorderWidth(1), s.BorderColor(rule)).Children(func() {
		ui.Row().Style(s.Gap(9), s.Align(s.Center)).Children(func() {
			ui.Spinner().Style(s.Width(14), s.Height(14))
			ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
				ui.Text(func() string {
					if stage := a.recognizeStage.Get(); stage != "" {
						return stage
					}
					return "正在识别…"
				}).Style(s.FontSize(fsCaption), s.FontWeight(s.Medium), s.TextColor(ink))
				ui.Text("识别期间请勿关闭软件；取消后可以重新开始。").
					Style(s.FontSize(fsMicro), s.TextColor(ink3))
			})
		})
	})
}

func (a *app) recognizeDownloadProgress() {
	ui.Column().Style(s.Padding(12), s.Gap(8), s.Radius(9), s.Background(canvas), s.BorderWidth(1), s.BorderColor(rule)).Children(func() {
		ui.Row().Style(s.Gap(9), s.Align(s.Center)).Children(func() {
			ui.Spinner().Style(s.Width(14), s.Height(14))
			ui.Text(func() string {
				if text := a.modelProgress.Get(); text != "" {
					return text
				}
				return "正在下载识别模型…"
			}).Style(s.FontSize(fsMicro), s.TextColor(ink2), s.Grow(1), s.MaxLines(1), s.Ellipsis("…"))
		})
		ui.ProgressBar(func() float64 { return a.modelProgressRatio.Get() }).
			Style(s.Width(s.Fill), s.Height(5))
		ui.Text("下载完成后会自动开始识别。").
			Style(s.FontSize(fsMicro), s.TextColor(ink3))
	})
}

func (a *app) recognizeMissingModel() {
	model, ok := a.asrModel()
	name, size, memory := "语音识别模型", "约 1.1 GB", "3 GB"
	if ok {
		name, size, memory = model.Name, model.Size, model.Memory
	}
	ui.Row().
		Style(s.Padding(11, 12), s.Gap(9), s.Align(s.Start), s.Radius(9), s.Background(infoSurface)).
		Children(func() {
			ui.Icon(icoInfo).Style(s.Width(15), s.Height(15), s.TextColor(info), s.NoShrink(true))
			ui.Column().Style(s.Gap(4), s.Grow(1)).Children(func() {
				ui.Text("需要先下载识别模型").Style(s.FontSize(fsCaption), s.FontWeight(s.Semibold), s.TextColor(infoInk))
				ui.Text(fmt.Sprintf("自动识别使用 %s（%s，建议 %s 内存）。下载完成后会立即开始识别，无需再去设置页。", name, size, memory)).
					Style(s.FontSize(fsMicro), s.TextColor(info), s.LineHeight(1.5))
			})
		})
}

func (a *app) recognizeWarning() {
	ui.Row().
		Style(s.Padding(11, 12), s.Gap(9), s.Align(s.Start), s.Radius(9), s.Background(warnSurface)).
		Children(func() {
			ui.Icon(icoInfo).Style(s.Width(15), s.Height(15), s.TextColor(warnInk), s.NoShrink(true))
			ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
				ui.Text("会替换当前台词").Style(s.FontSize(fsCaption), s.FontWeight(s.Semibold), s.TextColor(warnInk))
				ui.Text(func() string {
					p := a.currentGet()
					return fmt.Sprintf("识别会替换现有 %d 句台词；%d 位角色按顺序保留，之前选好的声音不会丢。", len(p.Lines), len(p.Speakers))
				}).Style(s.FontSize(fsMicro), s.TextColor(warnInk), s.LineHeight(1.45))
			})
		})
}

func (a *app) recognizeErrorText() string {
	if text := a.recognizeError.Get(); text != "" {
		return text
	}
	id := a.asrModelID.Get()
	if id != "" && a.modelErrorID.Get() == id {
		return a.modelError.Get()
	}
	return ""
}

func (a *app) recognizeFooterHint() string {
	if a.recognizing.Get() {
		return "识别在本机运行，取消不会删除已经生成的声音与台词。"
	}
	if a.recognitionDownloadingGet() {
		return "模型支持断点续传，下载中断后可以再次点击继续。"
	}
	if !a.asrModelAvailableGet() {
		return "识别模型只下载一次，之后所有项目都可以复用。"
	}
	return "识别结果会按角色分好，之后仍可逐句修改文字和时间。"
}

func (a *app) recognizePrimaryButton() {
	label := func() string {
		switch {
		case a.recognizing.Get():
			return "正在识别…"
		case a.recognitionDownloadingGet():
			return "正在下载…"
		case !a.asrModelAvailableGet():
			return "下载模型并识别"
		default:
			p := a.currentGet()
			if len(p.Lines) > 0 {
				return "重新识别"
			}
			return "开始识别"
		}
	}
	disabled := func() bool {
		return a.recognizing.Get() || a.recognitionDownloadingGet() || a.modelProgress.Get() != ""
	}
	ui.PrimaryButton("").
		Label(func() string { return label() }).
		Disabled(disabled).
		OnClick(a.confirmRecognition).
		Style(s.PaddingX(15), s.PaddingY(8), s.Radius(9), s.Gap(7), s.FontSize(fsCaption), s.FontWeight(s.Semibold)).
		Children(func() {
			ui.Icon(icoSpark).Style(s.Width(14), s.Height(14))
			ui.Text(func() string { return label() }).Style(s.NoWrap(true))
		})
}
