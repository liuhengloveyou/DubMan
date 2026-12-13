package store

import (
	"errors"
	"testing"
	"time"

	"DubMan/internal/model"
)

// fakeResolve 给测试素材一个固定时长：路径里带 "short" 的是 1.3 秒，
// "long" 是 4 秒，其余 2 秒。
func fakeResolve(path string) (int64, error) {
	switch {
	case contains(path, "missing"):
		return 0, errors.New("not found")
	case contains(path, "short"):
		return int64(1.3 * float64(time.Second)), nil
	case contains(path, "long"):
		return int64(4 * float64(time.Second)), nil
	default:
		return int64(2 * float64(time.Second)), nil
	}
}

func contains(s, sub string) bool {
	if len(sub) > len(s) {
		return false
	}
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestMigrateProjectCreatesAllTracks(t *testing.T) {
	p := model.Project{
		ID: "p1", Duration: 12.5, Video: "v.mp4", VideoPath: "/videos/v.mp4",
		Speakers: []model.Speaker{{ID: "s1", Name: "甲"}},
		Lines: []model.Line{
			{ID: 1, SpeakerID: "s1", Status: model.TakeReady, Start: 1.0, Takes: []model.Take{{ID: "take1", Path: "/takes/1-short.wav", Duration: 1.3, Status: model.TakeReady}}, ActiveTakeID: "take1"},
			{ID: 2, SpeakerID: "s1", Status: model.TakeReady, Start: 5.0, Takes: []model.Take{{ID: "take2", Path: "/takes/2-long.wav", Duration: 4, Status: model.TakeReady}}, ActiveTakeID: "take2"},
			{ID: 3, SpeakerID: "s1", Status: model.TakePending},
		},
		AudioTracks: []model.AudioTrack{{ID: "t1", Name: "整轨1", File: "/tracks/t1.wav"}},
	}
	changed, err := MigrateProject(&p, fakeResolve)
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("expected migration to happen")
	}

	// 视频轨 + 一个配音轨 + 一个整轨 = 3 条。
	if len(p.Timeline.Tracks) != 3 {
		t.Fatalf("tracks = %d, want 3: %+v", len(p.Timeline.Tracks), p.Timeline.Tracks)
	}
	if p.Timeline.DurationNS != model.SecondsToNS(12.5) {
		t.Fatalf("duration = %d", p.Timeline.DurationNS)
	}
	// 视频轨 clip 覆盖全时长。
	vt := p.Timeline.Tracks[0]
	if vt.Type != model.TrackVideo || len(vt.Clips) != 1 || vt.Clips[0].SourceOutNS != p.Timeline.DurationNS {
		t.Fatalf("video track wrong: %+v", vt)
	}
	// 配音轨只有两条 ready 台词，时长取真实文件时长而非 Start/End。
	dt := p.Timeline.Tracks[1]
	if len(dt.Clips) != 2 {
		t.Fatalf("dub clips = %d, want 2", len(dt.Clips))
	}
	if dt.Clips[0].LineID != "1" || dt.Clips[1].LineID != "2" {
		t.Fatalf("clips are not linked to dialogue lines: %+v", dt.Clips)
	}
	if dt.Enabled || !dt.Muted {
		t.Fatalf("sentence work track should be muted when a legacy full mix exists: %+v", dt)
	}
	legacy := p.Timeline.Tracks[2]
	if !legacy.Enabled || legacy.Muted {
		t.Fatalf("first legacy full mix should remain the active version: %+v", legacy)
	}
	if dt.Clips[0].SourceOutNS != model.SecondsToNS(1.3) {
		t.Fatalf("clip0 duration = %d, want 1.3s", dt.Clips[0].SourceOutNS)
	}
	if dt.Clips[1].SourceOutNS != model.SecondsToNS(4) {
		t.Fatalf("clip1 duration = %d, want 4s", dt.Clips[1].SourceOutNS)
	}
	// 每条 ready 台词都有对应素材。
	if len(p.Assets) != 4 { // video + 2 takes + 1 整轨
		t.Fatalf("assets = %d, want 4: %+v", len(p.Assets), p.Assets)
	}
}

func TestMigrateIsIdempotent(t *testing.T) {
	p := model.Project{VideoPath: "/v.mp4", Duration: 5}
	changed, err := MigrateProject(&p, fakeResolve)
	if err != nil || !changed {
		t.Fatalf("first migration: changed=%v err=%v", changed, err)
	}
	before := len(p.Timeline.Tracks)
	changed, err = MigrateProject(&p, fakeResolve)
	if err != nil || changed {
		t.Fatalf("second migration should be no-op: changed=%v err=%v", changed, err)
	}
	if len(p.Timeline.Tracks) != before {
		t.Fatal("timeline changed on second migration")
	}
}

func TestMigrateFallsBackOnMissingAsset(t *testing.T) {
	p := model.Project{
		Duration: 10,
		Lines: []model.Line{{
			ID: 9, Status: model.TakeReady, Takes: []model.Take{{ID: "missing", Path: "/takes/missing.wav", Duration: 2.7, Status: model.TakeReady}}, ActiveTakeID: "missing",
		}},
	}
	if _, err := MigrateProject(&p, fakeResolve); err != nil {
		t.Fatal(err)
	}
	dt := p.Timeline.Tracks[0]
	if dt.Clips[0].SourceOutNS != model.SecondsToNS(2.7) {
		t.Fatalf("fallback duration = %d, want 2.7s", dt.Clips[0].SourceOutNS)
	}
}

func TestMigrateAll(t *testing.T) {
	projects := []model.Project{
		{ID: "a", Duration: 5, VideoPath: "/a.mp4"},
		{ID: "b", Duration: 8, VideoPath: "/b.mp4"},
	}
	n, err := MigrateAll(projects, fakeResolve)
	// MigrateAll 接收的是切片副本，元素是指针语义生效，这里验证返回值即可。
	if err != nil || n != 2 {
		t.Fatalf("MigrateAll n=%d err=%v", n, err)
	}
}

func TestMigratedTimelineSurvivesStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	p := model.Project{
		ID: "p1", Name: "旧项目", Duration: 8, Video: "v.mp4", VideoPath: "/videos/v.mp4",
		Lines:       []model.Line{{ID: 1, Status: model.TakeReady, Start: 1, Takes: []model.Take{{ID: "take1", Path: "/takes/1.wav", Duration: 2, Status: model.TakeReady}}, ActiveTakeID: "take1"}},
		AudioTracks: []model.AudioTrack{{ID: "t1", Name: "整轨", File: "/tracks/t1.wav"}},
	}
	if _, err := MigrateProject(&p, fakeResolve); err != nil {
		t.Fatal(err)
	}
	if err := s.Save([]model.Project{p}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	projects, _, err := reopened.Load()
	if err != nil {
		t.Fatal(err)
	}
	got := projects[0]
	if len(got.Timeline.Tracks) != len(p.Timeline.Tracks) {
		t.Fatalf("tracks %d != %d", len(got.Timeline.Tracks), len(p.Timeline.Tracks))
	}
	if len(got.Assets) != len(p.Assets) {
		t.Fatalf("assets %d != %d", len(got.Assets), len(p.Assets))
	}
	if got.Timeline.Version != p.Timeline.Version {
		t.Fatalf("version %d != %d", got.Timeline.Version, p.Timeline.Version)
	}
	// 重新打开不再迁移（幂等）。
	changed, err := MigrateProject(&got, fakeResolve)
	if err != nil || changed {
		t.Fatalf("reopen triggered re-migration: changed=%v err=%v", changed, err)
	}
}

// 版本记录存在、时间轴却缺轨道时必须补建：否则该版本在界面上点不动，
// 预览也会因为没有任何启用音频而重建失败。
func TestEnsureAudioTrackTracksRepairsMissingTrack(t *testing.T) {
	p := model.Project{
		ID: "p1", Duration: 10,
		AudioTracks: []model.AudioTrack{
			{ID: "t1", Name: "说话人1-[大气女声]-1", File: "/tracks/short.wav"},
		},
		Timeline: model.Timeline{
			DurationNS: model.SecondsToNS(10), Version: 7,
			Tracks: []model.Track{
				{ID: "track_video", Type: model.TrackVideo, Enabled: true},
				{ID: "track_dub_s1", Type: model.TrackAudio, Enabled: false, Muted: true},
			},
		},
	}
	if !EnsureAudioTrackTracks(&p) {
		t.Fatal("缺少版本轨道时应发生补建")
	}
	var repaired *model.Track
	for i := range p.Timeline.Tracks {
		if p.Timeline.Tracks[i].ID == "track_t1" {
			repaired = &p.Timeline.Tracks[i]
		}
	}
	if repaired == nil {
		t.Fatalf("没有补建 track_t1：%+v", p.Timeline.Tracks)
	}
	if !repaired.Enabled || repaired.Muted {
		t.Fatalf("唯一版本应默认启用：%+v", repaired)
	}
	if len(repaired.Clips) != 1 || repaired.Clips[0].AssetID != "track_asset_t1" {
		t.Fatalf("补建轨道片段错误：%+v", repaired.Clips)
	}
	if p.Timeline.Version <= 7 {
		t.Fatalf("补建必须递增时间轴版本，实际 %d", p.Timeline.Version)
	}
	// 幂等：已有轨道时不再改动。
	if EnsureAudioTrackTracks(&p) {
		t.Fatal("已有轨道时不应再次补建")
	}
}

// 新式版本轨（track_version_<id>）已经存在时同样不补建。
func TestEnsureAudioTrackTracksKeepsExistingVersionTrack(t *testing.T) {
	p := model.Project{
		ID: "p1", Duration: 10,
		AudioTracks: []model.AudioTrack{{ID: "t1", Name: "v1", File: "/tracks/a.wav"}},
		Timeline: model.Timeline{
			DurationNS: model.SecondsToNS(10), Version: 3,
			Tracks: []model.Track{{ID: "track_version_t1", Type: model.TrackAudio, Enabled: true}},
		},
	}
	if EnsureAudioTrackTracks(&p) {
		t.Fatal("已有 track_version_t1 时不应补建")
	}
	if len(p.Timeline.Tracks) != 1 {
		t.Fatalf("轨道数被改动：%+v", p.Timeline.Tracks)
	}
}
