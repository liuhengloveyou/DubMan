package timeline

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"DubMan/internal/model"
)

func TestProjectCacheKeyIncludesClipAndAssetState(t *testing.T) {
	dir := t.TempDir()
	assetPath := filepath.Join(dir, "take.wav")
	if err := os.WriteFile(assetPath, []byte("first"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := model.Project{
		ID: "project",
		Assets: []model.Asset{{ID: "take", Type: model.AssetAudio, Path: assetPath, DurationNS: 2_000_000_000}},
		Timeline: model.Timeline{DurationNS: 5_000_000_000, Version: 4, Tracks: []model.Track{{
			ID: "voice", Type: model.TrackAudio, Enabled: true, Volume: 1,
			Clips: []model.Clip{{ID: "clip", AssetID: "take", StartNS: 1_000_000_000, SourceOutNS: 2_000_000_000, Volume: 1, Enabled: true}},
		}}},
	}
	base := ProjectCacheKey(p)
	if again := ProjectCacheKey(p); again.String() != base.String() {
		t.Fatal("same project produced unstable cache key")
	}

	changedClip := p
	changedClip.Timeline.Tracks = append([]model.Track(nil), p.Timeline.Tracks...)
	changedClip.Timeline.Tracks[0].Clips = append([]model.Clip(nil), p.Timeline.Tracks[0].Clips...)
	changedClip.Timeline.Tracks[0].Clips[0].StartNS += 250_000_000
	if ProjectCacheKey(changedClip).String() == base.String() {
		t.Fatal("clip timing change did not invalidate cache key")
	}

	now := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(assetPath, now, now); err != nil {
		t.Fatal(err)
	}
	if ProjectCacheKey(p).String() == base.String() {
		t.Fatal("asset modification time change did not invalidate cache key")
	}
}
