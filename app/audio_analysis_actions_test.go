package app

import (
	"testing"

	"DubMan/internal/media"
	"DubMan/internal/model"
)

func TestModelAudioAnalysisPreservesIntervalsAndWarnings(t *testing.T) {
	report := media.AudioAnalysis{
		SampleRate: 48000, Channels: 2, SampleFrames: 96000, DurationNS: 2_000_000_000,
		Peak: 0.9, RMS: 0.2, PeakDBFS: -0.91, RMSDBFS: -13.98,
		NoiseFloorDBFS: -52, ClippedRatio: 0.001, SilenceRatio: 0.25, ActivityRatio: 0.75,
		SilenceIntervals: []media.AudioInterval{{StartNS: 0, EndNS: 500_000_000}},
		ActivityIntervals: []media.AudioInterval{{StartNS: 500_000_000, EndNS: 2_000_000_000}},
		Warnings: []string{"能量活动不等同于人声"},
	}
	got := modelAudioAnalysis(report, 123)
	if got.AnalyzedAt != 123 || got.SampleFrames != 96000 || got.DurationNS != 2_000_000_000 {
		t.Fatalf("metadata lost: %+v", got)
	}
	if len(got.SilenceIntervals) != 1 || got.SilenceIntervals[0].EndNS != 500_000_000 {
		t.Fatalf("silence intervals = %+v", got.SilenceIntervals)
	}
	if len(got.ActivityIntervals) != 1 || len(got.Warnings) != 1 {
		t.Fatalf("analysis details lost: %+v", got)
	}
}

func TestAudioAnalysisStatusTracksImportedStreams(t *testing.T) {
	p := project{
		Timebase: model.MediaTimebase{AudioAssetIDs: []string{"a1", "a2"}},
		Assets: []model.Asset{
			{ID: "a1", Type: model.AssetAudio, Analysis: &model.AudioAnalysis{SampleRate: 48000}},
			{ID: "a2", Type: model.AssetAudio},
		},
	}
	if got := audioAnalysisStatus(p); got != "已分析 1/2 条音轨" {
		t.Fatalf("status = %q", got)
	}
	p.Assets[1].Analysis = &model.AudioAnalysis{SampleRate: 44100}
	if got := audioAnalysisStatus(p); got != "已分析 2/2 条音轨" {
		t.Fatalf("status = %q", got)
	}
}
