package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"DubMan/internal/model"
	"DubMan/internal/playback"
)

type previewSessionBackend struct {
	source   playback.Source
	opened   int
	played   int
	paused   int
	stopped  int
	closed   int
	position int64
	selected string
	end      func()
}

func (b *previewSessionBackend) Open(_ context.Context, source playback.Source) error {
	b.source = source
	b.opened++
	return nil
}
func (b *previewSessionBackend) Play() error                      { b.played++; return nil }
func (b *previewSessionBackend) Pause() error                     { b.paused++; return nil }
func (b *previewSessionBackend) Stop() error                      { b.stopped++; return nil }
func (b *previewSessionBackend) SeekNS(ns int64) error            { b.position = ns; return nil }
func (b *previewSessionBackend) PositionNS() int64                { return b.position }
func (b *previewSessionBackend) DurationNS() int64                { return 2_000_000_000 }
func (b *previewSessionBackend) SetVolume(float64) error          { return nil }
func (b *previewSessionBackend) SetMuted(bool) error              { return nil }
func (b *previewSessionBackend) SetRate(float64) error            { return nil }
func (b *previewSessionBackend) OnEnd(fn func()) func()           { b.end = fn; return func() { b.end = nil } }
func (b *previewSessionBackend) Close() error                     { b.closed++; return nil }
func (b *previewSessionBackend) SelectAudioTrack(id string) error { b.selected = id; return nil }
func (b *previewSessionBackend) UpdateAudioTracks(tracks []playback.AudioTrackSource) error {
	b.source.AudioTracks = append([]playback.AudioTrackSource(nil), tracks...)
	return nil
}

func TestWorkspaceUsesOneVideoSessionForExternalAudioTracks(t *testing.T) {
	a, tt, dir, _, _ := dubTestApp(t)
	defer a.Close()

	videoPath := filepath.Join(dir, "source.mp4")
	if err := os.WriteFile(videoPath, []byte("fake video"), 0o600); err != nil {
		t.Fatal(err)
	}
	wavPath := filepath.Join(dir, "take.wav")
	if err := os.WriteFile(wavPath, mustWAVBytes(t, 2), 0o600); err != nil {
		t.Fatal(err)
	}

	var backends []*previewSessionBackend
	a.playback = playback.New(func() playback.Backend {
		b := &previewSessionBackend{}
		backends = append(backends, b)
		return b
	})
	p := testProject()
	p.ID, p.VideoPath, p.Duration = "p-preview", videoPath, 2
	p.AudioTracks = []model.AudioTrack{{ID: "v1", Name: "配音版本", File: wavPath}}
	p.Timeline = model.Timeline{DurationNS: 2e9, Version: 1}
	a.projects.Set([]project{p})
	a.openID.Set(p.ID)
	tt.Frame()
	if len(backends) != 1 {
		t.Fatalf("video sessions = %d, want 1", len(backends))
	}
	first := backends[0]
	if first.source.VideoPath != videoPath {
		t.Fatalf("video source = %q, want %q", first.source.VideoPath, videoPath)
	}
	if len(first.source.AudioTracks) != 1 || first.source.AudioTracks[0].ID != "v1" || first.source.AudioTracks[0].Path != wavPath {
		t.Fatalf("external audio tracks = %+v", first.source.AudioTracks)
	}
	if first.source.SelectedAudioTrack != audioTrackOriginal {
		t.Fatalf("initial selected track = %q, want original", first.source.SelectedAudioTrack)
	}

	// Selecting a generated voice version switches the same media session.
	a.audioTrackSel.Set("v1")
	a.refreshPreview(a.computePlaybackIdentity())
	if len(backends) != 1 || first.selected != "v1" {
		t.Fatalf("selecting a voice version reopened video or failed to select: sessions=%d selected=%q", len(backends), first.selected)
	}
	if first.played != 0 || a.playback.Snapshot().State != playback.StatePaused {
		t.Fatalf("new preview should start paused: backend=%+v state=%+v", first, a.playback.Snapshot())
	}

	// Selecting original audio must switch the active track in-place, not reopen video.
	a.audioTrackSel.Set(audioTrackOriginal)
	a.refreshPreview(a.computePlaybackIdentity())
	if len(backends) != 1 {
		t.Fatalf("switching audio tracks reopened video: sessions=%d", len(backends))
	}
	if first.selected != audioTrackOriginal {
		t.Fatalf("selected track after switch = %q, want %q", first.selected, audioTrackOriginal)
	}

	// Adding a new version updates libmpv's external track-list in place.
	projects := append([]project(nil), a.projects.Peek()...)
	secondWAV := filepath.Join(dir, "take-2.wav")
	if err := os.WriteFile(secondWAV, mustWAVBytes(t, 2), 0o600); err != nil {
		t.Fatal(err)
	}
	projects[0].AudioTracks = append(projects[0].AudioTracks, model.AudioTrack{ID: "v2", Name: "第二版", File: secondWAV})
	projects[0].Timeline.Version++
	a.projects.Set(projects)
	a.refreshPreview(a.computePlaybackIdentity())
	if len(backends) != 1 {
		t.Fatalf("updating external tracks reopened video: sessions=%d", len(backends))
	}
	if len(first.source.AudioTracks) != 2 || first.source.AudioTracks[1].ID != "v2" {
		t.Fatalf("updated external tracks = %+v", first.source.AudioTracks)
	}

	a.closePlayer()
	if first.closed != 1 {
		t.Fatalf("current player session not closed: %+v", first)
	}
	if got := a.playback.Snapshot(); got.State != playback.StateIdle {
		t.Fatalf("after close = %+v", got)
	}
}

func TestSampleAuditionDoesNotReplaceVideoControllerSession(t *testing.T) {
	videoBackend := &previewSessionBackend{}
	auditionBackend := &previewSessionBackend{}
	video := playback.New(func() playback.Backend { return videoBackend })
	audition := playback.New(func() playback.Backend { return auditionBackend })

	if err := video.PlayVideo(context.Background(), playback.Source{
		VideoPath:   "movie.mp4",
		StartPaused: true,
	}, 0); err != nil {
		t.Fatal(err)
	}
	if err := audition.PlayAudio(context.Background(), filepath.Join(t.TempDir(), "sample.wav")); err != nil {
		t.Fatal(err)
	}
	if got := video.Snapshot(); got.Mode != playback.ModeVideo || got.State != playback.StatePaused {
		t.Fatalf("video session was replaced by sample audition: %+v", got)
	}
	if got := audition.Snapshot(); got.Mode != playback.ModeAudioPreview || got.State != playback.StatePlaying {
		t.Fatalf("sample audition did not start independently: %+v", got)
	}
	audition.Stop()
	if got := video.Snapshot(); got.Mode != playback.ModeVideo || got.State != playback.StatePaused {
		t.Fatalf("stopping sample audition changed video session: %+v", got)
	}
	video.Stop()
}

func TestSyncPlaybackUIUsesControllerMediaPosition(t *testing.T) {
	a := newApp()
	backend := &previewSessionBackend{}
	a.playback = playback.New(func() playback.Backend { return backend })
	if err := a.playback.PlayVideo(context.Background(), playback.Source{
		VideoPath:   "movie.mp4",
		StartPaused: true,
	}, 0); err != nil {
		t.Fatal(err)
	}
	snapshot := a.playback.Snapshot()
	snapshot.PositionNS = 420_000_000
	a.syncPlaybackUI(snapshot)
	if got := a.playhead.Peek(); got < 0.419 || got > 0.421 {
		t.Fatalf("timeline playhead = %.3f, want 0.420", got)
	}
	a.Close()
}

func TestPlayButtonStateFollowsController(t *testing.T) {
	a := newApp()
	defer a.Close()
	backend := &previewSessionBackend{}
	a.playback = playback.New(func() playback.Backend { return backend })
	if err := a.playback.PlayVideo(context.Background(), playback.Source{
		VideoPath:   "movie.mp4",
		StartPaused: true,
	}, 0); err != nil {
		t.Fatal(err)
	}
	a.syncPlaybackUI(a.playback.Snapshot())
	if a.playingNow() {
		t.Fatal("paused video session reports playing")
	}
	if err := a.playback.Resume(); err != nil {
		t.Fatal(err)
	}
	a.syncPlaybackUI(a.playback.Snapshot())
	if !a.playingNow() {
		t.Fatal("playing video session reports paused")
	}
	if err := a.playback.Pause(); err != nil {
		t.Fatal(err)
	}
	a.syncPlaybackUI(a.playback.Snapshot())
	if a.playingNow() {
		t.Fatal("paused video session still reports playing")
	}
}

func TestPlayheadDrivesTimecodeAndLineHighlight(t *testing.T) {
	a, tt := mountWithProject(t)
	defer a.Close()
	if err := tt.Click("测试项目"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.openID.Peek() != "p-test" {
		t.Fatalf("opened project = %q", a.openID.Peek())
	}

	// 播放头变化必须同时刷新时间码和台词高亮（二者都从 displayPosition 读取）。
	a.setPlayhead(2.2)
	tt.Frame()
	if got := a.nowLine.Peek(); got != 1 {
		t.Fatalf("playing line = %d, want 1", got)
	}
	if !tt.HasText("0:02") {
		t.Fatalf("timecode did not follow playhead: %q", tt.Texts())
	}

	a.setPlayhead(4.5)
	tt.Frame()
	if got := a.nowLine.Peek(); got != 0 {
		t.Fatalf("playing line after end = %d, want 0", got)
	}
	if !tt.HasText("0:04") {
		t.Fatalf("timecode did not advance with playhead: %q", tt.Texts())
	}
}
