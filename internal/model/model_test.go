package model

import "testing"

func TestImportedProjectDoesNotInventSpeech(t *testing.T) {
	p := ImportedProject("/tmp/real-video.mp4", "p1")
	if p.VideoPath != "/tmp/real-video.mp4" || p.Video != "real-video.mp4" {
		t.Fatalf("video metadata not preserved: %#v", p)
	}
	if len(p.Speakers) != 0 || len(p.Lines) != 0 || p.Duration != 0 {
		t.Fatalf("import invented analysis data: %#v", p)
	}
}

func TestProgressUsesOnlyCompletedLines(t *testing.T) {
	p := Project{Lines: []Line{
		{ID: 1, Status: TakeReady, ActiveTakeID: "t1", Takes: []Take{{ID: "t1", Path: "/tmp/t1.wav", Status: TakeReady}}},
		{ID: 2, Status: TakePending},
	}}
	if got := p.Progress(); got != 0.5 {
		t.Fatalf("progress = %v, want 0.5", got)
	}
}

func TestLineTakeSelectionKeepsHistory(t *testing.T) {
	ln := Line{Takes: []Take{
		{ID: "take-a", Path: "/tmp/a.wav", Status: TakeReady},
		{ID: "take-b", Path: "/tmp/b.wav", Status: TakeReady},
	}}
	if !ln.SelectTake("take-a") { t.Fatal("failed to select first take") }
	if !ln.SelectTake("take-b") { t.Fatal("failed to switch to second take") }
	if len(ln.Takes) != 2 || ln.ActiveTakeID != "take-b" {
		t.Fatalf("selection destroyed take history: %+v", ln)
	}
	ln.Takes[0].Stale = true
	if ln.SelectTake("take-a") { t.Fatal("stale take should not become active") }
}

func TestEnsureTargetRangeCopiesSourceOnlyWhenUnset(t *testing.T) {
	ln := Line{Start: 1.25, End: 3.5}
	ln.EnsureTargetRange()
	if ln.TargetStartNS != 1_250_000_000 || ln.TargetEndNS != 3_500_000_000 {
		t.Fatalf("target range = [%d,%d], want source-derived range", ln.TargetStartNS, ln.TargetEndNS)
	}
	ln.TargetStartNS, ln.TargetEndNS = 5_000_000_000, 7_000_000_000
	ln.Start, ln.End = 10, 12
	ln.EnsureTargetRange()
	if ln.TargetStartNS != 5_000_000_000 || ln.TargetEndNS != 7_000_000_000 {
		t.Fatalf("explicit target range was overwritten: [%d,%d]", ln.TargetStartNS, ln.TargetEndNS)
	}
}
