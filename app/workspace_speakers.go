package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"

	"DubMan/internal/model"
)

func (a *app) speakerPanel() {
	ui.Column().
		Style(
			s.Width(252), s.Height(s.Fill),
			s.Background(card),
			s.BorderWidth(0, 1, 0, 0), s.BorderColor(rule),
			s.NoShrink(true),
		).
		Children(func() {
			ui.Row().Style(s.Padding(15, 12, 10, 14), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text("说话人").Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(ink))
				ui.Text(func() string { return fmt.Sprintf("%d", len(a.currentGet().Speakers)) }).
					Style(s.FontSize(10.5), s.TextColor(ink3))
				ui.Box().Style(s.Grow(1))
				pill("手动管理", ink3, line2)
			})
			ui.Text("声音只替换说话人的音色，台词和节奏不变。").
				Style(s.Padding(0, 14, 10, 14), s.FontSize(10.5), s.TextColor(ink3), s.LineHeight(1.5))

			ui.ScrollView().Style(s.Grow(1)).Children(func() {
				ui.Column().Style(s.Padding(0, 10, 14, 10), s.Gap(8)).Children(func() {
					ui.For(
						func() []speaker { return a.currentGet().Speakers },
						func(sp speaker) string { return sp.ID },
						func(sp speaker) { a.speakerCard(sp) },
					)
					ui.Button("").
						Label("添加说话人").
						OnClick(a.addSpeaker).
						Style(
							s.Width(s.Fill), s.PaddingY(8), s.Radius(9),
							s.Gap(6), s.Background(s.Transparent), s.BorderWidth(1), s.BorderColor(rule),
							s.TextColor(ink2), s.FontSize(11),
						).
						Children(func() {
							ui.Icon(icoPlus).Style(s.Width(13), s.Height(13), s.TextColor(ink3))
							ui.Text("添加说话人").Style(s.NoWrap(true))
						})
				})
			})
		})
}

func (a *app) speakerCard(sp speaker) {
	hover := ui.NewSignal(false)
	selected := func() bool { return a.selSpeaker.Get() == sp.ID }

	ui.Column().
		Style(
			s.Padding(9), s.Gap(8), s.Radius(10),
			s.Background(card),
			s.BorderWidth(1),
			s.Cursor(s.CursorPointer),
			s.Dynamic(func() s.Attr {
				if selected() {
					return s.Of(s.BorderColor(accent), s.Background(accentSoft))
				}
				if hover.Get() {
					return s.Of(s.BorderColor(s.Hex("#DDE0E7")), s.Background(s.Hex("#FAFBFC")))
				}
				return s.Of(s.BorderColor(rule))
			}),
		).
		OnHover(func(in bool) { hover.Set(in) }).
		OnClick(func() {
			a.selSpeaker.Set(sp.ID)
			a.selLine.Set(0)
		}).
		Children(func() {
			ui.Row().Style(s.Gap(9), s.Align(s.Center)).Children(func() {
				avatarLive(func() string { return a.speakerGet(sp.ID).Name }, sp.Color, 32)
				ui.Column().Style(s.Gap(1), s.Grow(1)).Children(func() {
					ui.Text(func() string { return a.speakerGet(sp.ID).Name }).
						Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(ink), s.MaxLines(1), s.Ellipsis("…"))
					ui.Text(func() string {
						n, d := speakerStats(a.currentGet(), sp.ID)
						return fmt.Sprintf("%d 句 · %s", n, model.FmtDuration(d))
					}).Style(s.FontSize(10.5), s.TextColor(ink3), s.NoWrap(true))
				})
				ui.Show(func() bool { return a.speakerGet(sp.ID).VoiceID != "" }, func() {
					ui.Box().
						Style(s.Width(17), s.Height(17), s.Radius(9), s.Background(s.RGBA(18, 166, 111, 0.13)), s.Align(s.Center), s.Justify(s.Center)).
						Children(func() {
							ui.Icon(icoCheck).Style(s.Width(10), s.Height(10), s.TextColor(okCol))
						})
				}, func() {
					ui.Box().Style(s.Width(17), s.Height(17), s.Radius(9), s.BorderWidth(1.4), s.BorderColor(s.Hex("#D6DAE2")))
				})
			})

			ui.Row().
				Style(
					s.Width(s.Fill), s.Padding(6, 7), s.Radius(7), s.Gap(6), s.Align(s.Center),
					s.Dynamic(func() s.Attr {
						if a.speakerGet(sp.ID).VoiceID != "" {
							return s.Background(s.RGBA(255, 255, 255, 0.85))
						}
						return s.Background(accentSoft)
					}),
				).
				Children(func() {
					ui.Show(func() bool { return a.speakerGet(sp.ID).VoiceID != "" }, func() {
						ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
							ui.Box().Style(
								s.Width(6), s.Height(6), s.Radius(3),
								s.Dynamic(func() s.Attr {
									v, ok := a.findVoice(a.speakerGet(sp.ID).VoiceID)
									if !ok {
										return s.Background(ink3)
									}
									return s.Background(speakerColor(v.Color))
								}),
							)
							ui.Text(func() string { return a.voiceLabel(a.speakerGet(sp.ID).VoiceID) }).
								Style(s.FontSize(10.5), s.FontWeight(s.Medium), s.TextColor(ink), s.MaxLines(1), s.Ellipsis("…"), s.Grow(1))
							ui.Text("已就绪").Style(s.FontSize(9.5), s.TextColor(okCol), s.NoWrap(true))
						})
					}, func() {
						ui.Row().Style(s.Gap(5), s.Align(s.Center), s.Justify(s.Center), s.Width(s.Fill)).Children(func() {
							ui.Icon(icoPlus).Style(s.Width(11), s.Height(11), s.TextColor(accentInk))
							ui.Text("未选择声音").Style(s.FontSize(10.5), s.FontWeight(s.Medium), s.TextColor(accentInk), s.NoWrap(true))
						})
					})
				})
		})
}

func speakerStats(p project, sid string) (int, float64) {
	n := 0
	d := 0.0
	for _, ln := range p.Lines {
		if ln.SpeakerID == sid {
			n++
			d += ln.End - ln.Start
		}
	}
	return n, d
}

func (a *app) speakerGet(sid string) speaker {
	sp, _ := a.currentGet().Speaker(sid)
	return sp
}

func (a *app) lineGet(id int) line {
	ln, _ := a.currentGet().LineByID(id)
	return ln
}

func (a *app) addSpeaker() {
	cur := a.currentPeek()
	id := fmt.Sprintf("s%d", len(cur.Speakers)+1)
	a.update(func(p *project) {
		p.Speakers = append(p.Speakers, speaker{ID: id, Name: fmt.Sprintf("说话人 %d", len(p.Speakers)+1), Color: len(p.Speakers) % len(speakerColors)})
	})
	ui.Current().Toast("已添加说话人，可以给它分配声音")
}

func (a *app) addLine() {
	p := a.currentPeek()
	if len(p.Speakers) == 0 {
		ui.Current().Toast("请先添加一位说话人")
		return
	}
	sid := a.selSpeaker.Peek()
	if _, ok := p.Speaker(sid); !ok {
		sid = p.Speakers[0].ID
	}
	id := 1
	start := 0.0
	for _, ln := range p.Lines {
		id = max(id, ln.ID+1)
		start = max(start, ln.End+0.1)
	}
	created := line{ID: id, SpeakerID: sid, Start: start, End: start + 3, Status: takePending}
	a.update(func(project *project) { project.Lines = append(project.Lines, created) })
	a.selLine.Set(id)
	a.selSpeaker.Set(sid)
}

// ---------- 中间：视频、走带、时间轴 ----------
