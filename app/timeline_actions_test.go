package app

import (
	"DubMan/internal/media"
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
			Takes: []model.Take{{ID: "take-1", Path: wav, Duration: 2.5, Status: model.TakeReady}}, ActiveTakeID: "take-1", Start: 3.0, End: 6.0,
		}},
	}
	overlaps := syncTakesToTimeline(&p, nil, nil)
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
			Takes: []model.Take{{ID: "take-1", Path: wav, Duration: 3.0, Status: model.TakeReady}}, ActiveTakeID: "take-1", Start: 2.0, End: 3.0,
		}},
	}
	if overlaps := syncTakesToTimeline(&p, nil, nil); overlaps != 1 {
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
			Takes: []model.Take{{ID: "take-1", Path: wav, Duration: 1.0, Status: model.TakeReady}}, ActiveTakeID: "take-1", Start: 1.0, End: 2.0,
		}}}
	}
	p := makeProject()
	syncTakesToTimeline(&p, nil, nil)
	assets1, clips1 := len(p.Assets), len(p.Timeline.Tracks[0].Clips)
	syncTakesToTimeline(&p, nil, nil)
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
		Takes: []model.Take{{ID: "take-1", Path: wav1, Duration: 1.0, Status: model.TakeReady}}, ActiveTakeID: "take-1", Start: 1.0, End: 2.0,
	}}}
	syncTakesToTimeline(&p, nil, nil)
	// 用户先把片段移到新位置，再重新生成。
	moveTimelineClip(&p, dubTrackID("s1"), takeClipID(1), 4_000_000_000)
	// 重新生成：追加新 Take，但不能覆盖用户调整的位置。
	p.Lines[0].Takes = append(p.Lines[0].Takes, model.Take{ID: "take-2", Path: wav2, Duration: 2.0, Status: model.TakeReady})
	p.Lines[0].ActiveTakeID = "take-2"
	syncTakesToTimeline(&p, nil, nil)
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
		Lines:    []line{{ID: 7, Start: 1.25, End: 2.5}},
		Timeline: model.Timeline{Tracks: []model.Track{{ID: "track", Clips: []model.Clip{{ID: "clip", LineID: "7", StartNS: 1_000_000_000, SourceInNS: 0, SourceOutNS: 3_000_000_000}}}}},
	}
	if !moveTimelineClip(&p, "track", "clip", 2_000_000_000) {
		t.Fatal("expected clip to be moved")
	}
	if got := p.Timeline.Tracks[0].Clips[0].StartNS; got != 2_000_000_000 {
		t.Fatalf("clip start = %d", got)
	}
	if p.Lines[0].Start != 1.25 || p.Lines[0].End != 2.5 {
		t.Fatal("moving clip changed original line timing")
	}
}

// 方案 §5.9：片段允许移动/裁剪到视频画面时长之外，编辑层不得钳制到
// Timeline.DurationNS；混音输出按内容结束时间覆盖越界部分。
func TestTimelineClipEditsMayExceedVideoDuration(t *testing.T) {
	videoDur := int64(10_000_000_000)
	assetDur := int64(5_000_000_000)
	newProject := func() project {
		return project{
			Assets:   []model.Asset{{ID: "asset", DurationNS: assetDur}},
			Timeline: model.Timeline{DurationNS: videoDur, Tracks: []model.Track{{ID: "track", Type: model.TrackAudio, Enabled: true, Clips: []model.Clip{{ID: "clip", AssetID: "asset", LineID: "0", StartNS: 1_000_000_000, SourceInNS: 0, SourceOutNS: 2_000_000_000, Enabled: true}}}}},
		}
	}
	// 移动到视频末尾之外（起点 9.5s，结束 11.5s）。
	p := newProject()
	if !moveTimelineClip(&p, "track", "clip", 9_500_000_000) {
		t.Fatal("moving clip beyond video end should succeed")
	}
	if got := p.Timeline.Tracks[0].Clips[0].StartNS; got != 9_500_000_000 {
		t.Fatalf("clip start clamped to video end: %d", got)
	}
	if end := p.Timeline.ContentEndNS(); end != 11_500_000_000 {
		t.Fatalf("content end = %d, want 11.5s", end)
	}
	// 右侧裁剪越过视频末尾。
	p = newProject()
	if !trimTimelineClip(&p, "track", "clip", 2_500_000_000, false) {
		t.Fatal("right trim beyond video end should succeed")
	}
	if cl := p.Timeline.Tracks[0].Clips[0]; cl.SourceOutNS != 4_500_000_000 {
		t.Fatalf("right trim rejected beyond video end: %+v", cl)
	}
	// 绝对范围设置越过视频末尾。
	p = newProject()
	if !setTimelineClipRange(&p, "track", 0, 9_000_000_000, 10_500_000_000) {
		t.Fatal("range edit beyond video end should succeed")
	}
	// 素材侧边界仍是硬限制：出点不能超过素材真实时长（5s）。
	p = newProject()
	if setTimelineClipRange(&p, "track", 0, 9_000_000_000, 15_000_000_000) {
		t.Fatal("range edit beyond asset duration should fail")
	}
}

func TestSetTimelineClipRange(t *testing.T) {
	p := project{Lines: []line{{ID: 7, Start: 1.25, End: 2.5}}, Timeline: model.Timeline{Tracks: []model.Track{{ID: "track", Clips: []model.Clip{{ID: "clip", LineID: "7", StartNS: 1_000_000_000, SourceInNS: 250_000_000, SourceOutNS: 3_250_000_000}}}}}}
	if !setTimelineClipRange(&p, "track", 7, 2_000_000_000, 4_000_000_000) {
		t.Fatal("expected clip range to be updated")
	}
	cl := p.Timeline.Tracks[0].Clips[0]
	if cl.StartNS != 2_000_000_000 || cl.DurationNS() != 2_000_000_000 {
		t.Fatalf("unexpected clip range: %+v", cl)
	}
	if p.Lines[0].Start != 1.25 || p.Lines[0].End != 2.5 {
		t.Fatal("editing clip changed original line timing")
	}
}

func TestTrimTimelineClip(t *testing.T) {
	p := project{Assets: []model.Asset{{ID: "asset", DurationNS: 5_000_000_000}}, Timeline: model.Timeline{Tracks: []model.Track{{ID: "track", Clips: []model.Clip{{ID: "clip", AssetID: "asset", StartNS: 1_000_000_000, SourceInNS: 0, SourceOutNS: 3_000_000_000}}}}}}
	if !trimTimelineClip(&p, "track", "clip", 500_000_000, true) {
		t.Fatal("expected left trim")
	}
	cl := p.Timeline.Tracks[0].Clips[0]
	if cl.StartNS != 1_500_000_000 || cl.SourceInNS != 500_000_000 || cl.EndNS() != 4_000_000_000 {
		t.Fatalf("unexpected trim result: %+v", cl)
	}
	if trimTimelineClip(&p, "track", "clip", 2_500_000_000, false) {
		t.Fatal("trim beyond source duration should fail")
	}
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
			if !tr.Enabled || tr.Muted {
				t.Fatalf("selected version should be active: %+v", tr)
			}
		case "track_legacy", "track_version_v1":
			if tr.Enabled || !tr.Muted {
				t.Fatalf("inactive version should be muted: %+v", tr)
			}
		case "track_dub_speaker":
			// 每条音频轨都是互斥的播放选项，未选中的也要禁用并静音。
			if tr.Enabled || !tr.Muted {
				t.Fatalf("unselected audio track should be muted: %+v", tr)
			}
		}
	}
	// 普通音频轨（逐句工作轨、BGM 等）可以直接以轨道 ID 选中播放。
	setSelectedAudioVersion(&p, "track_dub_speaker")
	for _, tr := range p.Timeline.Tracks {
		active := tr.ID == "track_dub_speaker"
		if tr.Enabled != active || tr.Muted == active {
			t.Fatalf("selecting plain audio track %s: %+v", tr.ID, tr)
		}
	}
	if got := selectionTrackID(&p, "track_dub_speaker"); got != "track_dub_speaker" {
		t.Fatalf("selectionTrackID = %q, want track ID", got)
	}
	if got := playbackTrackKey(&p, "track_version_v2"); got != "v2" {
		t.Fatalf("playbackTrackKey = %q, want version ID", got)
	}
	setSelectedAudioVersion(&p, audioTrackOriginal)
	for _, tr := range p.Timeline.Tracks {
		if audioVersionTrackID(&p, tr.ID) != "" && (tr.Enabled || !tr.Muted) {
			t.Fatalf("original audio selection should disable every dub version: %+v", tr)
		}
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
	if !normalizeAudioVersionTracks(&p) {
		t.Fatal("expected legacy project normalization")
	}
	if p.Timeline.Tracks[0].Enabled || !p.Timeline.Tracks[0].Muted {
		t.Fatalf("duplicate sentence work track remained active: %+v", p.Timeline.Tracks[0])
	}
	if !p.Timeline.Tracks[1].Enabled || p.Timeline.Tracks[1].Muted {
		t.Fatalf("legacy selected version should remain active: %+v", p.Timeline.Tracks[1])
	}
	if p.Timeline.Tracks[2].Enabled || !p.Timeline.Tracks[2].Muted || p.Timeline.Tracks[3].Enabled || !p.Timeline.Tracks[3].Muted {
		t.Fatalf("other versions should be disabled: %+v", p.Timeline.Tracks)
	}
	if normalizeAudioVersionTracks(&p) {
		t.Fatal("normalization should be idempotent")
	}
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

func alignTestAligner() *takeAligner {
	al := newTakeAligner()
	al.bind(func() bool { return true }, func() string { return "test-model" })
	return al
}

// 方案 §7.4：L1 命中（2.2s 音频 / 2.0s 台词槽，rate ≈ 1.1）。
func TestSyncTakesAppliesL1Rate(t *testing.T) {
	dir := t.TempDir()
	wav := testWAV(t, dir, "take.wav", 2.2)
	p := project{Duration: 10, Lines: []line{{
		ID: 1, SpeakerID: "s1", Status: takeReady,
		Takes: []model.Take{{ID: "take-1", Path: wav, Duration: 2.2, Status: model.TakeReady}}, ActiveTakeID: "take-1", Start: 1.0, End: 3.0,
	}}}
	syncTakesToTimeline(&p, alignTestAligner(), media.New())
	clip := p.Timeline.Tracks[0].Clips[0]
	if clip.AlignLevel != "L1" {
		t.Fatalf("level = %q, want L1", clip.AlignLevel)
	}
	if clip.PlaybackRate < 1.099 || clip.PlaybackRate > 1.101 {
		t.Fatalf("rate = %v, want ≈1.1", clip.PlaybackRate)
	}
	if clip.OverflowNS != 0 {
		t.Fatalf("overflow = %d, want 0", clip.OverflowNS)
	}
	if clip.SourceOutNS != model.SecondsToNS(2.2) {
		t.Fatalf("source out = %d, want 完整素材", clip.SourceOutNS)
	}
	rec, ok := p.AlignmentFor(1)
	if !ok || rec.Level != "L1" || rec.SourceDurationNS != model.SecondsToNS(2.2) {
		t.Fatalf("alignment record = %+v ok=%v", rec, ok)
	}
}

// 强制适配（L2F）：3s 音频 / 1s 台词槽 = 3x 超过硬上限 2.0 → L3。
func TestSyncTakesAppliesL3Overflow(t *testing.T) {
	dir := t.TempDir()
	wav := testWAV(t, dir, "take.wav", 3.0) // 台词槽只有 1s：3x 超过硬上限
	p := project{Duration: 2, Lines: []line{{
		ID: 1, SpeakerID: "s1", Status: takeReady,
		Takes: []model.Take{{ID: "take-1", Path: wav, Duration: 3.0, Status: model.TakeReady}}, ActiveTakeID: "take-1", Start: 1.0, End: 2.0,
	}}}
	syncTakesToTimeline(&p, alignTestAligner(), media.New())
	clip := p.Timeline.Tracks[0].Clips[0]
	if clip.AlignLevel != "L3" {
		t.Fatalf("level = %q, want L3", clip.AlignLevel)
	}
	if clip.PlaybackRate != 1 {
		t.Fatalf("L3 必须回到原速，rate = %v", clip.PlaybackRate)
	}
	if clip.OverflowNS != model.SecondsToNS(2.0) {
		t.Fatalf("overflow = %d, want 2.0s", clip.OverflowNS)
	}
	// 不截断：素材范围仍是完整音频。
	if clip.SourceInNS != 0 || clip.SourceOutNS != model.SecondsToNS(3.0) {
		t.Fatalf("L3 被截断了：[%d, %d]", clip.SourceInNS, clip.SourceOutNS)
	}
}

// 强制适配（L2F）：2s 音频 / 1s 台词槽，2x 在硬上限内。
// 靠保音高变速收进台词区间，不借用句间停顿把片段放长。
func TestSyncTakesAppliesL2ForcedFit(t *testing.T) {
	dir := t.TempDir()
	wav := testWAV(t, dir, "take.wav", 2.0)
	p := project{Duration: 10, Lines: []line{{
		ID: 1, SpeakerID: "s1", Status: takeReady,
		Takes: []model.Take{{ID: "take-1", Path: wav, Duration: 2.0, Status: model.TakeReady}}, ActiveTakeID: "take-1", Start: 1.0, End: 2.0,
	}}}
	syncTakesToTimeline(&p, alignTestAligner(), media.New())
	clip := p.Timeline.Tracks[0].Clips[0]
	if clip.AlignLevel != "L2F" {
		t.Fatalf("level = %q, want L2F", clip.AlignLevel)
	}
	// 全静音 WAV 会裁掉首尾各 150ms 静音，剩余 1.7s 语音以 1.7x 压进 1s。
	if clip.PlaybackRate < 1.699 || clip.PlaybackRate > 1.701 {
		t.Fatalf("rate = %v, want ≈1.7", clip.PlaybackRate)
	}
	if clip.StartNS != model.SecondsToNS(1.0) {
		t.Fatalf("start = %d, want 台词起点 1s", clip.StartNS)
	}
	if got, want := clip.EndNS(), model.SecondsToNS(2.0); got < want-1_000_000 || got > want+1_000_000 {
		t.Fatalf("clip end = %d, want 台词区间结束 %d（句间停顿不被占用）", got, want)
	}
	if clip.OverflowNS != 0 {
		t.Fatalf("overflow = %d, want 0", clip.OverflowNS)
	}
	// 全静音 WAV 会裁掉首尾各 150ms 静音（安全上限），语音完整。
	if clip.SourceInNS != model.SecondsToNS(0.15) || clip.SourceOutNS != model.SecondsToNS(1.85) {
		t.Fatalf("素材范围 = [%d, %d], want [0.15s, 1.85s]", clip.SourceInNS, clip.SourceOutNS)
	}
}

// 旧版本轨自愈：对齐算法升级后，打开项目时把版本轨上遗留的 L3 重叠片段
// 按当前算法重排，不再互相压住。
func TestHealStaleVersionClipsRealignsL3Snapshots(t *testing.T) {
	dir := t.TempDir()
	wav := testWAV(t, dir, "take.wav", 2.0)
	al := newTakeAligner()
	al.bind(func() bool { return true }, func() string { return "test-model" })
	// 一句 2s 配音放在 1s 台词槽：当前算法会以 1.7x 压进台词区间。
	p := project{
		ID: "p1", Duration: 30,
		Assets: []model.Asset{{ID: "asset_v1_1", Type: model.AssetAudio, Path: wav, DurationNS: model.SecondsToNS(2.0)}},
		Timeline: model.Timeline{DurationNS: model.SecondsToNS(30), Version: 1, Tracks: []model.Track{
			{ID: "track_version_v1", Name: "配音版本-1", Type: model.TrackAudio, Enabled: true, Volume: 1, Clips: []model.Clip{
				// 旧快照：原速完整 2s 全放进去且标记 L3 溢出（算法升级前的结果）。
				{ID: "clip_v1_1", AssetID: "asset_v1_1", LineID: "1", StartNS: model.SecondsToNS(1),
					SourceInNS: 0, SourceOutNS: model.SecondsToNS(2.0), Volume: 1, Enabled: true,
					AlignLevel: model.AlignL3, OverflowNS: model.SecondsToNS(1.0)},
			}},
		}},
		Lines: []line{{ID: 1, SpeakerID: "s1", Status: takeReady, Start: 1.0, End: 2.0,
			Takes: []model.Take{{ID: "take-1", Path: wav, Duration: 2.0, Status: model.TakeReady}}, ActiveTakeID: "take-1"}},
	}
	healed := healStaleVersionClips(&p, al, nil)
	if len(healed) != 1 || healed[0] != "track_version_v1" {
		t.Fatalf("healed = %v, want [track_version_v1]", healed)
	}
	clip := p.Timeline.Tracks[0].Clips[0]
	if clip.AlignLevel == model.AlignL3 || clip.OverflowNS > 0 {
		t.Fatalf("片段未被治愈：%+v", clip)
	}
	if clip.StartNS != model.SecondsToNS(1.0) {
		t.Fatalf("语音起点应保持对齐台词起点：start=%d", clip.StartNS)
	}
	// 正常片段（L1、无溢出）不能被动到。
	p.Timeline.Tracks[0].Clips = append(p.Timeline.Tracks[0].Clips, model.Clip{
		ID: "clip_v1_2", AssetID: "asset_v1_1", LineID: "2", StartNS: model.SecondsToNS(10),
		SourceInNS: 0, SourceOutNS: model.SecondsToNS(1.0), Volume: 1, Enabled: true, AlignLevel: model.AlignL1,
	})
	p.Lines = append(p.Lines, line{ID: 2, SpeakerID: "s1", Status: takeReady, Start: 10.0, End: 11.0,
		Takes: []model.Take{{ID: "take-2", Path: wav, Duration: 1.0, Status: model.TakeReady}}, ActiveTakeID: "take-2"})
	before := p.Timeline.Tracks[0].Clips[1]
	healed = healStaleVersionClips(&p, al, nil)
	if len(healed) != 0 {
		t.Fatalf("正常片段不应被重排：healed=%v", healed)
	}
	if p.Timeline.Tracks[0].Clips[1] != before {
		t.Fatal("正常片段被修改")
	}
}

// 只要项目里还留有旧算法的对齐记录，版本轨就要整体按当前算法重排一次，
// 即使片段外观已经收在台词区间内——混音结果可能仍来自旧算法。
func TestHealMigratesVersionClipsWhenRecordsAreLegacy(t *testing.T) {
	dir := t.TempDir()
	wav := testWAV(t, dir, "take.wav", 2.0)
	al := newTakeAligner()
	al.bind(func() bool { return true }, func() string { return "test-model" })
	p := project{
		ID: "p1", Duration: 30,
		Assets: []model.Asset{{ID: "asset_v1_1", Type: model.AssetAudio, Path: wav, DurationNS: model.SecondsToNS(2.0)}},
		Timeline: model.Timeline{DurationNS: model.SecondsToNS(30), Version: 1, Tracks: []model.Track{
			{ID: "track_version_v1", Name: "配音版本-1", Type: model.TrackAudio, Enabled: true, Volume: 1, Clips: []model.Clip{
				// 外观上已收在台词区间 [1s, 2s] 内，但记录来自旧算法（Schema 3）。
				{ID: "clip_v1_1", AssetID: "asset_v1_1", LineID: "1", StartNS: model.SecondsToNS(1),
					SourceInNS: 0, SourceOutNS: model.SecondsToNS(2.0), PlaybackRate: 2, Volume: 1, Enabled: true,
					AlignLevel: model.AlignL2F},
			}},
		}},
		Lines: []line{{ID: 1, SpeakerID: "s1", Status: takeReady, Start: 1.0, End: 2.0,
			Takes: []model.Take{{ID: "take-1", Path: wav, Duration: 2.0, Status: model.TakeReady}}, ActiveTakeID: "take-1"}},
		Alignments: []model.AlignmentRecord{{
			LineID: 1, AssetID: "asset_v1_1", Schema: model.AlignmentSchema - 1,
			TargetStartNS: model.SecondsToNS(1), TargetEndNS: model.SecondsToNS(2),
			SourceDurationNS: model.SecondsToNS(2.0), ResultStartNS: model.SecondsToNS(1),
			ResultDurationNS: model.SecondsToNS(1.0), Level: model.AlignL2F, Rate: 2,
		}},
	}
	healed := healStaleVersionClips(&p, al, nil)
	if len(healed) != 1 || healed[0] != "track_version_v1" {
		t.Fatalf("healed = %v, want [track_version_v1]", healed)
	}
	clip := p.Timeline.Tracks[0].Clips[0]
	// 没有提供解码服务时不做静音裁剪：2s 素材以 2x 收进 1s 台词区间。
	if clip.PlaybackRate != 2 {
		t.Fatalf("rate = %v, want 2（按当前算法重排）", clip.PlaybackRate)
	}
	if got, want := clip.EndNS(), model.SecondsToNS(2); got < want-1_000_000 || got > want+1_000_000 {
		t.Fatalf("clip end = %d, want %d", got, want)
	}
	record, ok := p.AlignmentFor(1)
	if !ok || record.Schema != model.AlignmentSchema {
		t.Fatalf("对齐记录未升级：%+v ok=%v", record, ok)
	}
	// 迁移完成后再次打开项目不应重复重建。
	if healed := healStaleVersionClips(&p, al, nil); len(healed) != 0 {
		t.Fatalf("迁移完成后不应再次重建：%v", healed)
	}
}

// 方案 §4.1：TTS take 素材必须登记派生链（模型 + 输入签名）。
func TestSyncTakesRecordsDerivation(t *testing.T) {
	dir := t.TempDir()
	wav := testWAV(t, dir, "take.wav", 1.0)
	p := project{Duration: 10, Lines: []line{{
		ID: 1, SpeakerID: "s1", Status: takeReady, Start: 1.0, End: 2.0,
		Takes: []model.Take{{ID: "take-1", Path: wav, Duration: 1.0, Signature: "sig-abc", ModelID: "test-model", Status: model.TakeReady}}, ActiveTakeID: "take-1",
	}}}
	syncTakesToTimeline(&p, alignTestAligner(), media.New())
	d := p.Assets[0].DerivedFrom
	if d == nil {
		t.Fatal("take asset missing derivation")
	}
	if d.Model != "test-model" || d.Params != "sig-abc" {
		t.Fatalf("derivation = %+v", d)
	}
	if d.SourceAssetID != "" {
		t.Fatalf("文本合成的 take 不应有源素材: %q", d.SourceAssetID)
	}
}

// 对齐关闭（保持原始韵律）：不加速、不裁剪，但如实标记越界。
func TestSyncTakesRespectsDisabledAlignment(t *testing.T) {
	dir := t.TempDir()
	wav := testWAV(t, dir, "take.wav", 2.5)
	p := project{Duration: 10, Lines: []line{{
		ID: 1, SpeakerID: "s1", Status: takeReady,
		Takes: []model.Take{{ID: "take-1", Path: wav, Duration: 2.5, Status: model.TakeReady}}, ActiveTakeID: "take-1", Start: 1.0, End: 2.0,
	}}}
	al := newTakeAligner()
	al.bind(func() bool { return false }, func() string { return "test-model" })
	syncTakesToTimeline(&p, al, media.New())
	clip := p.Timeline.Tracks[0].Clips[0]
	if clip.PlaybackRate != 1 || clip.SourceOutNS != model.SecondsToNS(2.5) {
		t.Fatalf("关闭对齐后音频被改动：rate=%v out=%d", clip.PlaybackRate, clip.SourceOutNS)
	}
	if clip.AlignLevel != "L3" || clip.OverflowNS != model.SecondsToNS(1.5) {
		t.Fatalf("关闭对齐仍应标记越界：level=%q overflow=%d", clip.AlignLevel, clip.OverflowNS)
	}
}
