package app

import (
	"os"
	"path/filepath"
	"testing"

	"DubMan/internal/media"
	"DubMan/internal/model"
	"DubMan/internal/playback/timeline"
)

func writeStemFixture(t *testing.T, dir, name string, seconds float64) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, mustWAVBytes(t, seconds), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// 方案 §8.1：分离产物必须登记派生链，并作为独立轨进入 Timeline。
func TestRegisterStemOutputsAndTracks(t *testing.T) {
	dir := t.TempDir()
	src := writeStemFixture(t, dir, "source.wav", 1.0)
	vocal := writeStemFixture(t, dir, "vocal.wav", 1.0)
	inst := writeStemFixture(t, dir, "inst.wav", 1.0)
	p := &project{
		Duration: 1,
		Assets: []model.Asset{{
			ID: "source_asset", Type: model.AssetAudio, Path: src,
			DurationNS: model.SecondsToNS(1), Audio: audioFormatOf(src),
		}},
	}
	svc := media.New()
	vocalID, instID, err := registerStemOutputs(p, "source_asset", "sep-v1", "params-abc", vocal, inst, svc)
	if err != nil {
		t.Fatal(err)
	}
	if vocalID == "" || instID == "" {
		t.Fatal("empty stem asset IDs")
	}
	byID := map[string]model.Asset{}
	for _, a := range p.Assets {
		byID[a.ID] = a
	}
	for _, id := range []string{vocalID, instID} {
		a, ok := byID[id]
		if !ok || a.DerivedFrom == nil || a.DerivedFrom.SourceAssetID != "source_asset" {
			t.Fatalf("asset %s missing derivation: %+v", id, a)
		}
		if a.DerivedFrom.ModelVersion != "sep-v1" || a.DerivedFrom.Params != "params-abc" {
			t.Fatalf("asset %s derivation metadata lost: %+v", id, a.DerivedFrom)
		}
	}
	addStemTracks(p, vocalID, instID)
	if len(p.Timeline.Tracks) != 2 {
		t.Fatalf("tracks = %d, want 2", len(p.Timeline.Tracks))
	}
	ids := map[string]bool{}
	for _, tr := range p.Timeline.Tracks {
		ids[tr.ID] = true
		if len(tr.Clips) != 1 || tr.Clips[0].SourceOutNS != model.SecondsToNS(1) {
			t.Fatalf("track %s clips = %+v", tr.ID, tr.Clips)
		}
	}
	if !ids[stemVocalTrackID] || !ids[stemInstTrackID] {
		t.Fatalf("unexpected tracks: %v", ids)
	}

	// 派生链完整：Compiler 能解析闭包并进入混音。
	closure := timeline.ResolveDerivationClosure(p.Assets[1:], p.Assets)
	if len(closure) != 3 {
		t.Fatalf("closure = %d, want 3 (source + 2 stems)", len(closure))
	}
}

// 采样点数不一致必须失败，且不得写入任何 Asset。
func TestRegisterStemOutputsRejectsMismatch(t *testing.T) {
	dir := t.TempDir()
	src := writeStemFixture(t, dir, "source.wav", 1.0)
	vocal := writeStemFixture(t, dir, "vocal.wav", 1.0)
	inst := writeStemFixture(t, dir, "inst.wav", 0.5)
	p := &project{
		Duration: 1,
		Assets: []model.Asset{{
			ID: "source_asset", Type: model.AssetAudio, Path: src, DurationNS: model.SecondsToNS(1),
		}},
	}
	if _, _, err := registerStemOutputs(p, "source_asset", "v1", "", vocal, inst, media.New()); err == nil {
		t.Fatal("mismatched stem lengths must fail")
	}
	if len(p.Assets) != 1 {
		t.Fatalf("failed validation wrote %d assets", len(p.Assets))
	}
}
