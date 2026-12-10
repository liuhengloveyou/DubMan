package app

import (
	"fmt"

	"strings"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"

	"DubMan/internal/model"
)

func (a *app) inspector() {
	ui.Column().
		Style(
			s.Width(300), s.Height(s.Fill),
			s.Background(card),
			s.BorderWidth(0, 0, 0, 1), s.BorderColor(rule),
			s.NoShrink(true),
		).
		Children(func() {
			ui.DynamicOn(func() string {
				if id := a.selLine.Get(); id != 0 {
					return fmt.Sprintf("line:%d", id)
				}
				if id := a.selSpeaker.Get(); id != "" {
					return "sp:" + id
				}
				return ""
			}, func(key string) {
				switch {
				case strings.HasPrefix(key, "line:"):
					var id int
					fmt.Sscanf(key, "line:%d", &id)
					a.lineInspector(id)
				case strings.HasPrefix(key, "sp:"):
					a.speakerInspector(strings.TrimPrefix(key, "sp:"))
				default:
					a.inspectorEmpty()
				}
			})
		})
}

func (a *app) inspectorEmpty() {
	ui.Column().
		Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Padding(28), s.Gap(10)).
		Children(func() {
			ui.Box().
				Style(s.Width(46), s.Height(46), s.Radius(23), s.Background(canvas), s.Align(s.Center), s.Justify(s.Center)).
				Children(func() {
					ui.Icon(icoUser).Style(s.Width(21), s.Height(21), s.TextColor(ink3))
				})
			ui.Text("选择一位说话人或一句台词").Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(ink2), s.TextAlign(s.Center))
			ui.Text("选中后，这里会出现声音、文案与生成设置。").Style(s.FontSize(10.5), s.TextColor(ink3), s.TextAlign(s.Center), s.MaxLines(2))
		})
}

func (a *app) speakerInspector(sid string) {
	sp := a.currentPeek()
	speakerNow, ok := sp.Speaker(sid)
	if !ok {
		a.inspectorEmpty()
		return
	}
	name := ui.NewSignal(speakerNow.Name)

	ui.Watch(name.Get, func(v, _ string) {
		v = strings.TrimSpace(v)
		if v == "" {
			return
		}
		if sp, ok := a.currentPeek().Speaker(sid); ok && sp.Name == v {
			return
		}
		a.updateSpeaker(sid, func(sp *speaker) { sp.Name = v })
	})

	ui.ScrollView().Style(s.Grow(1)).Children(func() {
		ui.Column().Style(s.Padding(16), s.Gap(14)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("说话人").Style(label)
				ui.Box().Style(s.Grow(1))
				pill(sidLabel(sid), ink3, line2)
			})

			ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
				avatarLive(func() string { return a.speakerGet(sid).Name }, speakerNow.Color, 46)
				ui.Column().Style(s.Gap(5), s.Grow(1)).Children(func() {
					ui.TextInput(name).
						Placeholder("说话人名字").
						Label("说话人名字").
						Style(s.Width(s.Fill), s.FontSize(13), s.FontWeight(s.Semibold), s.Padding(5, 7), s.Radius(7), s.BorderWidth(1), s.BorderColor(rule))
					ui.Text(func() string {
						n, d := speakerStats(a.currentGet(), sid)
						return fmt.Sprintf("%d 句台词 · %s 语音", n, model.FmtDuration(d))
					}).Style(s.FontSize(10.5), s.TextColor(ink3))
				})
			})

			// 声音
			ui.Column().Style(s.Gap(7)).Children(func() {
				ui.Row().Style(s.Align(s.Center)).Children(func() {
					ui.Text("声音").Style(label)
					ui.Box().Style(s.Grow(1))
					ui.Show(func() bool { return a.speakerGet(sid).VoiceID != "" }, func() {
						ui.Text(func() string { return a.voiceLabel(a.speakerGet(sid).VoiceID) }).
							Style(s.FontSize(10), s.TextColor(okCol))
					})
				})

				ui.Show(func() bool { return a.speakerGet(sid).VoiceID != "" }, func() {
					a.voiceCardFor(sid)
				}, func() {
					ui.Column().
						Style(s.Padding(14), s.Gap(8), s.Radius(10), s.Background(accentSoft), s.Align(s.Center)).
						Children(func() {
							ui.Icon(icoWave).Style(s.Width(20), s.Height(20), s.TextColor(accent))
							ui.Text("还没有声音").Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(accentInk))
							ui.Text("选择已有声音，或上传参考音频创建一个。").
								Style(s.FontSize(10), s.TextColor(accentInk), s.TextAlign(s.Center), s.LineHeight(1.4))
						})
				})

				ui.Row().Style(s.Gap(7)).Children(func() {
					ui.Box().Style(s.Grow(1)).Children(func() {
						a.changeVoiceButton(sid)
					})
					secondaryWithIcon("克隆新声音", icoMic, func() { a.startClone(sid) }).
						Style(s.PaddingX(9), s.FontSize(10.5), s.NoShrink(true))
				})
			})

			ui.Divider().Style(s.Background(rule))

			// 统计
			ui.Column().Style(s.Gap(8)).Children(func() {
				ui.Text("这个说话人").Style(label)
				statRow("台词", func() string {
					n, _ := speakerStats(a.currentGet(), sid)
					return fmt.Sprintf("%d 句", n)
				})
				statRow("已生成", func() string {
					p := a.currentGet()
					n := 0
					for _, ln := range p.Lines {
						if ln.SpeakerID == sid && ln.Status == takeReady {
							n++
						}
					}
					return fmt.Sprintf("%d 句", n)
				})
				statRow("语音时长", func() string {
					_, d := speakerStats(a.currentGet(), sid)
					return model.FmtDuration(d)
				})
			})

			ui.Divider().Style(s.Background(rule))

			ui.Column().Style(s.Gap(7)).Children(func() {
				ui.Text("台词分布").Style(label)
				ui.Box().
					Style(s.Height(44), s.Width(s.Fill), s.Radius(8), s.Background(s.Hex("#F7F8FA")), s.Overflow(s.Clip)).
					Draw(func(pt *ui.Painter, r ui.Rect) {
						p := a.currentPeek()
						if p.Duration <= 0 {
							return
						}
						for _, ln := range p.Lines {
							if ln.SpeakerID != sid {
								continue
							}
							x := r.X + r.W*float32(ln.Start/p.Duration)
							w := r.W * float32((ln.End-ln.Start)/p.Duration)
							c := s.RGBA(100, 110, 128, 0.35)
							if ln.Status == takeReady {
								c = speakerColor(speakerNow.Color).Alpha(0.75)
							}
							pt.Fill(ui.Rect{X: x + 1, Y: r.Y + r.H*0.28, W: max(w-2, 2), H: r.H * 0.44}, c, 3)
						}
					})
			})
		})
	})
}

func sidLabel(sid string) string {
	return strings.ToUpper(sid)
}

func statRow(label string, value func() string) {
	ui.Row().Style(s.Align(s.Center)).Children(func() {
		ui.Text(label).Style(s.FontSize(11), s.TextColor(ink3))
		ui.Box().Style(s.Grow(1))
		ui.Text(value).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(ink))
	})
}

// voiceCardFor 显示说话人当前的声音。
