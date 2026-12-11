package app

import (
	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
)

func (a *app) changeVoiceButton(sid string) ui.Element {
	open := ui.NewSignal(false)
	btn := ui.Button("").
		Label(func() string {
			if a.speakerGet(sid).VoiceID == "" {
				return "选择声音"
			}
			return "更换声音"
		}).
		OnClick(func() { open.Set(true) }).
		Style(
			s.PaddingX(10), s.PaddingY(6), s.Radius(8), s.Gap(6), s.NoShrink(true),
			s.Background(card), s.BorderWidth(1), s.BorderColor(rule),
			s.FontSize(fsMicro), s.TextColor(ink),
		).
		Children(func() {
			ui.Icon(icoWave).Style(s.Width(13), s.Height(13), s.TextColor(ink2))
			ui.Text(func() string {
				if a.speakerGet(sid).VoiceID == "" {
					return "选择声音"
				}
				return "更换声音"
			}).Style(s.NoWrap(true))
		})

	ui.Popover(btn, open, func(panel ui.Element) {
		panel.Style(s.Width(276), s.Padding(8), s.Gap(2), s.Radius(12), s.Background(card), s.BorderWidth(1), s.BorderColor(rule))
		ui.Text("选择声音").Style(s.Padding(6, 6, 8, 6), label)
		ui.Show(func() bool { return len(a.voices.Get()) == 0 }, func() {
			ui.Text("声音库还是空的；可以在下方上传参考音频创建声音。").
				Style(s.Padding(5, 6), s.FontSize(fsMicro), s.TextColor(ink3), s.LineHeight(1.4))
		})
		ui.For(
			func() []voice { return a.voices.Get() },
			func(v voice) string { return v.ID },
			func(v voice) { a.voicePickRow(sid, v, open) },
		)
		ui.Divider().Style(s.Background(rule))
		ui.Button("").
			Label("克隆新声音").
			OnClick(func() {
				open.Set(false)
				a.startClone(sid)
			}).
			Style(
				s.Width(s.Fill), s.Padding(7, 8), s.Radius(8), s.Gap(7),
				s.Background(s.Transparent), s.BorderWidth(0), s.FontSize(fsCaption), s.TextColor(accentInk),
			).
			Children(func() {
				ui.Icon(icoMic).Style(s.Width(14), s.Height(14), s.TextColor(accent))
				ui.Text("克隆新声音").Style(s.NoWrap(true))
			})
	})
	return btn
}

func (a *app) voicePickRow(sid string, v voice, open *ui.Signal[bool]) {
	hover := ui.NewSignal(false)
	picked := func() bool { return a.speakerGet(sid).VoiceID == v.ID }
	ui.Row().
		Style(
			s.Padding(7, 8), s.Gap(9), s.Radius(8), s.Cursor(s.CursorPointer), s.Align(s.Center),
			s.Dynamic(func() s.Attr {
				if hover.Get() {
					return s.Background(line2)
				}
				return s.Attr{}
			}),
		).
		OnHover(func(in bool) { hover.Set(in) }).
		OnClick(func() {
			a.updateSpeaker(sid, func(sp *speaker) { sp.VoiceID = v.ID })
			open.Set(false)
			ui.Current().Toast("已把 " + v.Name + " 分配给这个说话人")
		}).
		Children(func() {
			ui.Box().
				Style(s.Width(28), s.Height(28), s.Radius(9), s.Background(speakerColor(v.Color)), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).
				Children(func() {
					ui.Text(initial(v.Name)).Style(s.FontSize(fsMicro), s.FontWeight(s.Bold), s.TextColor(s.RGB(255, 255, 255)))
				})
			ui.Column().Style(s.Gap(1), s.Grow(1)).Children(func() {
				ui.Text(v.Name).Style(s.FontSize(fsCaption), s.FontWeight(s.Medium), s.TextColor(ink))
				ui.Text(v.Desc).Style(s.FontSize(fsMicro), s.TextColor(ink3), s.MaxLines(1), s.Ellipsis("…"))
			})
			ui.Show(picked, func() {
				ui.Icon(icoCheck).Style(s.Width(13), s.Height(13), s.TextColor(accent))
			})
		})
}

func (a *app) lineGenerationLabel(id int) string {
	switch a.lineGet(id).Status {
	case takeReady:
		return "重新生成这一句"
	case takeFailed:
		return "重试生成"
	default:
		return "生成这一句"
	}
}
