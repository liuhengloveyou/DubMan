package playback

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"DubMan/player"
)

type fakePlayerEngine struct {
	opened string
	tracks []player.Track
	added []string
	selected int64
	volume float64
	muted bool
	closed bool
	playing bool
	openStarted chan struct{}
	allowOpen chan struct{}
}

func (f *fakePlayerEngine) Open(path string, _ ...player.OpenOptions) error {
	f.opened = path
	if f.openStarted != nil {
		close(f.openStarted)
		<-f.allowOpen
	}
	return nil
}
func (f *fakePlayerEngine) Play() error { f.playing = true; return nil }
func (f *fakePlayerEngine) Pause() error { f.playing = false; return nil }
func (f *fakePlayerEngine) Stop() error { f.playing = false; return nil }
func (f *fakePlayerEngine) Seek(time.Duration) error { return nil }
func (f *fakePlayerEngine) SetVolume(v float64) error { f.volume = v; return nil }
func (f *fakePlayerEngine) SetMuted(v bool) error { f.muted = v; return nil }
func (f *fakePlayerEngine) SetSpeed(float64) error { return nil }
func (f *fakePlayerEngine) Snapshot() player.Snapshot { return player.Snapshot{} }
func (f *fakePlayerEngine) AudioTracks() []player.Track { return append([]player.Track(nil), f.tracks...) }
func (f *fakePlayerEngine) AddAudioFile(path string) error {
	f.added = append(f.added, path)
	f.tracks = append(f.tracks, player.Track{ID:int64(len(f.tracks)+10), Type:player.TrackAudio, External:true, ExternalFilename:path})
	return nil
}
func (f *fakePlayerEngine) RemoveAudioTrack(id int64) error {
	for i, track := range f.tracks {
		if track.ID == id {
			f.tracks = append(f.tracks[:i], f.tracks[i+1:]...)
			return nil
		}
	}
	return nil
}
func (f *fakePlayerEngine) SelectAudioTrack(id int64) error { f.selected = id; return nil }
func (f *fakePlayerEngine) DisableAudioTrack() error { f.selected = 0; return nil }
func (f *fakePlayerEngine) Close() error { f.closed = true; return nil }

func TestPlayerBackendUsesOneEngineForVideoAndAllAudioTracks(t *testing.T) {
	engine := &fakePlayerEngine{tracks: []player.Track{{ID:1, Type:player.TrackAudio, Default:true}}}
	backend := NewPlayerBackendWithFactory(func(player.Options) (PlayerEngine, error) { return engine, nil })
	source := Source{
		VideoPath: "movie.mp4",
		AudioTracks: []AudioTrackSource{
			{ID:"voice-a", Path:filepath.Join(t.TempDir(), "a.wav")},
			{ID:"voice-b", Path:filepath.Join(t.TempDir(), "b.wav")},
		},
	}
	if err := backend.Open(context.Background(), source); err != nil { t.Fatal(err) }
	if engine.opened != source.VideoPath { t.Fatalf("opened %q", engine.opened) }
	if len(engine.added) != 2 { t.Fatalf("expected 2 external tracks, got %d", len(engine.added)) }
	if err := backend.SelectAudioTrack("voice-b"); err != nil { t.Fatal(err) }
	if engine.selected != 12 { t.Fatalf("selected track ID = %d, want 12", engine.selected) }
	if err := backend.SelectAudioTrack("original"); err != nil { t.Fatal(err) }
	if engine.selected != 1 { t.Fatalf("original selected track ID = %d, want embedded track 1", engine.selected) }
	if err := backend.Close(); err != nil { t.Fatal(err) }
	if !engine.closed { t.Fatal("engine was not closed") }
}

func TestPlayerBackendOpensStandaloneAudioWithLibmpv(t *testing.T) {
	engine := &fakePlayerEngine{}
	backend := NewPlayerBackendWithFactory(func(player.Options) (PlayerEngine, error) { return engine, nil })
	audioPath := filepath.Join(t.TempDir(), "sample.wav")
	if err := backend.Open(context.Background(), Source{AudioPath: audioPath}); err != nil {
		t.Fatal(err)
	}
	if engine.opened != audioPath {
		t.Fatalf("opened %q, want audio path %q", engine.opened, audioPath)
	}
	if len(engine.added) != 0 {
		t.Fatalf("standalone audio session unexpectedly attached external tracks: %v", engine.added)
	}
	if err := backend.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestPlayerBackendRejectsDuplicateBusinessTrackIDs(t *testing.T) {
	engine := &fakePlayerEngine{}
	backend := NewPlayerBackendWithFactory(func(player.Options) (PlayerEngine, error) { return engine, nil })
	path := filepath.Join(t.TempDir(), "voice.wav")
	err := backend.Open(context.Background(), Source{
		VideoPath:"movie.mp4",
		AudioTracks:[]AudioTrackSource{{ID:"voice",Path:path},{ID:"voice",Path:path}},
	})
	if err == nil { t.Fatal("expected duplicate track ID error") }
	if !engine.closed { t.Fatal("engine should be closed after invalid source") }
}

func TestPlayerBackendRejectsDuplicateExternalPaths(t *testing.T) {
	engine := &fakePlayerEngine{}
	backend := NewPlayerBackendWithFactory(func(player.Options) (PlayerEngine, error) { return engine, nil })
	path := filepath.Join(t.TempDir(), "shared.wav")
	err := backend.Open(context.Background(), Source{
		VideoPath: "movie.mp4",
		AudioTracks: []AudioTrackSource{{ID: "voice-a", Path: path}, {ID: "voice-b", Path: path}},
	})
	if err == nil {
		t.Fatal("expected duplicate external path error")
	}
	if !engine.closed {
		t.Fatal("engine should be closed after invalid source")
	}
}

func TestPlayerBackendUpdatesExternalTracksWithoutReopeningVideo(t *testing.T) {
	engine := &fakePlayerEngine{tracks: []player.Track{{ID:1, Type:player.TrackAudio, Default:true}}}
	backend := NewPlayerBackendWithFactory(func(player.Options) (PlayerEngine, error) { return engine, nil })
	a := filepath.Join(t.TempDir(), "a.wav")
	b := filepath.Join(t.TempDir(), "b.wav")
	c := filepath.Join(t.TempDir(), "c.wav")
	if err := backend.Open(context.Background(), Source{VideoPath:"movie.mp4", AudioTracks:[]AudioTrackSource{
		{ID:"voice-a",Path:a,Revision:1},{ID:"voice-b",Path:b,Revision:1},
	}}); err != nil { t.Fatal(err) }
 	if err := backend.SelectAudioTrack("voice-a"); err != nil { t.Fatal(err) }
	if err := backend.UpdateAudioTracks([]AudioTrackSource{{ID: "voice-a", Path: a}, {ID: "voice-x", Path: a}}); err == nil {
		t.Fatal("expected duplicate external path update error")
	}
	videoOpenCount := engine.opened
	if err := backend.UpdateAudioTracks([]AudioTrackSource{
		{ID:"voice-a",Path:a,Revision:2},
		{ID:"voice-c",Path:c,Revision:1},
	}); err != nil { t.Fatal(err) }
	if engine.opened != videoOpenCount || engine.opened != "movie.mp4" {
		t.Fatalf("video was reopened or replaced: %q", engine.opened)
	}
	if len(engine.tracks) != 3 { t.Fatalf("tracks = %+v, want embedded + 2 external", engine.tracks) }
	paths := map[string]bool{}
	for _, track := range engine.tracks { if track.External { paths[track.ExternalFilename] = true } }
	if !paths[a] || !paths[c] || paths[b] { t.Fatalf("external tracks after update = %v", paths) }
	if engine.selected == 0 { t.Fatal("selected business track was not restored after replacement") }
	// Removing the currently selected business track must fall back to the
	// embedded/original track instead of leaving a stale libmpv track ID.
	if err := backend.UpdateAudioTracks([]AudioTrackSource{{ID:"voice-c",Path:c,Revision:1}}); err != nil {
		t.Fatal(err)
	}
	if engine.selected != 1 {
		t.Fatalf("selected track after deleting active voice = %d, want embedded track 1", engine.selected)
	}
	if len(engine.tracks) != 2 {
		t.Fatalf("tracks after deletion = %+v, want embedded + voice-c", engine.tracks)
	}
	if err := backend.Close(); err != nil { t.Fatal(err) }
}

func TestPlayerBackendCloseBeforeOpenPreventsLateInitialization(t *testing.T) {
	factoryCalled := false
	backend := NewPlayerBackendWithFactory(func(player.Options) (PlayerEngine, error) {
		factoryCalled = true
		return &fakePlayerEngine{}, nil
	})
	if err := backend.Close(); err != nil { t.Fatal(err) }
	err := backend.Open(context.Background(), Source{VideoPath:"movie.mp4"})
	if err == nil { t.Fatal("Open after Close should fail") }
	if factoryCalled { t.Fatal("engine factory ran after backend was closed") }
}

func TestPlayerBackendCloseSerializesWithInFlightOpen(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	engine := &fakePlayerEngine{openStarted:started, allowOpen:release}
	backend := NewPlayerBackendWithFactory(func(player.Options) (PlayerEngine, error) { return engine, nil })

	openDone := make(chan error, 1)
	go func() { openDone <- backend.Open(context.Background(), Source{VideoPath:"movie.mp4"}) }()
	<-started

	closeDone := make(chan error, 1)
	go func() { closeDone <- backend.Close() }()
	select {
	case err := <-closeDone:
		t.Fatalf("Close returned while Open was still using the engine: %v", err)
	case <-time.After(20 * time.Millisecond):
	}

	close(release)
	if err := <-openDone; err != nil { t.Fatalf("Open failed: %v", err) }
	if err := <-closeDone; err != nil { t.Fatalf("Close failed: %v", err) }
	if !engine.closed { t.Fatal("engine created by in-flight Open was leaked") }
}

func TestPlayerBackendForwardsStateChangeNotifications(t *testing.T) {
	engine := &fakePlayerEngine{}
	var options player.Options
	backend := NewPlayerBackendWithFactory(func(opts player.Options) (PlayerEngine, error) {
		options = opts
		return engine, nil
	})
	if err := backend.Open(context.Background(), Source{VideoPath:"movie.mp4"}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	off := backend.OnStateChange(func() { calls++ })
	options.OnStateChange()
	if calls != 1 {
		t.Fatalf("state change callbacks = %d, want 1", calls)
	}
	off()
	options.OnStateChange()
	if calls != 1 {
		t.Fatalf("callback fired after unregister: %d", calls)
	}
	if err := backend.Close(); err != nil {
		t.Fatal(err)
	}
}
