package timeline

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"DubMan/internal/playback/mixer"
	"DubMan/internal/model"
)

type fakeMixer struct {
	gotConfig mixer.Config
	called    int
	err       error
}

func (f *fakeMixer) Render(ctx context.Context, cfg mixer.Config, output string, progress func(float64)) error {
	f.called++
	f.gotConfig = cfg
	if f.err != nil {
		return f.err
	}
	return os.WriteFile(output, []byte("wav"), 0o600)
}

func sampleTimeline() (model.Timeline, []model.Asset) {
	tl := model.Timeline{DurationNS: 10_000_000_000, Version: 2, Tracks: []model.Track{
		{ID: "v", Type: model.TrackVideo, Enabled: true, Clips: []model.Clip{{AssetID: "vid", StartNS: 0, SourceOutNS: 10_000_000_000}}},
		{ID: "d1", Name: "甲", Type: model.TrackAudio, Enabled: true, Volume: 0.8, Clips: []model.Clip{
			{AssetID: "take1", StartNS: 1_000_000_000, SourceInNS: 500_000_000, SourceOutNS: 2_000_000_000, Volume: 0.5, Enabled: true},
			{AssetID: "take2", StartNS: 3_000_000_000, SourceOutNS: 4_500_000_000, Volume: 1, Enabled: true},
		}},
		{ID: "d2", Name: "乙", Type: model.TrackAudio, Enabled: true, Muted: true, Clips: []model.Clip{
			{AssetID: "take3", StartNS: 5_000_000_000, SourceOutNS: 6_000_000_000, Enabled: true},
		}},
		{ID: "d3", Type: model.TrackAudio, Enabled: false, Clips: []model.Clip{
			{AssetID: "take4", StartNS: 0, SourceOutNS: 1_000_000_000, Enabled: true},
		}},
	}}
	assets := []model.Asset{
		{ID: "vid", Type: model.AssetVideo, Path: "/v.mp4"},
		{ID: "take1", Type: model.AssetAudio, Path: "/t1.wav"},
		{ID: "take2", Type: model.AssetAudio, Path: "/t2.wav"},
		{ID: "take3", Type: model.AssetAudio, Path: "/t3.wav"},
		{ID: "take4", Type: model.AssetAudio, Path: "/t4.wav"},
	}
	return tl, assets
}

func TestCompilerSelectsEnabledAudioOnly(t *testing.T) {
	tl, assets := sampleTimeline()
	fm := &fakeMixer{}
	c := NewCompiler(fm, NewResolver(assets))
	out := filepath.Join(t.TempDir(), "mix.wav")
	if err := c.CompileAudio(context.Background(), tl, out, nil); err != nil {
		t.Fatal(err)
	}
	if fm.called != 1 {
		t.Fatalf("mixer called %d times", fm.called)
	}
	cfg := fm.gotConfig
	if cfg.DurationNS != 10_000_000_000 || cfg.SampleRate != 48000 || cfg.Channels != 2 {
		t.Fatalf("bad config: %+v", cfg)
	}
	// 只有甲轨（d1）启用且未静音。
	if len(cfg.Tracks) != 1 {
		t.Fatalf("tracks = %d, want 1", len(cfg.Tracks))
	}
	tr := cfg.Tracks[0]
	if tr.Volume != 0.8 || len(tr.Inputs) != 2 {
		t.Fatalf("track = %+v", tr)
	}
	// 片段 StartNS 与时长（EndNS-StartNS）换算正确。
	in0 := tr.Inputs[0]
	if in0.Path != "/t1.wav" || in0.StartNS != 1_000_000_000 || in0.EndNS != 2_500_000_000 || in0.SourceInNS != 500_000_000 || in0.Volume != 0.5 {
		t.Fatalf("input0 = %+v", in0)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("output missing: %v", err)
	}
}

func TestCompilerRejectsInvalidClipRanges(t *testing.T) {
	tests := []struct {
		name          string
		clip          model.Clip
		assetDuration int64
	}{
		{name: "negative timeline start", clip: model.Clip{ID: "c", AssetID: "a", StartNS: -1, SourceOutNS: 1_000_000_000, Enabled: true}},
		{name: "empty source range", clip: model.Clip{ID: "c", AssetID: "a", SourceInNS: 1_000_000_000, SourceOutNS: 1_000_000_000, Enabled: true}},
		{name: "source out exceeds asset", clip: model.Clip{ID: "c", AssetID: "a", SourceOutNS: 3_000_000_000, Enabled: true}, assetDuration: 2_000_000_000},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tl := model.Timeline{DurationNS: 10_000_000_000, Tracks: []model.Track{{
				Type: model.TrackAudio, Enabled: true, Volume: 1, Clips: []model.Clip{tt.clip},
			}}}
			assets := []model.Asset{{ID: "a", Type: model.AssetAudio, Path: "/a.wav", DurationNS: tt.assetDuration}}
			c := NewCompiler(&fakeMixer{}, NewResolver(assets))
			err := c.CompileAudio(context.Background(), tl, filepath.Join(t.TempDir(), "mix.wav"), nil)
			if !errors.Is(err, ErrInvalidClip) {
				t.Fatalf("error = %v, want ErrInvalidClip", err)
			}
		})
	}
}

// 片段越过节目末尾是允许的（对齐 L3 保留完整音频）：编译器按片段真实
// 结束时间扩展输出时长，绝不缩短 SourceOutNS、绝不丢弃越界片段。
func TestCompilerPreservesClipsBeyondProgramEnd(t *testing.T) {
	tl := model.Timeline{DurationNS: 10_000_000_000, Tracks: []model.Track{{
		ID: "d", Type: model.TrackAudio, Enabled: true, Volume: 1, Clips: []model.Clip{
			// 9s 起、素材 2s：越过节目末尾 1s，必须完整保留。
			{ID: "tail", AssetID: "a", StartNS: 9_000_000_000, SourceOutNS: 2_000_000_000, Enabled: true},
			// 完全落在节目之外：同样可闻，不能跳过。
			{ID: "outside", AssetID: "a", StartNS: 12_000_000_000, SourceOutNS: 1_000_000_000, Enabled: true},
		},
	}}}
	assets := []model.Asset{{ID: "a", Type: model.AssetAudio, Path: "/a.wav", DurationNS: 2_000_000_000}}
	fm := &fakeMixer{}
	c := NewCompiler(fm, NewResolver(assets))
	if err := c.CompileAudio(context.Background(), tl, filepath.Join(t.TempDir(), "mix.wav"), nil); err != nil {
		t.Fatalf("越界片段不应导致编译失败：%v", err)
	}
	inputs := fm.gotConfig.Tracks[0].Inputs
	if len(inputs) != 2 {
		t.Fatalf("inputs = %+v, want 两个片段全部保留", inputs)
	}
	if inputs[0].StartNS != 9_000_000_000 || inputs[0].EndNS != 11_000_000_000 || inputs[0].SourceOutNS != 2_000_000_000 {
		t.Fatalf("尾句片段被截断：%+v", inputs[0])
	}
	if inputs[1].StartNS != 12_000_000_000 || inputs[1].EndNS != 13_000_000_000 {
		t.Fatalf("节目外片段被丢弃或截断：%+v", inputs[1])
	}
	// 输出时长必须覆盖内容结束时间（方案 §3.2）。
	if fm.gotConfig.DurationNS != 13_000_000_000 {
		t.Fatalf("输出时长 = %d, want 内容结束 13s", fm.gotConfig.DurationNS)
	}
}

// 变速片段越过节目末尾时保留完整素材与播放速度，输出时长按片段结束扩展。
func TestCompilerPreservesRateBeyondProgramEnd(t *testing.T) {
	tl := model.Timeline{DurationNS: 5_000_000_000, Tracks: []model.Track{{
		ID: "d", Type: model.TrackAudio, Enabled: true, Volume: 1, Clips: []model.Clip{
			{ID: "fast", AssetID: "a", StartNS: 4_000_000_000, SourceInNS: 0,
				SourceOutNS: 4_000_000_000, PlaybackRate: 2, Enabled: true},
		},
	}}}
	assets := []model.Asset{{ID: "a", Type: model.AssetAudio, Path: "/a.wav", DurationNS: 4_000_000_000}}
	fm := &fakeMixer{}
	c := NewCompiler(fm, NewResolver(assets))
	if err := c.CompileAudio(context.Background(), tl, filepath.Join(t.TempDir(), "mix.wav"), nil); err != nil {
		t.Fatal(err)
	}
	in := fm.gotConfig.Tracks[0].Inputs[0]
	// 4s 素材 × 2x = 播放 2s，片段结束 6s，完整保留。
	if in.EndNS != 6_000_000_000 || in.SourceOutNS != 4_000_000_000 || in.PlaybackRate != 2 {
		t.Fatalf("变速片段被截断：%+v", in)
	}
	if fm.gotConfig.DurationNS != 6_000_000_000 {
		t.Fatalf("输出时长 = %d, want 内容结束 6s", fm.gotConfig.DurationNS)
	}
}

func TestCompilerReportsMissingAsset(t *testing.T) {
	tl, _ := sampleTimeline()
	// resolver 解析不到任何素材。
	c := NewCompiler(&fakeMixer{}, NewResolver(nil))
	err := c.CompileAudio(context.Background(), tl, filepath.Join(t.TempDir(), "x.wav"), nil)
	if !errors.Is(err, ErrAssetMissing) {
		t.Fatalf("err = %v, want ErrAssetMissing", err)
	}
}

func TestCompilerNoAudio(t *testing.T) {
	tl := model.Timeline{DurationNS: 5_000_000_000, Tracks: []model.Track{
		{Type: model.TrackVideo, Enabled: true, Clips: []model.Clip{{AssetID: "v", SourceOutNS: 5_000_000_000}}},
	}}
	c := NewCompiler(&fakeMixer{}, NewResolver(nil))
	err := c.CompileAudio(context.Background(), tl, "x.wav", nil)
	if !errors.Is(err, ErrNoAudio) {
		t.Fatalf("err = %v, want ErrNoAudio", err)
	}
}

func TestCacheKeyStabilityAndDifference(t *testing.T) {
	k1 := CacheKey{ProjectID: "p1", TimelineVersion: 1, MixerVersion: MixerVersion}
	k2 := CacheKey{ProjectID: "p1", TimelineVersion: 1, MixerVersion: MixerVersion}
	k3 := CacheKey{ProjectID: "p1", TimelineVersion: 2, MixerVersion: MixerVersion}
	k4 := CacheKey{ProjectID: "p2", TimelineVersion: 1, MixerVersion: MixerVersion}
	if k1.String() != k2.String() {
		t.Fatal("same key produced different string")
	}
	if k1.String() == k3.String() || k1.String() == k4.String() {
		t.Fatal("different keys produced same string")
	}
}

func TestCachePutGetInvalidate(t *testing.T) {
	dir := t.TempDir()
	cache := NewCache(dir)
	key := CacheKey{ProjectID: "p1", TimelineVersion: 1, MixerVersion: MixerVersion}
	if _, ok := cache.Get(key); ok {
		t.Fatal("cache should be empty initially")
	}
	src := filepath.Join(t.TempDir(), "src.wav")
	if err := os.WriteFile(src, []byte("mixdata"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.Put(key, src); err != nil {
		t.Fatal(err)
	}
	path, ok := cache.Get(key)
	if !ok {
		t.Fatal("cache miss after put")
	}
	data, _ := os.ReadFile(path)
	if string(data) != "mixdata" {
		t.Fatalf("cached data = %q", data)
	}
	if err := cache.Invalidate("p1"); err != nil {
		t.Fatal(err)
	}
	if _, ok := cache.Get(key); ok {
		t.Fatal("cache should be empty after invalidate")
	}
}

func TestCompilerCarriesPlaybackRateAndRejectsUnsupportedRate(t *testing.T) {
	tl := model.Timeline{DurationNS: 5_000_000_000, Tracks: []model.Track{{
		Type: model.TrackAudio, Enabled: true, Volume: 1,
		Clips: []model.Clip{{ID: "fast", AssetID: "a", StartNS: 1_000_000_000,
			SourceInNS: 0, SourceOutNS: 4_000_000_000, PlaybackRate: 2, Enabled: true}},
	}}}
	assets := []model.Asset{{ID: "a", Type: model.AssetAudio, Path: "/a.wav", DurationNS: 4_000_000_000}}
	fm := &fakeMixer{}
	cmp := NewCompiler(fm, NewResolver(assets))
	if err := cmp.CompileAudio(context.Background(), tl, filepath.Join(t.TempDir(), "mix.wav"), nil); err != nil {
		t.Fatal(err)
	}
	if len(fm.gotConfig.Tracks) != 1 || len(fm.gotConfig.Tracks[0].Inputs) != 1 {
		t.Fatalf("unexpected compiled tracks: %+v", fm.gotConfig.Tracks)
	}
	in := fm.gotConfig.Tracks[0].Inputs[0]
	if in.PlaybackRate != 2 || in.SourceOutNS != 4_000_000_000 || in.EndNS-in.StartNS != 2_000_000_000 {
		t.Fatalf("compiled input lost clip timing semantics: %+v", in)
	}
	tl.Tracks[0].Clips[0].PlaybackRate = 3
	if err := cmp.CompileAudio(context.Background(), tl, filepath.Join(t.TempDir(), "bad.wav"), nil); !errors.Is(err, ErrInvalidClip) {
		t.Fatalf("unsupported playback rate error = %v, want ErrInvalidClip", err)
	}
}

func TestCompilerSkipsMutedClips(t *testing.T) {
	tl := model.Timeline{DurationNS: 2_000_000_000, Tracks: []model.Track{{
		Type: model.TrackAudio, Enabled: true, Volume: 1,
		Clips: []model.Clip{
			{ID: "muted", AssetID: "a", SourceOutNS: 500_000_000, Muted: true, Enabled: true},
			{ID: "audible", AssetID: "a", StartNS: 500_000_000, SourceOutNS: 1_000_000_000, Enabled: true},
		},
	}}}
	assets := []model.Asset{{ID: "a", Type: model.AssetAudio, Path: "/a.wav", DurationNS: 1_000_000_000}}
	fm := &fakeMixer{}
	cmp := NewCompiler(fm, NewResolver(assets))
	if err := cmp.CompileAudio(context.Background(), tl, filepath.Join(t.TempDir(), "mix.wav"), nil); err != nil {
		t.Fatal(err)
	}
	inputs := fm.gotConfig.Tracks[0].Inputs
	if len(inputs) != 1 || inputs[0].StartNS != 500_000_000 {
		t.Fatalf("muted clip reached mixer: %+v", inputs)
	}
	tl.Tracks[0].Clips[1].Muted = true
	if err := cmp.CompileAudio(context.Background(), tl, filepath.Join(t.TempDir(), "silent.wav"), nil); !errors.Is(err, ErrNoAudio) {
		t.Fatalf("all clips muted error = %v, want ErrNoAudio", err)
	}
}
