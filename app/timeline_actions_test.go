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
	// 用户先把片段移到新位置，再重新生成。
	moveTimelineClip(&p, dubTrackID("s1"), takeClipID(1), 4_000_000_000)
	// 重新生成：换路径和时长，但不能覆盖用户调整的位置。
	p.Lines[0].TakePath = wav2
	p.Lines[0].TakeDuration = 2.0
	syncTakesToTimeline(&p)
	if len(p.Assets) != 1 || p.Assets[0].Path != wav2 {
		t.Fatalf("asset not updated: %+v", p.Assets)
	}
	if got := p.Timeline.Tracks[0].Clips[0].SourceOutNS; got != model.SecondsToNS(2.0) {
		t.Fatalf("clip not updated: %d", got)
	}
	if got := p.Timeline.Tracks[0].Clips[0].StartNS; got != model.SecondsToNS(4.0) {
		t.Fatalf("manual clip position was overwritten: %d", got)
	}
}


func TestMoveTimelineClipDoesNotChangeOriginalLineTime(t *testing.T) {
	p := project{
		Lines: []line{{ID: 7, Start: 1.25, End: 2.5}},
		Timeline: model.Timeline{Tracks: []model.Track{{ID: "track", Clips: []model.Clip{{ID: "clip", LineID: "7", StartNS: 1_000_000_000, SourceInNS: 0, SourceOutNS: 3_000_000_000}}}}},
	}
	if !moveTimelineClip(&p, "track", "clip", 2_000_000_000) { t.Fatal("expected clip to be moved") }
	if got := p.Timeline.Tracks[0].Clips[0].StartNS; got != 2_000_000_000 { t.Fatalf("clip start = %d", got) }
	if p.Lines[0].Start != 1.25 || p.Lines[0].End != 2.5 { t.Fatal("moving clip changed original line timing") }
}

func TestSetTimelineClipRange(t *testing.T) {
	p := project{Lines: []line{{ID: 7, Start: 1.25, End: 2.5}}, Timeline: model.Timeline{Tracks: []model.Track{{ID: "track", Clips: []model.Clip{{ID: "clip", LineID: "7", StartNS: 1_000_000_000, SourceInNS: 250_000_000, SourceOutNS: 3_250_000_000}}}}}}
	if !setTimelineClipRange(&p, "track", 7, 2_000_000_000, 4_000_000_000) { t.Fatal("expected clip range to be updated") }
	cl := p.Timeline.Tracks[0].Clips[0]
	if cl.StartNS != 2_000_000_000 || cl.DurationNS() != 2_000_000_000 { t.Fatalf("unexpected clip range: %+v", cl) }
	if p.Lines[0].Start != 1.25 || p.Lines[0].End != 2.5 { t.Fatal("editing clip changed original line timing") }
}

func TestTrimTimelineClip(t *testing.T) {
	p := project{Assets: []model.Asset{{ID: "asset", DurationNS: 5_000_000_000}}, Timeline: model.Timeline{Tracks: []model.Track{{ID: "track", Clips: []model.Clip{{ID: "clip", AssetID: "asset", StartNS: 1_000_000_000, SourceInNS: 0, SourceOutNS: 3_000_000_000}}}}}}
	if !trimTimelineClip(&p, "track", "clip", 500_000_000, true) { t.Fatal("expected left trim") }
	cl := p.Timeline.Tracks[0].Clips[0]
	if cl.StartNS != 1_500_000_000 || cl.SourceInNS != 500_000_000 || cl.EndNS() != 4_000_000_000 { t.Fatalf("unexpected trim result: %+v", cl) }
	if trimTimelineClip(&p, "track", "clip", 2_500_000_000, false) { t.Fatal("trim beyond source duration should fail") }
}


func TestSetSelectedAudioVersionEnablesOnlyOneDubTrack(t *testing.T) {
	p := project{
		AudioTracks: []model.AudioTrack{{ID: "legacy"}, {ID: "v1"}, {ID: "v2"}},
		Timeline: model.Timeline{Tracks: []model.Track{
			{ID: "track_legacy", Type: model.TrackAudio, Enabled: true},
			{ID: "track_version_v1", Type: model.TrackAudio, Enabled: true},
			{ID: "track_version_v2", Type: model.TrackAudio, Enabled: true},
			{ID: "track_dub_speaker", Type: model.TrackAudio, Enabled: false},
		}},
	}
	setSelectedAudioVersion(&p, "v2")
	for _, tr := range p.Timeline.Tracks {
		switch tr.ID {
		case "track_version_v2":
			if !tr.Enabled || tr.Muted { t.Fatalf("selected version should be active: %+v", tr) }
		case "track_legacy", "track_version_v1":
			if tr.Enabled || !tr.Muted { t.Fatalf("inactive version should be muted: %+v", tr) }
		case "track_dub_speaker":
			if tr.Enabled || tr.Muted { t.Fatalf("non-version track should remain unchanged: %+v", tr) }
		}
	}
	setSelectedAudioVersion(&p, audioTrackOriginal)
	for _, tr := range p.Timeline.Tracks {
		if audioVersionTrackID(&p, tr.ID) != "" && (tr.Enabled || !tr.Muted) { t.Fatalf("original audio selection should disable every dub version: %+v", tr) }
	}
}


func TestNormalizeAudioVersionTracksRepairsExistingMigrationState(t *testing.T) {
	p := project{
		AudioTracks: []model.AudioTrack{{ID: "legacy"}, {ID: "v1"}, {ID: "v2"}},
		Timeline: model.Timeline{Tracks: []model.Track{
			{ID: "track_dub_s1", Type: model.TrackAudio, Enabled: true},
			{ID: "track_legacy", Type: model.TrackAudio, Enabled: true},
			{ID: "track_version_v1", Type: model.TrackAudio, Enabled: true},
			{ID: "track_version_v2", Type: model.TrackAudio, Enabled: true},
		}},
	}
	if !normalizeAudioVersionTracks(&p) { t.Fatal("expected legacy project normalization") }
	if p.Timeline.Tracks[0].Enabled || !p.Timeline.Tracks[0].Muted { t.Fatalf("duplicate sentence work track remained active: %+v", p.Timeline.Tracks[0]) }
	if !p.Timeline.Tracks[1].Enabled || p.Timeline.Tracks[1].Muted { t.Fatalf("legacy selected version should remain active: %+v", p.Timeline.Tracks[1]) }
	if p.Timeline.Tracks[2].Enabled || !p.Timeline.Tracks[2].Muted || p.Timeline.Tracks[3].Enabled || !p.Timeline.Tracks[3].Muted { t.Fatalf("other versions should be disabled: %+v", p.Timeline.Tracks) }
	if normalizeAudioVersionTracks(&p) { t.Fatal("normalization should be idempotent") }
}

func TestClipRangeAndTrimRespectPlaybackRate(t *testing.T) {
	p := project{
		Assets: []model.Asset{{ID: "asset", DurationNS: 8_000_000_000}},
		Timeline: model.Timeline{DurationNS: 10_000_000_000, Tracks: []model.Track{{
			ID: "track", Clips: []model.Clip{{
				ID: "clip", LineID: "7", AssetID: "asset",
				StartNS: 1_000_000_000, SourceInNS: 500_000_000,
				SourceOutNS: 4_500_000_000, PlaybackRate: 2,
			}},
		}}},
	}
	if !setTimelineClipRange(&p, "track", 7, 2_000_000_000, 4_000_000_000) {
		t.Fatal("expected 2x clip range edit")
	}
	cl := p.Timeline.Tracks[0].Clips[0]
	if cl.SourceOutNS != 4_500_000_000 || cl.DurationNS() != 2_000_000_000 || cl.EndNS() != 4_000_000_000 {
		t.Fatalf("2x range edit used timeline duration as source duration: %+v", cl)
	}

	// 左侧向右裁 250ms：时间轴起点推进 250ms，素材入点推进 500ms。
	if !trimTimelineClip(&p, "track", "clip", 250_000_000, true) {
		t.Fatal("expected 2x left trim")
	}
	cl = p.Timeline.Tracks[0].Clips[0]
	if cl.StartNS != 2_250_000_000 || cl.SourceInNS != 1_000_000_000 || cl.EndNS() != 4_000_000_000 {
		t.Fatalf("unexpected 2x left trim: %+v", cl)
	}

	// 右侧延长 250ms：素材出点推进 500ms。
	if !trimTimelineClip(&p, "track", "clip", 250_000_000, false) {
		t.Fatal("expected 2x right trim")
	}
	cl = p.Timeline.Tracks[0].Clips[0]
	if cl.SourceOutNS != 5_000_000_000 || cl.EndNS() != 4_250_000_000 {
		t.Fatalf("unexpected 2x right trim: %+v", cl)
	}
}
