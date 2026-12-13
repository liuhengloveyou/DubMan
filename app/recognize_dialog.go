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
	// 模态保护：识别进行中或模型下载中时，点面板外或 Esc 的关闭请求
	// 会被拒绝（把 open 拨回 true），弹窗保持原样、内容不重建。
	// 空闲时的点外关闭放行，保持普通弹窗的轻量交互。
	// 识别中的取消只能通过弹窗里的「取消识别」按钮显式触发。
	ui.Watch(a.recognizeOpen.Get, func(open, was bool) {
		if was && !open && a.workRefusesDialogClose() {
			a.recognizeOpen.Set(true)
			return
		}
		if was && !open {
			a.recognizeAfterDownload = false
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
			cancelLabel := func() string {
				switch {
				case a.recognizing.Get():
					return "取消识别"
				case a.recognitionDownloadingGet():
					return "关闭窗口"
				default:
					return "取消"
				}
			}
			ui.Button(cancelLabel).
				Tooltip(cancelLabel).
				OnClick(a.closeRecognitionDialog).
				Style(s.Padding(6, 12), s.FontSize(fsCaption))
			a.recognizePrimaryButton()
		})
	})
}

// workRefusesDialogClose 报告弹窗是否正在执行不允许误关的工作。
func (a *app) workRefusesDialogClose() bool {
	return a.recognizing.Peek() || a.recognitionDownloadingGet()
}

func (a *app) recognizeProjectRow() {
	ui.Column().Style(s.Gap(8)).Children(func() {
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
				ui.Show(func() bool { return a.fullAnalysisStage() == "" }, func() {
					rowActionIcon("项目信息与设置", icoInfo, func() { a.projectInfoOpen.Set(true) })
				})
			})
		// 多音轨视频：让用户指定识别哪条音轨；默认是容器的 Default 流。
		ui.Show(func() bool {
			return len(a.currentGet().Timebase.AudioAssetIDs) > 1
		}, func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("识别音轨").Style(s.FontSize(fsMicro), s.TextColor(ink3), s.NoShrink(true))
				a.recognizeAudioTrackSelect().Style(s.Grow(1), s.FontSize(fsCaption))
			})
		})
	})
}

// recognizeAudioTrackSelect 列出项目的全部原始音轨，按容器里的流顺序命名。
// 选择写入 recognizeAudioAssetID，并持久化为项目设置，下次识别继续使用。
func (a *app) recognizeAudioTrackSelect() ui.Element {
	cur := a.currentGet()
	options := []trackOption{}
	for _, id := range cur.Timebase.AudioAssetIDs {
		asset, ok := cur.AssetByID(id)
		if !ok {
			continue
		}
		name := fmt.Sprintf("音轨 %d", asset.Stream.Index)
		if asset.Stream.Language != "" {
			name += " · " + asset.Stream.Language
		}
		if asset.Stream.Channels > 0 {
			name += fmt.Sprintf(" · %d 声道", asset.Stream.Channels)
		}
		if asset.Stream.Default {
			name += " · 默认"
		}
		options = append(options, trackOption{assetID: asset.ID, name: name})
	}
	// 选中项与项目持久化选择对齐；没有记录时选 Default 流。
	// 这里只取一次初值（弹层打开时构建）：后续选择由下面的 Select 信号驱动。
	selected := a.recognizeAudioAssetID.Peek()
	if selected == "" || !containsTrackOption(options, selected) {
		for _, o := range options {
			if asset, ok := cur.AssetByID(o.assetID); ok && asset.Stream.Default {
				selected = o.assetID
				break
			}
		}
		if selected == "" && len(options) > 0 {
			selected = options[0].assetID
		}
	}
	sel := ui.NewSignal(selected)
	names := make([]string, len(options))
	for i, o := range options {
		names[i] = o.name
	}
	element := ui.SelectNamed(sel, names, func(value string) string { return value })
	// 选择信号变化时写入 app 状态；Select 直接以名字为值。
	ui.Watch(func() string { return sel.Get() }, func(_, _ string) {
		value := sel.Peek()
		for _, o := range options {
			if o.name == value && o.assetID != a.recognizeAudioAssetID.Peek() {
				a.setRecognizeAudioAsset(o.assetID)
				return
			}
		}
	})
	return element
}

// trackOption 是识别音轨选择的一项：Asset ID 与展示名。
type trackOption struct {
	assetID string
	name    string
}

func containsTrackOption(options []trackOption, id string) bool {
	for _, o := range options {
		if o.assetID == id {
			return true
		}
	}
	return false
}

// setRecognizeAudioAsset 记录识别使用的音轨；保存进项目设置以便下次沿用。
func (a *app) setRecognizeAudioAsset(assetID string) {
	a.recognizeAudioAssetID.Set(assetID)
	a.update(func(p *project) {
		if p.Settings.RecognizeAudioAssetID != assetID {
			p.Settings.RecognizeAudioAssetID = assetID
		}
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
