package app

import (
	"path/filepath"
	"strings"

	"DubMan/internal/download"
	"DubMan/internal/engine"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) settingsPage() {
	if a.store != nil {
		ui.Watch(a.exportDir.Get, func(v, _ string) {
			_ = a.store.SetSetting("export_dir", v)
		})
	}

	ui.Column().Style(fill, s.Background(canvas)).Children(func() {
		ui.Row().Style(s.Padding(26, 36, 16, 36), s.Align(s.End), s.Justify(s.SpaceBetween), s.NoShrink(true)).
			Children(func() {
				ui.Column().Style(s.Gap(5)).Children(func() {
					ui.Text("设置").Style(h1)
					ui.Text("本地配音只需两步准备：检查引擎，再选择并下载一个模型。").
						Style(s.FontSize(13), s.TextColor(ink2))
				})
				pill("本地处理", okCol, s.Hex("#EAF6F1"))
			})

		ui.ScrollView().Style(s.Grow(1)).Children(func() {
			ui.Column().
				Style(s.Padding(4, 36, 40, 36), s.Gap(14), s.Width(s.Fill), s.MaxWidth(820), s.AlignSelf(s.Center)).
				Children(func() {
					a.engineSettingsCard()
					a.modelSettingsCard()
					a.storageSettingsCard()
					a.capabilityNote()
				})
		})
	})
}

func (a *app) engineSettingsCard() {
	settingsCard("01 · 本地语音引擎", "引擎随应用安装包提供。软件启动时自动检测一次；有可用 GPU 时优先使用。", func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Text("当前状态").Style(s.FontSize(10.5), s.TextColor(ink3))
			ui.Box().Style(s.Grow(1))
			ui.Text(func() string { return engineStatusLabel(a.engineState.Get()) }).
				Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(ink))
		})

		ui.Show(func() bool { return a.engineError.Get() != "" }, func() {
			ui.Row().Style(s.Padding(9, 10), s.Radius(8), s.Background(s.Hex("#FDEDEE"))).
				Children(func() {
					ui.Column().Style(s.Gap(3)).Children(func() {
						ui.Text(func() string { return a.engineError.Get() }).
							Style(s.FontSize(10), s.TextColor(badCol), s.LineHeight(1.45))
						ui.Text("修复引擎或驱动后重启软件，会重新检测一次。").
							Style(s.FontSize(9), s.TextColor(ink3))
					})
				})
		})

		ui.Show(func() bool { return len(a.engineDevices.Get()) > 0 }, func() {
			ui.Column().Style(s.Padding(9, 10), s.Gap(7), s.Radius(9), s.Background(canvas)).Children(func() {
				ui.Show(func() bool { return len(a.gpuDevices()) > 0 }, func() {
					ui.Text("可用 GPU").Style(label)
					ui.For(
						func() []engine.Device { return a.gpuDevices() },
						func(d engine.Device) string { return d.Backend + ":" + d.Name },
						func(d engine.Device) {
							ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(accent))
								ui.Text(engineDeviceLabel(d)).Style(s.FontSize(10), s.TextColor(ink2), s.Grow(1))
							})
						},
					)
				}, func() {
					ui.Text("未检测到兼容 GPU；生成时将使用 CPU。").
						Style(s.FontSize(10), s.TextColor(ink2))
				})
			})
		})
	})
}

func (a *app) gpuDevices() []engine.Device {
	devices := a.engineDevices.Get()
	out := make([]engine.Device, 0, len(devices))
	for _, device := range devices {
		if device.Type == "gpu" {
			out = append(out, device)
		}
	}
	return out
}

func (a *app) modelSettingsCard() {
	settingsCard("02 · 语音模型", "点击卡片选定模型；下载、进度和安装状态都显示在对应卡片内。", func() {
		a.modelList()
	})
}

// modelList 是设置页与模型弹窗共用的模型卡片列表。
func (a *app) modelList() {
	ui.Row().Style(s.Gap(10), s.Align(s.Center), s.PaddingX(10), s.PaddingBottom(3)).Children(func() {
		ui.Box().Style(s.Width(24), s.NoShrink(true))
		ui.Text("模型与用途").Style(s.Grow(1), s.FontSize(8.5), s.TextColor(ink3))
		ui.Column().Style(s.Width(70), s.Align(s.End)).Children(func() {
			ui.Text("下载大小").Style(s.FontSize(8.5), s.TextColor(ink3))
		})
		ui.Column().Style(s.Width(115), s.Align(s.End)).Children(func() {
			ui.Text("建议图形内存").Style(s.FontSize(8.5), s.TextColor(ink3))
		})
		ui.Column().Style(s.Width(132), s.Align(s.End), s.NoShrink(true)).Children(func() {
			ui.Text("操作").Style(s.FontSize(8.5), s.TextColor(ink3))
		})
	})
	ui.Column().Style(s.Gap(7)).Children(func() {
		for _, model := range download.Models {
			a.modelChoice(model)
		}
	})

	ui.Text("下载中断后可续传；失败时可重试。").
		Style(s.FontSize(9.5), s.TextColor(ink3))
}

func (a *app) modelChoice(model download.Model) {
	selected := func() bool { return a.modelID.Get() == model.ID }
	available := func() bool { return a.modelIsAvailable(model.ID) }
	downloading := func() bool {
		return a.modelProgress.Get() != "" && a.downloadModelID.Get() == model.ID
	}

	ui.Column().
		Style(
			s.Width(s.Fill), s.Padding(8, 10), s.Gap(6), s.Radius(9), s.BorderWidth(1),
			s.Dynamic(func() s.Attr {
				if selected() {
					return s.Of(s.Background(accentSoft), s.BorderColor(accent))
				}
				return s.Of(s.Background(card), s.BorderColor(rule))
			}),
		).
		Children(func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Button("").
					Disabled(func() bool { return a.modelProgress.Get() != "" }).
					OnClick(func() { a.selectModel(model.ID) }).
					Style(s.Grow(1), s.Padding(0), s.Background(s.Transparent), s.BorderWidth(0)).
					Children(func() {
						ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Grow(1)).Children(func() {
							ui.Box().
								Style(
									s.Width(24), s.Height(24), s.Radius(12), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
									s.Dynamic(func() s.Attr {
										if selected() {
											return s.Background(accent)
										}
										return s.Background(canvas)
									}),
								).
								Children(func() {
									ui.Show(selected, func() {
										ui.Icon(icoCheck).Style(s.Width(13), s.Height(13), s.TextColor(s.RGB(255, 255, 255)))
									})
								})
							ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
								ui.Text(model.Name).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(ink))
								ui.Text(model.Description).Style(s.FontSize(9.5), s.TextColor(ink3), s.MaxLines(1), s.Ellipsis("…"))
							})
						})
					})
				ui.Column().Style(s.Width(70), s.Align(s.End), s.NoShrink(true)).Children(func() {
					ui.Text(model.Size).Style(s.FontSize(10), s.FontWeight(s.Medium), s.TextColor(ink2))
				})
				ui.Column().Style(s.Width(115), s.Align(s.End), s.NoShrink(true)).Children(func() {
					ui.Text(model.Memory).Style(s.FontSize(9), s.TextColor(ink3))
				})
				ui.Column().Style(s.Width(132), s.Align(s.End), s.NoShrink(true)).Children(func() {
					ui.Show(downloading, func() {
						ui.Button("取消下载").OnClick(a.cancelModelDownload).
							Style(s.Padding(6, 8), s.FontSize(9.5), s.TextColor(badCol))
					}, func() {
						ui.Show(available, func() {
							ui.Show(selected, func() {
								pill("当前使用 · 已下载", okCol, s.Hex("#EAF6F1"))
							}, func() {
								pill("已下载", ink2, line2)
							})
						}, func() {
							label := func() string {
								if selected() {
									return "下载此模型"
								}
								return "选择并下载"
							}
							ui.PrimaryButton(label).
								Disabled(func() bool { return a.modelProgress.Get() != "" }).
								OnClick(func() {
									if !selected() {
										a.selectModel(model.ID)
									}
									a.downloadModel()
								}).
								Style(s.Padding(6, 8), s.FontSize(9.5))
						})
					})
				})
			})
			ui.Show(downloading, func() {
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Width(24), s.NoShrink(true))
					ui.Text(func() string { return a.modelProgress.Get() }).
						Style(s.Grow(1), s.FontSize(8.5), s.TextColor(ink2), s.MaxLines(1), s.Ellipsis("…"))
					ui.ProgressBar(func() float64 { return a.modelProgressRatio.Get() }).
						Style(s.Width(115), s.Height(5), s.NoShrink(true))
					ui.Box().Style(s.Width(132), s.NoShrink(true))
				})
			})
			ui.Show(func() bool { return a.modelErrorID.Get() == model.ID && a.modelError.Get() != "" }, func() {
				ui.Row().Style(s.Gap(10)).Children(func() {
					ui.Box().Style(s.Width(24), s.NoShrink(true))
					ui.Text(func() string { return a.modelError.Get() }).
						Style(s.Grow(1), s.FontSize(9.5), s.TextColor(badCol), s.LineHeight(1.4))
				})
			})
		})
}

func (a *app) storageSettingsCard() {
	settingsCard("03 · 文件与保存", "样本、模型和生成音频留在本机；项目修改会自动写入数据库。", func() {
		settingsRow("导出位置", func() string { return a.exportDir.Get() }, func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Box().
					Style(s.Padding(6, 9), s.Radius(8), s.Background(canvas), s.BorderWidth(1), s.BorderColor(rule), s.MaxWidth(245)).
					Children(func() {
						ui.Text(func() string { return a.exportDir.Get() }).
							Style(s.FontSize(10), s.TextColor(ink2), s.MaxLines(1), s.Ellipsis("…"))
					})
				secondaryWithIcon("更改", icoFolder, a.pickExportDir)
			})
		})
		ui.Divider().Style(s.Background(rule))
		settingsRow("本地数据目录", a.userData, func() {
			ui.Text("自动保存").Style(s.FontSize(10), s.FontWeight(s.Medium), s.TextColor(okCol))
		})
	})
}

func (a *app) capabilityNote() {
	ui.Row().Style(s.Padding(13, 15), s.Gap(10), s.Align(s.Start), s.Radius(10), s.Background(s.Hex("#EFF3FA"))).
		Children(func() {
			ui.Icon(icoInfo).Style(s.Width(15), s.Height(15), s.TextColor(s.Hex("#536A91")))
			ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
				ui.Text("当前版本需要手动整理台词").Style(s.FontSize(10.5), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#34435E")))
				ui.Text("不会自动转写或识别说话人；导出操作只记录路径，不会混音生成视频。").
					Style(s.FontSize(9.5), s.TextColor(s.Hex("#536A91")), s.LineHeight(1.45))
			})
		})
}

func engineDeviceLabel(device engine.Device) string {
	parts := make([]string, 0, 4)
	if device.Description != "" && device.Description != device.Name {
		parts = append(parts, device.Description)
	}
	if device.Backend != "" {
		switch device.Backend {
		case "metal":
			parts = append(parts, "Metal")
		case "vulkan":
			parts = append(parts, "Vulkan")
		default:
			parts = append(parts, device.Backend)
		}
	}
	if device.Memory.TotalBytes > 0 {
		parts = append(parts, "可用 "+formatBytes(device.Memory.FreeBytes)+" / "+formatBytes(device.Memory.TotalBytes))
	}
	return strings.Join(parts, " · ")
}

func engineStatusLabel(status string) string {
	switch status {
	case "starting":
		return "正在检测"
	case "engineMissing":
		return "未找到本地引擎"
	case "modelMissing":
		return "所选模型未下载"
	case "unsupported":
		return "当前系统不支持"
	case "failed":
		return "检测失败"
	case "ready":
		return "引擎已就绪"
	default:
		if status == "" {
			return "尚未检测"
		}
		return status
	}
}

func settingsCard(title, sub string, body func()) {
	ui.Column().
		Style(cardStyle, s.Padding(16), s.Gap(12), s.Background(card)).
		Children(func() {
			ui.Column().Style(s.Gap(3)).Children(func() {
				ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(ink))
				ui.Text(sub).Style(s.FontSize(10.5), s.TextColor(ink3), s.MaxLines(2))
			})
			ui.Divider().Style(s.Background(rule))
			body()
		})
}

func settingsRow(title string, sub any, control func()) {
	ui.Row().Style(s.Align(s.Center), s.Gap(16)).Children(func() {
		ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
			ui.Text(title).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(ink))
			switch value := sub.(type) {
			case string:
				ui.Text(value).Style(s.FontSize(10), s.TextColor(ink3), s.MaxLines(1), s.Ellipsis("…"))
			case func() string:
				ui.Text(value).Style(s.FontSize(10), s.TextColor(ink3), s.MaxLines(1), s.Ellipsis("…"))
			}
		})
		control()
	})
}

func (a *app) pickExportDir() {
	c := ui.Current()
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title:     "选择导出目录",
			Directory: true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		c.Post(func() {
			a.exportDir.Set(paths[0])
			c.Toast("导出路径已更新：" + filepath.Base(paths[0]))
		})
	}()
}
