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
		{ID: 1, Status: TakeReady},
		{ID: 2, Status: TakePending},
	}}
	if got := p.Progress(); got != 0.5 {
		t.Fatalf("progress = %v, want 0.5", got)
	}
}
