package app

import (
	"fmt"
	"testing"

	"DubMan/internal/align"
	"DubMan/internal/media"
	"DubMan/internal/model"
	"DubMan/internal/store"
)

func TestTmpPauseDiag(t *testing.T) {
	st, err := store.Open("/opt/dev/DubMan/data/db")
	if err != nil {
		t.Skip(err)
	}
	projects, _, err := st.Load()
	if err != nil || len(projects) == 0 {
		t.Skip("no project")
	}
	p := projects[0]
	svc := media.New()
	for i := range p.Lines {
		ln := &p.Lines[i]
		take, ready := ln.ActiveTake()
		if ln.Status != model.TakeReady || !ready {
			continue
		}
		dur, _ := probeAudioDuration(take.Path)
		vs := (&takeAligner{}).valleys(svc, take.Path)
		head, tail := alignHeadTail(vs, dur)
		inner := int64(0)
		count := 0
		for _, v := range vs {
			if v.InNS <= 0 || v.OutNS >= dur-1_000_000 {
				continue
			}
			inner += v.Duration()
			count++
		}
		save := inner - int64(count)*120_000_000
		if save < 0 {
			save = 0
		}
		fmt.Printf("line %2d 素材%.2fs  首静音%.2f 尾静音%.2f 句中停顿%d处共%.2fs  压到120ms可省%.2fs → 需变速 %.3f→%.3f\n",
			ln.ID, model.NStoSeconds(dur), model.NStoSeconds(head.Duration()), model.NStoSeconds(tail.Duration()),
			count, model.NStoSeconds(inner), model.NStoSeconds(save),
			float64(dur)/float64(model.SecondsToNS(ln.End)-model.SecondsToNS(ln.Start)),
			float64(dur-save)/float64(model.SecondsToNS(ln.End)-model.SecondsToNS(ln.Start)))
	}
}

func alignHeadTail(vs []align.Valley, dur int64) (align.Valley, align.Valley) {
	var head, tail align.Valley
	for _, v := range vs {
		if v.InNS <= 0 && v.Duration() > head.Duration() {
			head = v
		}
		if v.OutNS >= dur-1_000_000 && v.Duration() > tail.Duration() {
			tail = v
		}
	}
	return head, tail
}
