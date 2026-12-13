package playback

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"DubMan/player"
)

// AudioTrackSource is a DubMan-owned audio asset attached to the video session.
// ID is a stable business identifier; libmpv track IDs are resolved per media session.
type AudioTrackSource struct {
	ID       string
	Path     string
	Revision int64
}

type audioTrackRef struct {
	path     string
	revision int64
}

// PlayerEngine is the narrow part of player.Player used by PlayerBackend.
// Keeping this seam small makes track lifecycle and clock behavior testable.
type PlayerEngine interface {
	Open(string, ...player.OpenOptions) error
	Play() error
	Pause() error
	Stop() error
	Seek(time.Duration) error
	SetVolume(float64) error
	SetMuted(bool) error
	SetSpeed(float64) error
	Snapshot() player.Snapshot
	AudioTracks() []player.Track
	AddAudioFile(string) error
	RemoveAudioTrack(int64) error
	SelectAudioTrack(int64) error
	DisableAudioTrack() error
	Close() error
}

// PlayerBackend drives video, embedded audio and external DubMan audio tracks
// through one libmpv instance. It never creates a second audio clock.
type PlayerBackend struct {
	mu        sync.RWMutex
	trackOpMu sync.Mutex
	closed    bool

	newEngine func(player.Options) (PlayerEngine, error)
	engine    PlayerEngine
	tracks    map[string]audioTrackRef // business track ID -> absolute file path + content revision
	selectedTrack string
	volume    float64
	muted     bool
	onEnd     func()
	nextEndID uint64
	activeEndID uint64
	onStateChange func()
	nextStateChangeID uint64
	activeStateChangeID uint64
}

var _ Backend = (*PlayerBackend)(nil)

func NewPlayerBackend() *PlayerBackend {
	return NewPlayerBackendWithFactory(func(opts player.Options) (PlayerEngine, error) {
		return player.New(opts)
	})
}

// NewPlayerBackendWithFactory allows deterministic tests without loading libmpv.
func NewPlayerBackendWithFactory(factory func(player.Options) (PlayerEngine, error)) *PlayerBackend {
	if factory == nil {
		factory = func(opts player.Options) (PlayerEngine, error) { return player.New(opts) }
	}
	return &PlayerBackend{newEngine: factory, tracks: make(map[string]audioTrackRef), volume: 1}
}

func (b *PlayerBackend) Open(ctx context.Context, source Source) error {
	b.trackOpMu.Lock()
	defer b.trackOpMu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}
	mediaPath := source.VideoPath
	if mediaPath == "" {
		mediaPath = source.AudioPath
	}
	if mediaPath == "" {
		return errors.New("播放源缺少媒体路径")
	}
	if source.VideoPath == "" && len(source.AudioTracks) > 0 {
		return errors.New("纯音频播放不能挂载外部视频音轨")
	}

	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return errors.New("播放器后端已经关闭")
	}
	if b.engine != nil {
		b.mu.Unlock()
		return errors.New("播放器后端已经打开")
	}
	factory := b.newEngine
	volume, muted := b.volume, b.muted
	b.mu.Unlock()

	engine, err := factory(player.Options{
		Volume: 100,
		OnEndFile: func(err error) {
			b.mu.RLock()
			fn := b.onEnd
			b.mu.RUnlock()
			if fn != nil && err == nil {
				// libmpv may invoke OnEndFile from its event loop. Closing the
				// Player from that callback must happen on another goroutine.
				go fn()
			}
		},
		OnStateChange: func() {
			b.mu.RLock()
			fn := b.onStateChange
			b.mu.RUnlock()
			if fn != nil {
				fn()
			}
		},
	})
	if err != nil {
		return fmt.Errorf("创建媒体播放器失败：%w", err)
	}
	closeOnError := func(err error) error {
		_ = engine.Close()
		return err
	}
	if err := ctx.Err(); err != nil {
		return closeOnError(err)
	}
	if err := engine.Open(mediaPath, player.OpenOptions{Paused: true}); err != nil {
		return closeOnError(fmt.Errorf("打开视频失败：%w", err))
	}

	paths := make(map[string]audioTrackRef, len(source.AudioTracks))
	pathOwners := make(map[string]string, len(source.AudioTracks))
	for _, track := range source.AudioTracks {
		if track.ID == "" || track.Path == "" {
			return closeOnError(errors.New("配音音轨缺少 ID 或文件路径"))
		}
		abs, err := filepath.Abs(track.Path)
		if err != nil {
			return closeOnError(fmt.Errorf("解析配音音轨路径失败：%w", err))
		}
		if _, exists := paths[track.ID]; exists {
			return closeOnError(fmt.Errorf("配音音轨 ID 重复：%s", track.ID))
		}
		if owner, exists := pathOwners[abs]; exists {
			return closeOnError(fmt.Errorf("配音音轨 %s 与 %s 指向同一文件，无法可靠映射 libmpv 音轨", owner, track.ID))
		}
		pathOwners[abs] = track.ID
		paths[track.ID] = audioTrackRef{path: abs, revision: track.Revision}
	}
	for _, track := range source.AudioTracks {
		if err := ctx.Err(); err != nil {
			return closeOnError(err)
		}
		if err := engine.AddAudioFile(paths[track.ID].path); err != nil {
			return closeOnError(fmt.Errorf("添加配音音轨 %s 失败：%w", track.ID, err))
		}
	}
	if err := ctx.Err(); err != nil {
		return closeOnError(err)
	}
	if err := engine.SetVolume(volume * 100); err != nil {
		return closeOnError(err)
	}
	if err := engine.SetMuted(muted); err != nil {
		return closeOnError(err)
	}

	// Close and Open share trackOpMu. A concurrent Stop either marks this
	// backend closed before Open begins, or waits here and closes the newly
	// published engine immediately after Open finishes.
	b.mu.Lock()
	if b.closed || ctx.Err() != nil {
		b.mu.Unlock()
		if err := ctx.Err(); err != nil {
			return closeOnError(err)
		}
		return closeOnError(errors.New("播放器后端已经关闭"))
	}
	b.engine = engine
	b.tracks = paths
	b.mu.Unlock()
	return nil
}

func (b *PlayerBackend) Player() *player.Player {
	b.mu.RLock()
	p := b.engine
	b.mu.RUnlock()
	if native, ok := p.(*player.Player); ok { return native }
	return nil
}

func (b *PlayerBackend) engineSnapshot() PlayerEngine {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.engine
}

func (b *PlayerBackend) Play() error {
	b.trackOpMu.Lock()
	defer b.trackOpMu.Unlock()
	if p := b.engineSnapshot(); p != nil {
		return p.Play()
	}
	return errors.New("播放器未打开")
}

func (b *PlayerBackend) Pause() error {
	b.trackOpMu.Lock()
	defer b.trackOpMu.Unlock()
	if p := b.engineSnapshot(); p != nil {
		return p.Pause()
	}
	return nil
}

func (b *PlayerBackend) Stop() error {
	b.trackOpMu.Lock()
	defer b.trackOpMu.Unlock()
	if p := b.engineSnapshot(); p != nil {
		return p.Stop()
	}
	return nil
}

func (b *PlayerBackend) SeekNS(ns int64) error {
	b.trackOpMu.Lock()
	defer b.trackOpMu.Unlock()
	if p := b.engineSnapshot(); p != nil {
		return p.Seek(time.Duration(ns))
	}
	return nil
}

func (b *PlayerBackend) PositionNS() int64 {
	if p := b.engineSnapshot(); p != nil {
		return int64(p.Snapshot().Position)
	}
	return 0
}

func (b *PlayerBackend) DurationNS() int64 {
	if p := b.engineSnapshot(); p != nil {
		return int64(p.Snapshot().Duration)
	}
	return 0
}

func (b *PlayerBackend) SetVolume(volume float64) error {
	if volume < 0 {
		volume = 0
	}
	if volume > 1 {
		volume = 1
	}
	b.trackOpMu.Lock()
	defer b.trackOpMu.Unlock()
	b.mu.Lock()
	b.volume = volume
	p := b.engine
	b.mu.Unlock()
	if p != nil {
		return p.SetVolume(volume * 100)
	}
	return nil
}

func (b *PlayerBackend) SetMuted(muted bool) error {
	b.trackOpMu.Lock()
	defer b.trackOpMu.Unlock()
	b.mu.Lock()
	b.muted = muted
	p := b.engine
	b.mu.Unlock()
	if p != nil {
		return p.SetMuted(muted)
	}
	return nil
}

func (b *PlayerBackend) SetRate(rate float64) error {
	if rate < 0.5 || rate > 2 {
		return fmt.Errorf("播放倍率超出范围：%.3f", rate)
	}
	b.trackOpMu.Lock()
	defer b.trackOpMu.Unlock()
	if p := b.engineSnapshot(); p != nil {
		return p.SetSpeed(rate)
	}
	return nil
}

func (b *PlayerBackend) OnStateChange(fn func()) (off func()) {
	b.trackOpMu.Lock()
	defer b.trackOpMu.Unlock()
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return func() {}
	}
	b.nextStateChangeID++
	id := b.nextStateChangeID
	b.activeStateChangeID = id
	b.onStateChange = fn
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		if b.activeStateChangeID == id {
			b.onStateChange = nil
			b.activeStateChangeID = 0
		}
		b.mu.Unlock()
	}
}

func (b *PlayerBackend) OnEnd(fn func()) (off func()) {
	b.trackOpMu.Lock()
	defer b.trackOpMu.Unlock()
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return func() {}
	}
	b.nextEndID++
	id := b.nextEndID
	b.activeEndID = id
	b.onEnd = fn
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		if b.activeEndID == id {
			b.onEnd = nil
			b.activeEndID = 0
		}
		b.mu.Unlock()
	}
}

// SelectAudioTrack switches audio without reopening the video or resetting its clock.
// An empty ID selects the video's embedded default audio track.
func (b *PlayerBackend) SelectAudioTrack(id string) error {
	b.trackOpMu.Lock()
	defer b.trackOpMu.Unlock()
	return b.selectAudioTrackLocked(id)
}

func (b *PlayerBackend) selectAudioTrackLocked(id string) error {
	p := b.engineSnapshot()
	if p == nil {
		return errors.New("播放器未打开")
	}
	if id == "" || id == "original" {
		tracks := p.AudioTracks()
		for _, track := range tracks {
			if !track.External && track.Default {
				if err := p.SelectAudioTrack(track.ID); err != nil { return err }
				b.mu.Lock(); b.selectedTrack = "original"; b.mu.Unlock()
				return nil
			}
		}
		for _, track := range tracks {
			if !track.External {
				if err := p.SelectAudioTrack(track.ID); err != nil { return err }
				b.mu.Lock(); b.selectedTrack = "original"; b.mu.Unlock()
				return nil
			}
		}
		if err := p.DisableAudioTrack(); err != nil { return err }
		b.mu.Lock(); b.selectedTrack = "original"; b.mu.Unlock()
		return nil
	}

	b.mu.RLock()
	trackRef, ok := b.tracks[id]
	b.mu.RUnlock()
	if !ok {
		return fmt.Errorf("找不到配音音轨：%s", id)
	}
	track, err := waitExternalTrack(p, trackRef.path, 3*time.Second)
	if err != nil {
		return fmt.Errorf("选择配音音轨 %s 失败：%w", id, err)
	}
	if err := p.SelectAudioTrack(track.ID); err != nil {
		return err
	}
	b.mu.Lock()
	b.selectedTrack = id
	b.mu.Unlock()
	return nil
}

// UpdateAudioTracks applies additions, removals and file revisions without reopening the video.
// The business IDs remain stable while libmpv track IDs are resolved from each live track-list.
func (b *PlayerBackend) UpdateAudioTracks(sources []AudioTrackSource) error {
	next := make(map[string]audioTrackRef, len(sources))
	pathOwners := make(map[string]string, len(sources))
	for _, source := range sources {
		if source.ID == "" || source.Path == "" {
			return errors.New("配音音轨缺少 ID 或文件路径")
		}
		abs, err := filepath.Abs(source.Path)
		if err != nil {
			return fmt.Errorf("解析配音音轨路径失败：%w", err)
		}
		if _, exists := next[source.ID]; exists {
			return fmt.Errorf("配音音轨 ID 重复：%s", source.ID)
		}
		if owner, exists := pathOwners[abs]; exists {
			return fmt.Errorf("配音音轨 %s 与 %s 指向同一文件，无法可靠映射 libmpv 音轨", owner, source.ID)
		}
		pathOwners[abs] = source.ID
		next[source.ID] = audioTrackRef{path: abs, revision: source.Revision}
	}

	b.trackOpMu.Lock()
	defer b.trackOpMu.Unlock()
	p := b.engineSnapshot()
	if p == nil {
		return errors.New("播放器未打开")
	}
	b.mu.RLock()
	current := make(map[string]audioTrackRef, len(b.tracks))
	for id, ref := range b.tracks { current[id] = ref }
	selected := b.selectedTrack
	b.mu.RUnlock()

	// Remove stale or replaced external tracks first. Wait until libmpv's
	// track-list confirms each removal before adding a replacement.
	for id, old := range current {
		fresh, exists := next[id]
		if exists && fresh == old { continue }
		track, err := waitExternalTrack(p, old.path, 3*time.Second)
		if err != nil {
			return fmt.Errorf("定位待移除配音音轨 %s 失败：%w", id, err)
		}
		if err := p.RemoveAudioTrack(track.ID); err != nil {
			return fmt.Errorf("移除配音音轨 %s 失败：%w", id, err)
		}
		if err := waitTrackRemoval(p, track.ID, 3*time.Second); err != nil {
			return fmt.Errorf("等待配音音轨 %s 移除失败：%w", id, err)
		}
		b.mu.Lock()
		delete(b.tracks, id)
		b.mu.Unlock()
	}

	for _, source := range sources {
		fresh := next[source.ID]
		old, exists := current[source.ID]
		if exists && old == fresh { continue }
		if err := p.AddAudioFile(fresh.path); err != nil {
			return fmt.Errorf("添加配音音轨 %s 失败：%w", source.ID, err)
		}
		b.mu.Lock()
		b.tracks[source.ID] = fresh
		b.mu.Unlock()
	}

	if selected != "" && selected != "original" {
		if _, exists := next[selected]; exists {
			return b.selectAudioTrackLocked(selected)
		}
	}
	// Reassert the embedded/default selection after audio-add: when the source
	// video has no embedded audio, libmpv's "auto" mode may select a new external
	// track, which must not silently override an explicit original/muted choice.
	return b.selectAudioTrackLocked("original")
}

func waitExternalTrack(p PlayerEngine, path string, timeout time.Duration) (player.Track, error) {
	deadline := time.Now().Add(timeout)
	for {
		for _, track := range p.AudioTracks() {
			if track.External && sameTrackPath(track.ExternalFilename, path) {
				return track, nil
			}
		}
		if time.Now().After(deadline) { break }
		time.Sleep(20 * time.Millisecond)
	}
	return player.Track{}, fmt.Errorf("外部音轨尚未出现在 track-list：%s", path)
}

func waitTrackRemoval(p PlayerEngine, id int64, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		found := false
		for _, track := range p.AudioTracks() {
			if track.ID == id { found = true; break }
		}
		if !found { return nil }
		if time.Now().After(deadline) { break }
		time.Sleep(20 * time.Millisecond)
	}
	return fmt.Errorf("libmpv 仍报告音轨 ID %d", id)
}

func sameTrackPath(a, b string) bool {
	aa, errA := filepath.Abs(strings.TrimSpace(a))
	bb, errB := filepath.Abs(strings.TrimSpace(b))
	return errA == nil && errB == nil && filepath.Clean(aa) == filepath.Clean(bb)
}

func (b *PlayerBackend) Close() error {
	b.trackOpMu.Lock()
	defer b.trackOpMu.Unlock()
	b.mu.Lock()
	b.closed = true
	p := b.engine
	b.engine = nil
	b.tracks = make(map[string]audioTrackRef)
	b.selectedTrack = ""
	b.onEnd = nil
	b.activeEndID = 0
	b.onStateChange = nil
	b.activeStateChangeID = 0
	b.mu.Unlock()
	if p != nil {
		return p.Close()
	}
	return nil
}
