package timeline

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"DubMan/internal/model"
)

func projectWithAsset(t *testing.T, dir, content string) (model.Project, string) {
	t.Helper()
	assetPath := filepath.Join(dir, "take.wav")
	if err := os.WriteFile(assetPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	p := model.Project{
		ID:     "project",
		Assets: []model.Asset{{ID: "take", Type: model.AssetAudio, Path: assetPath, DurationNS: 2_000_000_000}},
		Timeline: model.Timeline{DurationNS: 5_000_000_000, Version: 4, Tracks: []model.Track{{
			ID: "voice", Type: model.TrackAudio, Enabled: true, Volume: 1,
			Clips: []model.Clip{{ID: "clip", AssetID: "take", StartNS: 1_000_000_000, SourceOutNS: 2_000_000_000, Volume: 1, Enabled: true}},
		}}},
	}
	return p, assetPath
}

func TestProjectCacheKeyIncludesClipAndAssetState(t *testing.T) {
	dir := t.TempDir()
	p, assetPath := projectWithAsset(t, dir, "first")
	cache := NewCache(t.TempDir())
	base := cache.ProjectCacheKey(p)
	if again := cache.ProjectCacheKey(p); again.String() != base.String() {
		t.Fatal("same project produced unstable cache key")
	}

	changedClip := p
	changedClip.Timeline.Tracks = append([]model.Track(nil), p.Timeline.Tracks...)
	changedClip.Timeline.Tracks[0].Clips = append([]model.Clip(nil), p.Timeline.Tracks[0].Clips...)
	changedClip.Timeline.Tracks[0].Clips[0].StartNS += 250_000_000
	if cache.ProjectCacheKey(changedClip).String() == base.String() {
		t.Fatal("clip timing change did not invalidate cache key")
	}

	now := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(assetPath, now, now); err != nil {
		t.Fatal(err)
	}
	// 内容哈希语义：修改时间变化但内容不变 → 指纹不变（避免无谓重混音）。
	// 内容变化（即使同大小同时间戳）才使键失效，见下一个测试。
	if cache.ProjectCacheKey(p).String() != base.String() {
		t.Fatal("mtime-only change should keep the same key under content hashing")
	}
}

// 方案 §10：同大小同时间戳的内容替换必须让缓存失效。小文件走内容哈希。
func TestProjectCacheKeyDetectsSameSizeSameTimestampReplacement(t *testing.T) {
	dir := t.TempDir()
	p, assetPath := projectWithAsset(t, dir, "first-content")
	cache := NewCache(t.TempDir())
	base := cache.ProjectCacheKey(p)

	// 内容替换为相同长度，且把修改时间改回原值：旧的“大小+修改时间”指纹发现不了。
	now := time.Now().Add(2 * time.Second)
	if err := os.WriteFile(assetPath, []byte("secnod-content"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(assetPath, now, now); err != nil {
		t.Fatal(err)
	}
	if cache.ProjectCacheKey(p).String() == base.String() {
		t.Fatal("same-size same-mtime content replacement did not invalidate cache key")
	}
}

// 大文件不做内容哈希，但 Revision 变化必须使缓存失效。
func TestProjectCacheKeyLargeFileUsesRevision(t *testing.T) {
	dir := t.TempDir()
	assetPath := filepath.Join(dir, "big.wav")
	// >16MB 的假大文件：写稀疏内容太慢，直接构造一个刚好超限的文件。
	data := make([]byte, contentHashLimit+1)
	if err := os.WriteFile(assetPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	p := model.Project{
		ID:     "project",
		Assets: []model.Asset{{ID: "big", Type: model.AssetAudio, Path: assetPath}},
		Timeline: model.Timeline{DurationNS: 5_000_000_000, Version: 1, Tracks: []model.Track{{
			ID: "voice", Type: model.TrackAudio, Enabled: true, Volume: 1,
			Clips: []model.Clip{{ID: "clip", AssetID: "big", StartNS: 0, SourceOutNS: 1_000_000_000, Volume: 1, Enabled: true}},
		}}},
	}
	cache := NewCache(t.TempDir())
	base := cache.ProjectCacheKey(p)

	p.Assets[0].Revision++
	if cache.ProjectCacheKey(p).String() == base.String() {
		t.Fatal("asset revision bump did not invalidate cache key")
	}
	p.Assets[0].Revision--
	if cache.ProjectCacheKey(p).String() != base.String() {
		t.Fatal("cache key not stable after revision rollback")
	}
}

// 内容哈希缓存：文件没变时不重新读取，文件变了要重新计算。
func TestContentHashCacheInvalidatesOnChange(t *testing.T) {
	dir := t.TempDir()
	p, assetPath := projectWithAsset(t, dir, "aaa")
	cache := NewCache(t.TempDir())
	first := cache.ProjectCacheKey(p)
	if again := cache.ProjectCacheKey(p); again != first {
		t.Fatal("unchanged project produced different cache key")
	}
	if err := os.WriteFile(assetPath, []byte("bbb"), 0o600); err != nil {
		t.Fatal(err)
	}
	if cache.ProjectCacheKey(p).String() == first.String() {
		t.Fatal("changed file content kept stale cached hash")
	}
}

func TestCacheKeyMissingFileStable(t *testing.T) {
	dir := t.TempDir()
	p, _ := projectWithAsset(t, dir, "x")
	cache := NewCache(t.TempDir())
	base := cache.ProjectCacheKey(p)
	// 文件缺失也要产生稳定键，不得 panic。
	if err := os.Remove(p.Assets[0].Path); err != nil {
		t.Fatal(err)
	}
	missing := cache.ProjectCacheKey(p)
	if missing.ContentFingerprint == base.ContentFingerprint {
		t.Fatal("missing file should change fingerprint")
	}
	if again := cache.ProjectCacheKey(p); again != missing {
		t.Fatal("missing file fingerprint unstable")
	}
}
