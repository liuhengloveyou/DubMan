package app

import (
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"

	"DubMan/internal/model"
)

func (a *app) voiceCardFor(sid string) {
	ui.Row().
		Style(
			s.Padding(10), s.Gap(10), s.Align(s.Center),
			s.Radius(10), s.BorderWidth(1), s.BorderColor(rule), s.Background(s.Hex("#FBFCFD")),
		).
		Children(func() {
			ui.Box().
				Style(
					s.Width(34), s.Height(34), s.Radius(10), s.NoShrink(true),
					s.Align(s.Center), s.Justify(s.Center),
					s.Dynamic(func() s.Attr {
						v, ok := a.findVoice(a.speakerGet(sid).VoiceID)
						if !ok {
							return s.Background(line2)
						}
						return s.Background(speakerColor(v.Color))
					}),
				).
				Children(func() {
					ui.Icon(icoWave).Style(s.Width(16), s.Height(16), s.TextColor(s.RGB(255, 255, 255)))
				})
			ui.Column().Style(s.Gap(1), s.Grow(1)).Children(func() {
				ui.Text(func() string {
					v, _ := a.findVoice(a.speakerGet(sid).VoiceID)
					return v.Name
				}).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(ink), s.MaxLines(1), s.Ellipsis("…"))
				ui.Text(func() string {
					v, _ := a.findVoice(a.speakerGet(sid).VoiceID)
					return v.Desc
				}).Style(s.FontSize(9.5), s.TextColor(ink3), s.MaxLines(1), s.Ellipsis("…"))
			})
			ghostIconButton("试听这个声音", icoPlay, func() {
				v, _ := a.findVoice(a.speakerGet(sid).VoiceID)
				a.playAudio(v.SamplePath, "声音样本")
			})
		})
}

func (a *app) changeVoiceButton(sid string) ui.Element {
	open := ui.NewSignal(false)
	btn := ui.Button("").
		Label(func() string {
			if a.speakerGet(sid).VoiceID == "" {
				return "选择已有声音"
			}
			return "更换声音"
		}).
		OnClick(func() { open.Set(true) }).
		Style(
			s.Width(s.Fill), s.PaddingY(7), s.Radius(8), s.Gap(6),
			s.Background(card), s.BorderWidth(1), s.BorderColor(rule),
			s.FontSize(11), s.TextColor(ink),
		).
		Children(func() {
			ui.Icon(icoWave).Style(s.Width(13), s.Height(13), s.TextColor(ink2))
			ui.Text(func() string {
				if a.speakerGet(sid).VoiceID == "" {
					return "选择已有声音"
				}
				return "更换声音"
			}).Style(s.NoWrap(true))
		})

	ui.Popover(btn, open, func(panel ui.Element) {
		panel.Style(s.Width(276), s.Padding(8), s.Gap(2), s.Radius(12), s.Background(card), s.BorderWidth(1), s.BorderColor(rule))
		ui.Text("选择声音").Style(s.Padding(6, 6, 8, 6), label)
		ui.Show(func() bool { return len(a.voices.Get()) == 0 }, func() {
			ui.Text("声音库还是空的；可以在下方上传参考音频创建声音。").
				Style(s.Padding(5, 6), s.FontSize(9.5), s.TextColor(ink3), s.LineHeight(1.4))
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
				s.Background(s.Transparent), s.BorderWidth(0), s.FontSize(11.5), s.TextColor(accentInk),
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
					ui.Text(initial(v.Name)).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.RGB(255, 255, 255)))
				})
			ui.Column().Style(s.Gap(1), s.Grow(1)).Children(func() {
				ui.Text(v.Name).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(ink))
				ui.Text(v.Desc).Style(s.FontSize(9.5), s.TextColor(ink3), s.MaxLines(1), s.Ellipsis("…"))
			})
			ui.Show(picked, func() {
				ui.Icon(icoCheck).Style(s.Width(13), s.Height(13), s.TextColor(accent))
			})
		})
}

func (a *app) lineInspector(id int) {
	ln := a.currentPeek()
	lineNow, ok := ln.LineByID(id)
	if !ok {
		a.inspectorEmpty()
		return
	}
	text := ui.NewSignal(lineNow.Text)
	original := lineNow.Text
	start := ui.NewSignal(strconv.FormatFloat(lineNow.Start, 'f', 1, 64))
	end := ui.NewSignal(strconv.FormatFloat(lineNow.End, 'f', 1, 64))

	ui.Watch(text.Get, func(v, _ string) {
		if strings.TrimSpace(v) == original {
			return
		}
		a.updateLine(id, func(x *line) { x.Text = v })
	})
	ui.Watch(start.Get, func(raw, _ string) {
		value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		current, _ := a.currentPeek().LineByID(id)
		if err == nil && value >= 0 && value < current.End && value != current.Start {
			a.updateLine(id, func(ln *line) { ln.Start = value })
		}
	})
	ui.Watch(end.Get, func(raw, _ string) {
		value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		current, _ := a.currentPeek().LineByID(id)
		if err == nil && value > current.Start && value != current.End {
			a.updateLine(id, func(ln *line) { ln.End = value })
		}
	})

	sp, _ := ln.Speaker(lineNow.SpeakerID)

	ui.ScrollView().Style(s.Grow(1)).Children(func() {
		ui.Column().Style(s.Padding(16), s.Gap(14)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(fmt.Sprintf("台词 %02d", id)).Style(label)
				ui.Box().Style(s.Grow(1))
				ui.Box().
					Style(
						s.Padding(3, 7), s.Radius(999), s.Gap(5), s.Align(s.Center), s.Cursor(s.CursorPointer),
						s.Background(s.RGBA(speakerColor(sp.Color).R, speakerColor(sp.Color).G, speakerColor(sp.Color).B, 0.1)),
					).
					OnClick(func() {
						a.selSpeaker.Set(lineNow.SpeakerID)
						a.selLine.Set(0)
					}).
					Children(func() {
						dot(speakerColor(sp.Color), 5)
						ui.Text(func() string { return a.speakerGet(lineNow.SpeakerID).Name }).Style(s.FontSize(9.5), s.FontWeight(s.Medium), s.TextColor(speakerColor(sp.Color)))
					})
			})

			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Icon(icoClock).Style(s.Width(12), s.Height(12), s.TextColor(ink3))
				ui.Text(func() string {
					current := a.lineGet(id)
					return fmt.Sprintf("%s – %s", model.FmtClock(current.Start), model.FmtClock(current.End))
				}).
					Style(s.FontSize(10.5), s.TextColor(ink2))
				ui.Box().Style(s.Grow(1))
				ui.Show(func() bool { return a.lineGet(id).Status == takeReady }, func() {
					pill("已生成", s.Hex("#176B4E"), s.Hex("#EAF6F1"))
				}, func() {
					ui.Show(func() bool { return a.lineGet(id).Status == takeWorking }, func() {
						pill("生成中", accentInk, accentSoft)
					}, func() {
						ui.Show(func() bool { return a.lineGet(id).Status == takeFailed }, func() {
							pill("生成失败", badCol, s.Hex("#FDEDEE"))
						}, func() {
							pill("待生成", ink3, line2)
						})
					})
				})
			})

			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.TextInput(start).Placeholder("0.0").Label("开始时间（秒）").
					Style(s.Width(100), s.FontSize(10), s.Padding(6, 8), s.Radius(7), s.BorderWidth(1), s.BorderColor(rule))
				ui.TextInput(end).Placeholder("3.0").Label("结束时间（秒）").
					Style(s.Width(100), s.FontSize(10), s.Padding(6, 8), s.Radius(7), s.BorderWidth(1), s.BorderColor(rule))
				ui.Text("时间单位：秒").Style(s.FontSize(9), s.TextColor(ink3))
			})

			ui.Column().Style(s.Gap(6)).Children(func() {
				ui.Text("台词").Style(label)
				ui.TextArea(text).
					Lines(4, 8).
					Label("台词内容").
					Style(s.Width(s.Fill), s.FontSize(12), s.LineHeight(1.55), s.Padding(9), s.Radius(9), s.BorderWidth(1), s.BorderColor(rule), s.MinHeight(0))
				ui.Text("只影响这一句，不会改动说话人的其他台词。").Style(s.FontSize(9.5), s.TextColor(ink3))
			})

			// 生成
			ui.Column().Style(s.Gap(8)).Children(func() {
				ui.Row().Style(s.Gap(7)).Children(func() {
					ui.PrimaryButton("").
						Label(func() string { return a.lineGenerationLabel(id) }).
						Disabled(func() bool {
							sp := a.speakerGet(lineNow.SpeakerID)
							return sp.VoiceID == "" || strings.TrimSpace(text.Get()) == "" || !a.modelAvailable.Get() || a.lineGet(id).Status == takeWorking || a.generating.Get()
						}).
						OnClick(func() { a.generateLine(id) }).
						Style(s.Grow(1), s.PaddingY(8), s.Radius(9), s.Gap(6), s.FontSize(11.5), s.FontWeight(s.Semibold)).
						Children(func() {
							ui.Icon(icoSpark).Style(s.Width(14), s.Height(14))
							ui.Text(func() string { return a.lineGenerationLabel(id) }).Style(s.NoWrap(true))
						})
					ui.Show(func() bool { return a.lineGet(id).Status == takeReady }, func() {
						ghostIconButton("试听这一句", icoPlay, func() {
							a.playAudio(a.lineGet(id).TakePath, "配音")
						})
					})
				})
				ui.Show(func() bool { return a.lineGet(id).Status == takeFailed }, func() {
					ui.Text(func() string { return a.lineGet(id).TakeError }).
						Style(s.FontSize(9.5), s.TextColor(badCol), s.LineHeight(1.4))
				})
				ui.Show(func() bool { return a.speakerGet(lineNow.SpeakerID).VoiceID == "" }, func() {
					ui.Text("先给这位说话人选择声音，才能生成。").Style(s.FontSize(10), s.TextColor(warnCol))
				})
				ui.Show(func() bool { return strings.TrimSpace(text.Get()) == "" }, func() {
					ui.Text("请填写这句台词内容。").Style(s.FontSize(10), s.TextColor(warnCol))
				})
				ui.Show(func() bool { return !a.modelAvailable.Get() }, func() {
					ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
						ui.Text("生成前需要在设置中选择并下载语音模型。").
							Style(s.FontSize(9.5), s.TextColor(warnCol), s.Grow(1))
						ui.Button("打开设置").OnClick(func() { a.goPage(2) }).
							Style(s.Padding(5, 8), s.FontSize(9.5), s.NoShrink(true))
					})
				})
			})

			ui.Show(func() bool { return a.lineGet(id).Status == takeReady }, func() {
				ui.Column().Style(s.Gap(7)).Children(func() {
					ui.Text("当前配音").Style(label)
					ui.Box().
						Style(s.Padding(10), s.Gap(9), s.Align(s.Center), s.Radius(9), s.Background(s.Hex("#F7F9F8")), s.BorderWidth(1), s.BorderColor(s.Hex("#E2EFE8"))).
						Children(func() {
							ui.Box().
								Style(s.Width(28), s.Height(28), s.Radius(8), s.Background(s.Hex("#EAF6F1")), s.Align(s.Center), s.Justify(s.Center)).
								Children(func() {
									ui.Icon(icoWave).Style(s.Width(14), s.Height(14), s.TextColor(okCol))
								})
							ui.Column().Style(s.Gap(1), s.Grow(1)).Children(func() {
								ui.Text(func() string {
									return a.voiceLabel(a.lineGet(id).TakeVoice) + " · 已生成"
								}).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(ink))
								ui.Text("和说话人当前声音一致").Style(s.FontSize(9.5), s.TextColor(ink3))
							})
							ui.Text(func() string {
								ln := a.lineGet(id)
								return model.FmtDuration(ln.TakeDuration)
							}).Style(s.FontSize(9.5), s.TextColor(ink3))
						})
				})
			})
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
