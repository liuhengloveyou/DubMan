package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"DubMan/internal/mixer"
	"DubMan/internal/model"
	"DubMan/internal/store"
	"DubMan/internal/timeline"
)

func main() {
	st, err := store.Open("/opt/dev/DubMan/data/db")
	if err != nil {
		panic(err)
	}
	projects, _, err := st.Load()
	if err != nil {
		panic(err)
	}
	p := projects[0]
	fmt.Println("project", p.ID, "duration", p.Duration, "timelineNS", p.Timeline.DurationNS)
	fmt.Println("audioTracks:", len(p.AudioTracks))
	for _, t := range p.AudioTracks {
		fmt.Println("  ", t.ID, t.Name, t.File)
		if st, err := os.Stat(t.File); err != nil {
			fmt.Println("     FILE MISSING", err)
		} else {
			fmt.Println("     size", st.Size())
		}
	}
	for _, tr := range p.Timeline.Tracks {
		fmt.Printf("track %s enabled=%v muted=%v clips=%d\n", tr.ID, tr.Enabled, tr.Muted, len(tr.Clips))
		for _, cl := range tr.Clips {
			if cl.StartNS+cl.DurationNS() > p.Timeline.DurationNS {
				fmt.Printf("   !! OVERFLOW clip=%s start=%.3f dur=%.3f end=%.3f > timeline %.3f\n",
					cl.ID, model.NStoSeconds(cl.StartNS), model.NStoSeconds(cl.DurationNS()),
					model.NStoSeconds(cl.EndNS()), model.NStoSeconds(p.Timeline.DurationNS))
			}
		}
	}
	// 模拟版本合成：把逐句轨启用后编译
	out := filepath.Join(os.TempDir(), "diag-mix.wav")
	tracks := append([]model.Track(nil), p.Timeline.Tracks...)
	for i := range tracks {
		if tracks[i].ID == "track_dub_s1" {
			tracks[i].Enabled, tracks[i].Muted = true, false
		}
	}
	snap := p
	snap.Timeline.Tracks = tracks
	c := timeline.NewCompiler(mixer.NewFFmpeg(""), timeline.NewResolver(p.Assets))
	err = c.CompileAudio(context.Background(), snap.Timeline, out, nil)
	fmt.Println("compile err:", err)
	_ = os.Remove(out)
}
