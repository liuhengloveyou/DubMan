package app

import (
	"os"
	"path/filepath"
	"testing"

	"DubMan/internal/model"
)

// 写一个最小的合法 WAV：44 字节头 + 一些数据，采样率 24000。
func testWAV(t *testing.T, dir, name string, seconds float64) string {
	t.Helper()
	path := filepath.Join(dir, name)
	rate := 24000
	frames := int(float64(rate) * seconds)
	dataLen := frames * 2
	header := make([]byte, 44)
	copy(header[:4], "RIFF")
	le32(header[4:8], uint32(dataLen+36))
	copy(header[8:12], "WAVE")
	copy(header[12:16], "fmt ")
	le32(header[16:20], 16)
	le16(header[20:22], 1)
	le16(header[22:24], 1)
	le32(header[24:28], uint32(rate))
	le32(header[28:32], uint32(rate*2))
	le16(header[32:34], 2)
	le16(header[34:36], 16)
	copy(header[36:40], "data")
	le32(header[40:44], uint32(dataLen))
	data := append(header, make([]byte, dataLen)...)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func le16(b []byte, v uint16) {
	b[0], b[1] = byte(v), byte(v>>8)
}
func le32(b []byte, v uint32) {
	b[0], b[1], b[2], b[3] = byte(v), byte(v>>8), byte(v>>16), byte(v>>24)
}

func TestSyncTakesCreatesAssetsAndClips(t *testing.T) {
	dir := t.TempDir()
	wav := testWAV(t, dir, "take.wav", 2.5)
	p := project{
		Duration: 10,
		Lines: []line{{
			ID: 1, SpeakerID: "s1", Status: takeReady,
			TakePath: wav, TakeDuration: 2.5, Start: 3.0, End: 6.0,
		}},
	}
	overlaps := syncTakesToTimeline(&p)
	if overlaps != 0 {
		t.Fatalf("overlaps = %d, want 0 (audio fits in slot)", overlaps)
	}
	if len(p.Assets) != 1 || p.Assets[0].ID != takeAssetID(1) {
		t.Fatalf("assets = %+v", p.Assets)
	}
	if p.Assets[0].Audio == nil || p.Assets[0].Audio.SampleRate != 24000 {
		t.Fatalf("audio format = %+v", p.Assets[0].Audio)
	}
	if len(p.Timeline.Tracks) != 1 {
		t.Fatalf("tracks = %d, want 1", len(p.Timeline.Tracks))
	}
	tr := p.Timeline.Tracks[0]
	if tr.ID != dubTrackID("s1") || len(tr.Clips) != 1 {
		t.Fatalf("track = %+v", tr)
	}
	clip := tr.Clips[0]
	// 保留真实音频时长（2.5s），不截断到台词槽位（2s）。
	if clip.SourceOutNS != model.SecondsToNS(2.5) {
		t.Fatalf("clip duration = %d, want 2.5s", clip.SourceOutNS)
	}
	if clip.StartNS != model.SecondsToNS(3.0) {
		t.Fatalf("clip start = %d", clip.StartNS)
	}
}

func TestSyncTakesDetectsOverlap(t *testing.T) {
	dir := t.TempDir()
	wav := testWAV(t, dir, "take.wav", 3.0) // 音频 3 秒，但台词槽位只有 1 秒
	p := project{
		Duration: 10,
		Lines: []line{{
			ID: 1, SpeakerID: "s1", Status: takeReady,
			TakePath: wav, TakeDuration: 3.0, Start: 2.0, End: 3.0,
		}},
	}
	if overlaps := syncTakesToTimeline(&p); overlaps != 1 {
		t.Fatalf("overlaps = %d, want 1", overlaps)
	}
	// 关键：即使重叠，时长仍是真实值，不截断。
	if got := p.Timeline.Tracks[0].Clips[0].SourceOutNS; got != model.SecondsToNS(3.0) {
		t.Fatalf("clip was truncated to %d", got)
	}
}

func TestSyncTakesIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	wav := testWAV(t, dir, "take.wav", 1.0)
	makeProject := func() project {
		return project{Duration: 10, Lines: []line{{
			ID: 1, SpeakerID: "s1", Status: takeReady,
			TakePath: wav, TakeDuration: 1.0, Start: 1.0, End: 2.0,
		}}}
	}
	p := makeProject()
	syncTakesToTimeline(&p)
	assets1, clips1 := len(p.Assets), len(p.Timeline.Tracks[0].Clips)
	syncTakesToTimeline(&p)
	if len(p.Assets) != assets1 || len(p.Timeline.Tracks[0].Clips) != clips1 {
		t.Fatalf("not idempotent: assets %d->%d clips %d->%d",
			assets1, len(p.Assets), clips1, len(p.Timeline.Tracks[0].Clips))
	}
}

func TestSyncTakesUpdatesOnRegenerate(t *testing.T) {
	dir := t.TempDir()
	wav1 := testWAV(t, dir, "take1.wav", 1.0)
	wav2 := testWAV(t, dir, "take2.wav", 2.0)
	p := project{Duration: 10, Lines: []line{{
		ID: 1, SpeakerID: "s1", Status: takeReady,
		TakePath: wav1, TakeDuration: 1.0, Start: 1.0, End: 2.0,
	}}}
	syncTakesToTimeline(&p)
	// 重新生成：换路径和时长。
	p.Lines[0].TakePath = wav2
	p.Lines[0].TakeDuration = 2.0
	syncTakesToTimeline(&p)
	if len(p.Assets) != 1 || p.Assets[0].Path != wav2 {
		t.Fatalf("asset not updated: %+v", p.Assets)
	}
	if got := p.Timeline.Tracks[0].Clips[0].SourceOutNS; got != model.SecondsToNS(2.0) {
		t.Fatalf("clip not updated: %d", got)
	}
}
