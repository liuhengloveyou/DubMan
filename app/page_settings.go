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
		ui.Watch(a.darkMode.Get, func(dark, _ bool) {
			mode := "light"
			if dark {
				mode = "dark"
			}
			_ = a.store.SetSetting("theme", mode)
		})
	}

	ui.Column().Style(fill).Children(func() {
		a.pageHeader("应用设置", func() {
			pill("本地处理", okCol, okSurface)
		})

		ui.ScrollView().Style(s.Grow(1)).Children(func() {
			ui.Column().
				Style(s.Padding(20, 36, 40, 36), s.Gap(14), s.Width(s.Fill), s.MaxWidth(820), s.AlignSelf(s.Center)).
				Children(func() {
					a.appearanceSettingsCard()
					a.engineSettingsCard()
					a.modelSettingsCard()
					a.storageSettingsCard()
					a.capabilityNote()
				})
		})
	})
}

func (a *app) appearanceSettingsCard() {
	settingsCard("00 · 外观", "主题只影响界面配色，不改变音频处理与生成结果。", func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
				ui.Text("外观模式").Style(s.FontSize(fsBody), s.FontWeight(s.Medium), s.TextColor(ink))
				ui.Text(func() string {
					if a.darkMode.Get() {
						return "当前：深色"
					}
					return "当前：浅色"
				}).Style(s.FontSize(fsMicro), s.TextColor(ink3))
			})
			ui.Switch(a.darkMode, "深色主题")
		})
	})
}

func (a *app) engineSettingsCard() {
	settingsCard("01 · 本地语音引擎", "引擎随应用安装包提供。软件启动时自动检测一次；有可用 GPU 时优先使用。", func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(12)).Children(func() {
			ui.Text("当前状态").Style(s.FontSize(fsCaption), s.TextColor(ink3))
			ui.Box().Style(s.Grow(1))
			ui.Text(func() string { return engineStatusLabel(a.engineState.Get()) }).
				Style(s.FontSize(fsMicro), s.FontWeight(s.Semibold), s.TextColor(ink))
		})

		ui.Show(func() bool { return a.engineError.Get() != "" }, func() {
			ui.Row().Style(s.Padding(9, 10), s.Radius(8), s.Background(badSurface)).
				Children(func() {
					ui.Column().Style(s.Gap(3)).Children(func() {
						ui.Text(func() string { return a.engineError.Get() }).
							Style(s.FontSize(fsMicro), s.TextColor(badCol), s.LineHeight(1.45))
						ui.Text("修复引擎或驱动后重启软件，会重新检测一次。").
							Style(s.FontSize(fsMicro), s.TextColor(ink3))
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
								ui.Text(engineDeviceLabel(d)).Style(s.FontSize(fsMicro), s.TextColor(ink2), s.Grow(1))
							})
						},
					)
				}, func() {
					ui.Text("未检测到兼容 GPU；生成时将使用 CPU。").
						Style(s.FontSize(fsMicro), s.TextColor(ink2))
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
		a.modelList(false)
	})
}

// modelList 是设置页与模型弹窗共用的模型卡片列表。
// 顶部按用途分了标签页（转语音 / 改音色 / 自动识别），点标签切换；
// compact 用于更窄的模型弹窗：隐藏「建议GPU内存」列。
func (a *app) modelList(compact bool) {
	sizeW, memW, actW := float32(70), float32(115), float32(132)
	if compact {
		sizeW, memW, actW = 60, 0, 108
	}
	ui.Row().Style(s.Gap(6), s.NoWrap(true), s.Padding(0, 10, 9, 10)).Children(func() {
		a.modelTab("tts", "转语音", compact)
		a.modelTab("vc", "改音色", compact)
		a.modelTab("asr", "自动识别", compact)
	})
	ui.Row().Style(s.Gap(10), s.Align(s.Center), s.PaddingX(10), s.PaddingBottom(3)).Children(func() {
		ui.Box().Style(s.Width(24), s.NoShrink(true))
		ui.Text("模型与用途").Style(s.Grow(1), s.FontSize(fsMicro), s.TextColor(ink3))
		ui.Column().Style(s.Width(sizeW), s.Align(s.End), s.NoShrink(true)).Children(func() {
			ui.Text("下载大小").Style(s.FontSize(fsMicro), s.TextColor(ink3))
		})
		ui.Show(func() bool { return memW > 0 }, func() {
			ui.Column().Style(s.Width(memW), s.Align(s.End), s.NoShrink(true)).Children(func() {
				ui.Text("建议GPU内存").Style(s.FontSize(fsMicro), s.TextColor(ink3))
			})
		})
		ui.Column().Style(s.Width(actW), s.Align(s.End), s.NoShrink(true)).Children(func() {
			ui.Text("操作").Style(s.FontSize(fsMicro), s.TextColor(ink3))
		})
	})
	ui.Column().Style(s.Gap(7)).Children(func() {
		// DynamicOn 按选中的用途过滤模型；弹窗在响应式 flush 里重建时
		// 这里不做直接的信号读取，避免未追踪读取。
		ui.DynamicOn(a.modelListTab.Get, func(tab string) {
			for _, model := range download.Models {
				if download.ModelTask(model.ID) != tab {
					continue
				}
				a.modelChoice(model, sizeW, memW, actW)
			}
		})
	})

	ui.Text("下载中断后可续传；失败时可重试。").
		Style(s.FontSize(fsMicro), s.TextColor(ink3))
}

// modelTab 是模型列表顶部的用途标签页。
func (a *app) modelTab(id, name string, compact bool) {
	active := func() bool { return a.modelListTab.Get() == id }
	hover := ui.NewSignal(false)
	ui.Row().
		Role(ui.RoleButton).
		Focusable().
		Label(name).
		OnHover(func(in bool) { hover.Set(in) }).
		OnClick(func() { a.modelListTab.Set(id) }).
		Style(
			s.PaddingX(10), s.PaddingY(5), s.Radius(999), s.Gap(5),
			s.Align(s.Center), s.Cursor(s.CursorPointer), s.NoShrink(true),
			s.Dynamic(func() s.Attr {
				switch {
				case active():
					return s.Of(s.Background(accent), s.BorderWidth(0))
				case hover.Get():
					return s.Of(s.Background(surfaceSubtle), s.BorderWidth(1), s.BorderColor(ruleStrong))
				default:
					return s.Of(s.Background(card), s.BorderWidth(1), s.BorderColor(rule))
				}
			}),
		).
		Children(func() {
			ui.Text(name).
				Style(
					s.FontSize(fsMicro), s.NoWrap(true),
					s.Dynamic(func() s.Attr {
						if a.modelListTab.Get() == id {
							return s.TextColor(s.RGB(255, 255, 255))
						}
						return s.TextColor(ink2)
					}),
				)
		})
}

func (a *app) modelChoice(model download.Model, sizeW, memW, actW float32) {
	progressW := actW
	if memW > 0 {
		progressW = 115
	}
	selected := func() bool {
		switch download.ModelTask(model.ID) {
		case "vc":
			return a.dubModelID.Get() == model.ID
		case "asr":
			return a.asrModelID.Get() == model.ID
		}
		return a.modelID.Get() == model.ID
	}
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
								ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
									ui.Text(model.Name).Style(s.FontSize(fsMicro), s.FontWeight(s.Semibold), s.TextColor(ink))
									ui.Show(func() bool { return download.ModelTask(model.ID) == "vc" }, func() {
										pill("改音色", accentInk, accentSoft)
									})
									ui.Show(func() bool { return download.ModelTask(model.ID) == "asr" }, func() {
										pill("自动识别", infoInk, infoSurface)
									})
								})
								ui.Text(model.Description).Style(s.FontSize(fsMicro), s.TextColor(ink3), s.MaxLines(1), s.Ellipsis("…"))
							})
						})
					})
				ui.Column().Style(s.Width(sizeW), s.Align(s.End), s.NoShrink(true)).Children(func() {
					ui.Text(model.Size).Style(s.FontSize(fsMicro), s.FontWeight(s.Medium), s.TextColor(ink2))
				})
				ui.Show(func() bool { return memW > 0 }, func() {
					ui.Column().Style(s.Width(memW), s.Align(s.End), s.NoShrink(true)).Children(func() {
						ui.Text(model.Memory).Style(s.FontSize(fsMicro), s.TextColor(ink3))
					})
				})
				ui.Column().Style(s.Width(actW), s.Align(s.End), s.NoShrink(true)).Children(func() {
					ui.Show(downloading, func() {
						ui.Button("取消下载").OnClick(a.cancelModelDownload).
							Style(s.Padding(6, 8), s.FontSize(fsMicro), s.TextColor(badCol))
					}, func() {
						ui.Show(available, func() {
							ui.Show(selected, func() {
								pill("当前使用 · 已下载", okCol, okSurface)
							}, func() {
								pill("已下载", ink2, line2)
							})
						}, func() {
							download := func() {
								if !selected() {
									a.selectModel(model.ID)
								}
								// 目标就是这一行的模型：vc 行不能被已下载的
								// TTS 模型顶掉（那会立刻提示「下载完成」）。
								a.downloadModelFor(model.ID)
							}
							// 一屏只留一个实心主按钮：只有当前选中的模型用主色实心，
							// 其余用描边按钮，避免整列都是橙块。
							ui.Show(selected, func() {
								ui.PrimaryButton("下载此模型").
									Disabled(func() bool { return a.modelProgress.Get() != "" }).
									OnClick(download).
									Style(s.Padding(6, 8), s.FontSize(fsMicro))
							}, func() {
								ui.Button("选择并下载").
									Disabled(func() bool { return a.modelProgress.Get() != "" }).
									OnClick(download).
									Style(s.Padding(6, 8), s.Radius(8), s.FontSize(fsMicro),
										s.Background(card), s.BorderWidth(1), s.BorderColor(ruleStrong),
										s.TextColor(accentInk))
							})
						})
					})
				})
			})
			ui.Show(downloading, func() {
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Width(24), s.NoShrink(true))
					ui.Text(func() string { return a.modelProgress.Get() }).
						Style(s.Grow(1), s.FontSize(fsMicro), s.TextColor(ink2), s.MaxLines(1), s.Ellipsis("…"))
					ui.ProgressBar(func() float64 { return a.modelProgressRatio.Get() }).
						Style(s.Width(progressW), s.Height(5), s.NoShrink(true))
					ui.Box().Style(s.Width(actW), s.NoShrink(true))
				})
			})
			ui.Show(func() bool { return a.modelErrorID.Get() == model.ID && a.modelError.Get() != "" }, func() {
				ui.Row().Style(s.Gap(10)).Children(func() {
					ui.Box().Style(s.Width(24), s.NoShrink(true))
					ui.Text(func() string { return a.modelError.Get() }).
						Style(s.Grow(1), s.FontSize(fsMicro), s.TextColor(badCol), s.LineHeight(1.4))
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
							Style(s.FontSize(fsMicro), s.TextColor(ink2), s.MaxLines(1), s.Ellipsis("…"))
					})
				secondaryWithIcon("更改", icoFolder, a.pickExportDir)
			})
		})
		ui.Divider().Style(s.Background(rule))
		settingsRow("本地数据目录", a.userData, func() {
			ui.Text("自动保存").Style(s.FontSize(fsMicro), s.FontWeight(s.Medium), s.TextColor(okCol))
		})
	})
}

func (a *app) capabilityNote() {
	ui.Row().Style(s.Padding(13, 15), s.Gap(10), s.Align(s.Start), s.Radius(10), s.Background(infoSurface)).
		Children(func() {
			ui.Icon(icoInfo).Style(s.Width(15), s.Height(15), s.TextColor(info))
			ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
				ui.Text("导入视频后可自动识别台词与角色").Style(s.FontSize(fsCaption), s.FontWeight(s.Semibold), s.TextColor(infoInk))
				ui.Text("在项目工作区点「自动识别台词」，本地模型会转写视频音轨并按说话人分段；识别结果仍可逐句修改，声音需要给每个角色单独选择。模型只下载一次。").
					Style(s.FontSize(fsMicro), s.TextColor(info), s.LineHeight(1.45))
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
				ui.Text(title).Style(s.FontSize(fsBody), s.FontWeight(s.Semibold), s.TextColor(ink))
				ui.Text(sub).Style(s.FontSize(fsCaption), s.TextColor(ink3), s.MaxLines(2))
			})
			ui.Divider().Style(s.Background(rule))
			body()
		})
}

func settingsRow(title string, sub any, control func()) {
	ui.Row().Style(s.Align(s.Center), s.Gap(16)).Children(func() {
		ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
			ui.Text(title).Style(s.FontSize(fsCaption), s.FontWeight(s.Medium), s.TextColor(ink))
			switch value := sub.(type) {
			case string:
				ui.Text(value).Style(s.FontSize(fsMicro), s.TextColor(ink3), s.MaxLines(1), s.Ellipsis("…"))
			case func() string:
				ui.Text(value).Style(s.FontSize(fsMicro), s.TextColor(ink3), s.MaxLines(1), s.Ellipsis("…"))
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
