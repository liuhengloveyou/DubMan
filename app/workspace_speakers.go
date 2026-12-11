package app

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"
)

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
	// 新角色直接切到它的标签页：下一步就是给它选声音。
	a.scriptRole.Set(id)
	a.selSpeaker.Set(id)
	a.selLine.Set(0)
	ui.Current().Toast("已添加角色，现在给它选一个声音")
}

func (a *app) addLine() {
	p := a.currentPeek()
	if len(p.Speakers) == 0 {
		ui.Current().Toast("请先添加一位角色")
		return
	}
	sid := a.scriptRole.Peek()
	if _, ok := p.Speaker(sid); !ok {
		sid = a.selSpeaker.Peek()
	}
	if _, ok := p.Speaker(sid); !ok {
		sid = p.Speakers[0].ID
	}
	id := 1
	start := 0.0
	for _, ln := range p.Lines {
		id = max(id, ln.ID+1)
		start = max(start, ln.End+0.1)
	}
	if p.Duration > 0 && start+minLineGap > p.Duration {
		start = math.Max(p.Duration-3, 0)
	}
	end := start + 3
	if p.Duration > 0 && end > p.Duration {
		end = p.Duration
	}
	created := line{ID: id, SpeakerID: sid, Start: round1(start), End: round1(end), Status: takePending}
	a.update(func(project *project) { project.Lines = append(project.Lines, created) })
	a.selectLine(id)
	a.revealLine(id)
}

// ---------- 中间：视频、走带、时间轴 ----------
