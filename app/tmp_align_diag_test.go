package app

import (
	"fmt"
	"testing"

	"DubMan/internal/media"
	"DubMan/internal/model"
	"DubMan/internal/store"
)

func TestTmpAlignDiag(t *testing.T) {
	st, err := store.Open("/opt/dev/DubMan/data/db")
	if err != nil {
		t.Skip(err)
	}
	projects, _, err := st.Load()
	if err != nil || len(projects) == 0 {
		t.Skip("no project")
	}
	p := projects[0]
	al := newTakeAligner()
	al.bind(func() bool { return true }, func() string { return "diag" })
	// 逐句对齐
	for i := range p.Lines {
		ln := &p.Lines[i]
		take, ready := ln.ActiveTake()
		if ln.Status != model.TakeReady || !ready {
			continue
		}
		dur, err := probeAudioDuration(take.Path)
		if err != nil {
			t.Fatal(err)
		}
		pl := al.applyTake(&p, ln, dur, false, media.New())
		tgt := alignTargetFor(&p, ln)
		end := pl.StartNS + int64(float64(pl.SourceOutNS-pl.SourceInNS)/pl.Rate)
		fmt.Printf("line %2d  区间[%.2f,%.2f] 上限%.2f  素材%.2fs  语音%.2fs  rate=%.3f level=%s  播放结束%.2f  spill=%.2f overflow=%.2f\n",
			ln.ID, model.NStoSeconds(tgt.StartNS), model.NStoSeconds(tgt.EndNS), model.NStoSeconds(tgt.LimitNS),
			model.NStoSeconds(dur), model.NStoSeconds(pl.SourceOutNS-pl.SourceInNS), pl.Rate, pl.Level,
			model.NStoSeconds(end), model.NStoSeconds(pl.SpillNS), model.NStoSeconds(pl.OverflowNS))
	}
}
