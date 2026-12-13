package app

import (
	"os"
	"path/filepath"
	"testing"

	"DubMan/internal/media"
	"DubMan/internal/model"
)

func TestImportedMediaAssetsKeepSeparateStreamsAndSourceClock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.mp4")
	if err := os.WriteFile(path, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	probe := media.ProbeResult{
		StartTimeNS: 200_000_000, HasStartTime: true,
		ContainerDurationNS: 12_000_000_000, DurationNS: 12_000_000_000, FileSize: 7,
		Streams: []model.StreamInfo{
			{Index: 0, CodecType: "video", Codec: "h264", TimeBaseNum: 1, TimeBaseDen: 90_000, StartPTS: 18_000, HasStartPTS: true, StartTimeNS: 200_000_000, DurationNS: 12_000_000_000, Width: 1920, Height: 1080, FrameRateNum: 30_000, FrameRateDen: 1_001, Default: true},
			{Index: 1, CodecType: "audio", Codec: "aac", TimeBaseNum: 1, TimeBaseDen: 48_000, StartPTS: 0, HasStartPTS: true, DurationNS: 12_200_000_000, SampleRate: 48_000, Channels: 2, ChannelLayout: "stereo", Language: "und", Default: true},
			{Index: 2, CodecType: "subtitle", Codec: "mov_text"},
		},
	}
	assets, clock, duration, err := importedMediaAssets(path, probe)
	if err != nil {
		t.Fatal(err)
	}
	if len(assets) != 2 || assets[0].Type != model.AssetVideo || assets[1].Type != model.AssetAudio {
		t.Fatalf("assets = %#v", assets)
	}
	if assets[0].Path != assets[1].Path || assets[0].Stream.Index == assets[1].Stream.Index {
		t.Fatalf("stream assets must share source path and retain distinct stream indexes: %#v", assets)
	}
	if clock.Unit != "ns" || clock.OriginNS != 200_000_000 || clock.VideoAssetID != assets[0].ID || len(clock.AudioAssetIDs) != 1 || clock.AudioAssetIDs[0] != assets[1].ID {
		t.Fatalf("unexpected media clock: %#v", clock)
	}
	if duration != 12 {
		t.Fatalf("duration = %v, want 12 seconds", duration)
	}
	if assets[0].Stream.FrameRateNum != 30_000 || assets[0].Stream.FrameRateDen != 1_001 {
		t.Fatalf("source frame rate was not preserved: %#v", assets[0].Stream)
	}
	if assets[1].Audio == nil || assets[1].Audio.SampleRate != 48_000 || assets[1].Audio.Channels != 2 {
		t.Fatalf("audio format was not preserved: %#v", assets[1])
	}
}

func TestImportedMediaAssetsRejectAudioOnlyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audio.mp4")
	if err := os.WriteFile(path, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, _, err := importedMediaAssets(path, media.ProbeResult{
		Streams: []model.StreamInfo{{Index: 0, CodecType: "audio", SampleRate: 48_000, Channels: 2}},
	})
	if err == nil {
		t.Fatal("audio-only source must not be accepted as a video project")
	}
}


func TestMediaProbeSummarySurvivesBeyondImportToast(t *testing.T) {
	p := project{MediaProbeStatus: "probing"}
	if got := mediaProbeSummary(p); got != "媒体信息分析中" {
		t.Fatalf("probing summary = %q", got)
	}
	p.MediaProbeStatus, p.MediaProbeError = "failed", "codec not supported"
	if got := mediaProbeSummary(p); got != "媒体探测失败：codec not supported" {
		t.Fatalf("failed summary = %q", got)
	}
	p.MediaProbeStatus, p.MediaProbeError = "ready", ""
	p.Assets = []model.Asset{
		{Type: model.AssetVideo},
		{Type: model.AssetAudio},
		{Type: model.AssetAudio},
	}
	if got := mediaProbeSummary(p); got != "1 条视频流 · 2 条音频流" {
		t.Fatalf("ready summary = %q", got)
	}
}
