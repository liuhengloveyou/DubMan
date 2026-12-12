package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// modelDialog 从转语音页打开的模型选择器：复用设置页的模型卡片，
// 但只处理模型，引擎由应用自动检测，无需用户选择。
func (a *app) modelDialog() {
	ui.Dialog(a.modelDialogOpen, func(panel ui.Element) {
		panel.Style(s.Width(820), s.MaxWidth(820), s.Padding(0), s.Radius(16), s.Gap(0), s.Background(card), s.Overflow(s.Clip))

		ui.Row().Style(s.Padding(18, 20, 14), s.Align(s.Start)).Children(func() {
			ui.Column().Style(s.Gap(4), s.Grow(1)).Children(func() {
				ui.Text("语音模型").Style(s.FontSize(fsDialog), s.FontWeight(s.Bold), s.TextColor(ink))
				ui.Text("点击卡片选定模型；下载、进度和安装状态都显示在对应卡片内。").
					Style(s.FontSize(fsCaption), s.TextColor(ink3))
			})
			ghostIconButton("关闭", icoClose, func() { a.modelDialogOpen.Set(false) })
		})

		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(430), s.Padding(0, 14, 6)).Children(func() {
			a.modelList(true)
		})

		ui.Row().Style(s.Padding(12, 20), s.Gap(8), s.Align(s.Center),
			s.BorderWidth(1, 0, 0, 0), s.BorderColor(line2)).Children(func() {
			ui.Text("顶部标签按用途分组：转语音 / 改音色 / 自动识别，各自独立选择互不影响。").
				Style(s.Grow(1), s.FontSize(fsMicro), s.TextColor(ink3))
			ui.PrimaryButton("完成").
				OnClick(func() { a.modelDialogOpen.Set(false) }).
				Style(s.Padding(6, 14), s.FontSize(fsCaption))
		})
	})
}
