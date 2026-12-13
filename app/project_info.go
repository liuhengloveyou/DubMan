package app

import (
	"fmt"
	"math/big"
	"strings"

	"DubMan/internal/model"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// projectInfoDialog 是项目信息弹窗：改名和查看/调整项目级设置。
// 改名只影响显示；设置默认继承自探测结果，显式修改后写入 ProjectSettings。
func (a *app) projectInfoDialog() {
	ui.Dialog(a.projectInfoOpen, func(panel ui.Element) {
		panel.Style(s.Width(480), s.Padding(0), s.Radius(16), s.Gap(0), s.Background(card), s.Overflow(s.Clip))

		ui.Row().Style(s.Padding(18, 22, 12), s.Align(s.Start), s.Gap(12)).Children(func() {
			ui.Box().
				Style(s.Width(34), s.Height(34), s.Radius(10), s.Background(accentSoft), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).
				Children(func() {
					ui.Icon(icoFilm).Style(s.Width(17), s.Height(17), s.TextColor(accentInk))
				})
			ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
				ui.Text("项目信息").Style(s.FontSize(fsDialog), s.FontWeight(s.Bold), s.TextColor(ink))
				ui.Text("改名只影响显示；设置供导出与混音使用，留空表示跟随原视频").
					Style(s.FontSize(fsCaption), s.TextColor(ink3))
			})
			ghostIconButton("关闭", icoClose, func() { a.projectInfoOpen.Set(false) })
		})

		name := ui.NewSignal(a.currentGet().Name)
		width := ui.NewSignal(settingString(a.currentGet().Settings.Width))
		height := ui.NewSignal(settingString(a.currentGet().Settings.Height))
		fps := ui.NewSignal(settingFractionString(a.currentGet().Settings.FrameRateNum, a.currentGet().Settings.FrameRateDen))
		sampleRate := ui.NewSignal(settingString(a.currentGet().Settings.AudioSampleRate))

		ui.Column().Style(s.Padding(0, 22, 16), s.Gap(12)).Children(func() {
			infoRow := func(label, value string) {
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Text(label).Style(s.FontSize(fsCaption), s.TextColor(ink3), s.NoShrink(true))
					ui.Text(value).Style(s.FontSize(fsCaption), s.TextColor(ink), s.NoWrap(true))
				})
			}
			cur := a.currentGet()
			infoRow("源文件", cur.VideoPath)
			if cur.Container.FormatName != "" {
				size := ""
				if cur.Container.FileSize > 0 {
					size = fmt.Sprintf(" · %.1f MB", float64(cur.Container.FileSize)/1024/1024)
				}
				infoRow("容器", strings.ToUpper(cur.Container.FormatName)+size)
			}
			infoRow("时长", model.FmtDuration(cur.Duration))

			ui.Column().Style(s.Gap(6)).Children(func() {
				ui.Text("项目名称").Style(label)
				ui.TextInput(name).
					Placeholder("项目名称").
					Label("项目名称").
					Style(s.Width(s.Fill), s.FontSize(fsCaption), s.Padding(8, 10), s.Radius(9), s.BorderWidth(1), s.BorderColor(rule))
			})

			ui.Row().Style(s.Gap(10)).Children(func() {
				ui.Column().Style(s.Gap(6), s.Grow(1)).Children(func() {
					ui.Text("宽度（px）").Style(label)
					ui.TextInput(width).Placeholder("跟随原视频").Label("宽度").
						Style(s.Width(s.Fill), s.FontSize(fsCaption), s.Padding(8, 10), s.Radius(9), s.BorderWidth(1), s.BorderColor(rule))
				})
				ui.Column().Style(s.Gap(6), s.Grow(1)).Children(func() {
					ui.Text("高度（px）").Style(label)
					ui.TextInput(height).Placeholder("跟随原视频").Label("高度").
						Style(s.Width(s.Fill), s.FontSize(fsCaption), s.Padding(8, 10), s.Radius(9), s.BorderWidth(1), s.BorderColor(rule))
				})
			})
			ui.Row().Style(s.Gap(10)).Children(func() {
				ui.Column().Style(s.Gap(6), s.Grow(1)).Children(func() {
					ui.Text("帧率（fps，如 29.97）").Style(label)
					ui.TextInput(fps).Placeholder("跟随原视频").Label("帧率").
						Style(s.Width(s.Fill), s.FontSize(fsCaption), s.Padding(8, 10), s.Radius(9), s.BorderWidth(1), s.BorderColor(rule))
				})
				ui.Column().Style(s.Gap(6), s.Grow(1)).Children(func() {
					ui.Text("音频采样率（Hz）").Style(label)
					ui.TextInput(sampleRate).Placeholder("跟随原视频").Label("采样率").
						Style(s.Width(s.Fill), s.FontSize(fsCaption), s.Padding(8, 10), s.Radius(9), s.BorderWidth(1), s.BorderColor(rule))
				})
			})
		})

		ui.Row().Style(s.Padding(12, 20, 16, 20), s.Gap(8), s.Align(s.Center),
			s.BorderWidth(1, 0, 0, 0), s.BorderColor(rule)).Children(func() {
			ui.Box().Style(s.Grow(1))
			ui.Button("取消").OnClick(func() { a.projectInfoOpen.Set(false) })
			ui.PrimaryButton("保存").OnClick(func() {
				a.saveProjectInfo(name.Peek(), width.Peek(), height.Peek(), fps.Peek(), sampleRate.Peek())
				a.projectInfoOpen.Set(false)
			})
		})
	})
}

func settingString(v int) string {
	if v <= 0 {
		return ""
	}
	return fmt.Sprintf("%d", v)
}

func settingFractionString(num, den int64) string {
	if num <= 0 || den <= 0 {
		return ""
	}
	return fmt.Sprintf("%.3f", float64(num)/float64(den))
}

// saveProjectInfo 校验并保存项目名称与设置；解析失败的字段回退为跟随原视频。
func (a *app) saveProjectInfo(name, width, height, fps, sampleRate string) {
	openID := a.openID.Peek()
	list := append([]project(nil), a.projects.Peek()...)
	for i := range list {
		if list[i].ID != openID {
			continue
		}
		p := &list[i]
		if trimmed := strings.TrimSpace(name); trimmed != "" {
			p.Name = trimmed
		}
		p.Settings.Width = parseIntInput(width)
		p.Settings.Height = parseIntInput(height)
		p.Settings.AudioSampleRate = parseIntInput(sampleRate)
		num, den := parseFPSInput(fps)
		p.Settings.FrameRateNum, p.Settings.FrameRateDen = num, den
		p.Updated = "刚刚"
		break
	}
	a.projects.Set(list)
	a.persist()
	ui.Current().Toast("项目信息已保存")
}

func parseIntInput(v string) int {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	n := 0
	if _, err := fmt.Sscanf(v, "%d", &n); err != nil || n < 0 {
		return 0
	}
	return n
}

// parseFPSInput 接受十进制（29.97）或分数（30000/1001）；非法输入返回 0。
func parseFPSInput(v string) (int64, int64) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, 0
	}
	if num, den, ok := strings.Cut(v, "/"); ok {
		n, d := parseInt64Input(num), parseInt64Input(den)
		if n > 0 && d > 0 {
			return n, d
		}
		return 0, 0
	}
	r, ok := new(big.Rat).SetString(v)
	if !ok || r.Sign() <= 0 {
		return 0, 0
	}
	r.Mul(r, new(big.Rat).SetInt64(1001))
	den := new(big.Int).Quo(r.Num(), r.Denom())
	if !den.IsInt64() {
		return 0, 0
	}
	return den.Int64(), 1001
}

func parseInt64Input(v string) int64 {
	n := int64(0)
	if _, err := fmt.Sscanf(strings.TrimSpace(v), "%d", &n); err != nil {
		return 0
	}
	return n
}
