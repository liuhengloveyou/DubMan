package preview

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"DubMan/internal/playback/mixer"
	"DubMan/internal/model"
	"DubMan/internal/playback/timeline"
)

type fakeMixer struct {
	mu     sync.Mutex
	calls  int
	starts []int64 // 每次渲染看到的第一个 Clip.StartNS
	block  chan struct{}
}

func (f *fakeMixer) Render(ctx context.Context, cfg mixer.Config, output string, progress func(float64)) error {
	f.mu.Lock()
	f.calls++
	start := int64(-1)
	for _, tr := range cfg.Tracks {
		if len(tr.Inputs) > 0 {
			start = tr.Inputs[0].StartNS
			break
		}
	}
	f.starts = append(f.starts, start)
	block := f.block
	f.mu.Unlock()
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.WriteFile(output, []byte("WAV"), 0o600)
}

type fakePreviewMuxer struct {
	mu    sync.Mutex
	calls int
	durNS []int64
	audio []string
	block chan struct{}
	onMux func()
}

func (f *fakePreviewMuxer) Mux(ctx context.Context, video, audio, out string, total float64, onProgress func(float64)) error {
	return f.MuxPreview(ctx, video, audio, out, int64(total*float64(time.Second)), onProgress)
}

func (f *fakePreviewMuxer) MuxPreview(ctx context.Context, video, audio, out string, durationNS int64, onProgress func(float64)) error {
	f.mu.Lock()
	f.calls++
	f.durNS = append(f.durNS, durationNS)
	f.audio = append(f.audio, audio)
	block := f.block
	onMux := f.onMux
	f.mu.Unlock()
	if onMux != nil {
		onMux()
	}
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.WriteFile(out, []byte("MP4"), 0o600)
}

func (f *fakePreviewMuxer) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func sampleProject(dir string) model.Project {
	wav := filepath.Join(dir, "take.wav")
	_ = os.WriteFile(wav, []byte("take"), 0o600)
	video := filepath.Join(dir, "video.mp4")
	_ = os.WriteFile(video, []byte("video"), 0o600)
	return model.Project{
		ID: "p1", VideoPath: video, Duration: 2,
		Assets: []model.Asset{{ID: "a1", Type: model.AssetAudio, Path: wav, DurationNS: 2e9}},
		Timeline: model.Timeline{
			DurationNS: 2e9, Version: 1,
			Tracks: []model.Track{{
				ID: "t1", Type: model.TrackAudio, Enabled: true, Volume: 1,
				Clips: []model.Clip{{ID: "c1", AssetID: "a1", StartNS: 0, SourceOutNS: 2e9, Volume: 1, Enabled: true}},
			}},
		},
	}
}

func newTestManager(t *testing.T, mx mixer.Mixer, mux *fakePreviewMuxer) (*Manager, string) {
	t.Helper()
	dir := t.TempDir()
	cacheDir := filepath.Join(dir, "cache")
	m := New(filepath.Join(dir, "preview"), mx, timeline.NewCache(cacheDir), mux)
	return m, dir
}

func TestBuildMuxesTimelineMixWithExplicitDuration(t *testing.T) {
	mx := &fakeMixer{}
	mux := &fakePreviewMuxer{}
	m, _ := newTestManager(t, mx, mux)
	p := sampleProject(t.TempDir())

	res, err := m.Build(context.Background(), p, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Path == "" || !regularFile(res.Path) {
		t.Fatalf("preview file missing: %q", res.Path)
	}
	if mux.count() != 1 || mx.calls != 1 {
		t.Fatalf("mux=%d mix=%d, want 1/1", mux.count(), mx.calls)
	}
	if mux.durNS[0] != p.Timeline.DurationNS {
		t.Fatalf("duration = %d, want %d", mux.durNS[0], p.Timeline.DurationNS)
	}
	if res.Budget != 1500*time.Millisecond {
		t.Fatalf("budget = %v", res.Budget)
	}
}

func TestBuildReusesCacheUntilTimelineChanges(t *testing.T) {
	mx := &fakeMixer{}
	mux := &fakePreviewMuxer{}
	m, _ := newTestManager(t, mx, mux)
	p := sampleProject(t.TempDir())

	first, err := m.Build(context.Background(), p, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.Build(context.Background(), p, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !second.Cached || second.Path != first.Path {
		t.Fatalf("second build not cached: %+v", second)
	}
	if mux.count() != 1 || mx.calls != 1 {
		t.Fatalf("cache miss: mux=%d mix=%d", mux.count(), mx.calls)
	}

	p.Timeline.Version++
	third, err := m.Build(context.Background(), p, nil)
	if err != nil {
		t.Fatal(err)
	}
	if third.Cached || third.Path == first.Path {
		t.Fatalf("edit did not invalidate preview: %+v", third)
	}
	if mux.count() != 2 || mx.calls != 2 {
		t.Fatalf("edit did not rebuild: mux=%d mix=%d", mux.count(), mx.calls)
	}
}

func TestNewBuildCancelsAndDiscardsStaleResult(t *testing.T) {
	block := make(chan struct{})
	mx := &fakeMixer{block: block}
	mux := &fakePreviewMuxer{}
	m, _ := newTestManager(t, mx, mux)
	p := sampleProject(t.TempDir())

	firstDone := make(chan error, 1)
	go func() {
		_, err := m.Build(context.Background(), p, nil)
		firstDone <- err
	}()
	// 等第一次构建进入混音阻塞点，再提交新版本。
	deadline := time.Now().Add(3 * time.Second)
	for {
		mx.mu.Lock()
		started := mx.calls > 0
		mx.mu.Unlock()
		if started {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("first build did not start")
		}
		time.Sleep(5 * time.Millisecond)
	}

	p.Timeline.Version++
	close(block)
	second, err := m.Build(context.Background(), p, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-firstDone; !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("stale build err = %v, want cancellation", err)
	}
	if m.Current() != second.Path {
		t.Fatalf("current = %q, want %q", m.Current(), second.Path)
	}
}

func TestCleanupRemovesCurrentAndRetiredPreviews(t *testing.T) {
	mx := &fakeMixer{}
	mux := &fakePreviewMuxer{}
	m, dir := newTestManager(t, mx, mux)
	p := sampleProject(t.TempDir())

	first, err := m.Build(context.Background(), p, nil)
	if err != nil {
		t.Fatal(err)
	}
	p.Timeline.Version++
	second, err := m.Build(context.Background(), p, nil)
	if err != nil {
		t.Fatal(err)
	}
	if first.Path == second.Path {
		t.Fatal("edited preview must be a different file")
	}
	m.Cleanup()
	for _, path := range []string{first.Path, second.Path} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("preview not cleaned: %s (%v)", path, err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			t.Fatalf("leftover file: %s", e.Name())
		}
	}
}

func TestBuildFreezesProjectSnapshot(t *testing.T) {
	release := make(chan struct{})
	mx := &fakeMixer{block: release}
	mux := &fakePreviewMuxer{}
	m, _ := newTestManager(t, mx, mux)
	p := sampleProject(t.TempDir())

	done := make(chan error, 1)
	go func() {
		_, err := m.Build(context.Background(), p, nil)
		done <- err
	}()
	deadline := time.Now().Add(3 * time.Second)
	for {
		mx.mu.Lock()
		started := mx.calls > 0
		mx.mu.Unlock()
		if started {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("build did not start")
		}
		time.Sleep(5 * time.Millisecond)
	}
	// 构建期间修改源项目；本次结果必须仍按旧快照渲染。
	p.Timeline.Tracks[0].Clips[0].StartNS = 777
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	mx.mu.Lock()
	start := mx.starts[0]
	mx.mu.Unlock()
	if start != 0 {
		t.Fatalf("snapshot mutated during build: start=%d, want 0", start)
	}
}
