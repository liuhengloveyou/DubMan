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
	ID   string
	Path string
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
	SelectAudioTrack(int64) error
	DisableAudioTrack() error
	Close() error
}

// PlayerBackend drives video, embedded audio and external DubMan audio tracks
// through one libmpv instance. It never creates a second audio clock.
type PlayerBackend struct {
	mu sync.RWMutex

	newEngine func(player.Options) (PlayerEngine, error)
	engine    PlayerEngine
	tracks    map[string]string // business track ID -> absolute file path
	volume    float64
	muted     bool
	onEnd     func()
	nextEndID uint64
	activeEndID uint64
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
	return &PlayerBackend{newEngine: factory, tracks: make(map[string]string), volume: 1}
}

func (b *PlayerBackend) Open(ctx context.Context, source Source) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if source.VideoPath == "" {
		return errors.New("播放源缺少视频路径")
	}

	b.mu.Lock()
	if b.engine != nil {
		b.mu.Unlock()
		return errors.New("播放器后端已经打开")
	}
	factory := b.newEngine
	b.mu.Unlock()

	engine, err := factory(player.Options{
		Volume: 100,
		OnEndFile: func(err error) {
			b.mu.RLock()
			fn := b.onEnd
			b.mu.RUnlock()
			if fn != nil && err == nil {
				fn()
			}
		},
	})
	if err != nil {
		return fmt.Errorf("创建媒体播放器失败：%w", err)
	}
	if err := ctx.Err(); err != nil {
		_ = engine.Close()
		return err
	}
	if err := engine.Open(source.VideoPath, player.OpenOptions{Paused: true}); err != nil {
		_ = engine.Close()
		return fmt.Errorf("打开视频失败：%w", err)
	}

	paths := make(map[string]string, len(source.AudioTracks))
	for _, track := range source.AudioTracks {
		if track.ID == "" || track.Path == "" {
			_ = engine.Close()
			return errors.New("配音音轨缺少 ID 或文件路径")
		}
		abs, err := filepath.Abs(track.Path)
		if err != nil {
			_ = engine.Close()
			return fmt.Errorf("解析配音音轨路径失败：%w", err)
		}
		if _, exists := paths[track.ID]; exists {
			_ = engine.Close()
			return fmt.Errorf("配音音轨 ID 重复：%s", track.ID)
		}
		paths[track.ID] = abs
	}
	for _, track := range source.AudioTracks {
		path := paths[track.ID]
		if err := ctx.Err(); err != nil {
			_ = engine.Close()
			return err
		}
		if err := engine.AddAudioFile(path); err != nil {
			_ = engine.Close()
			return fmt.Errorf("添加配音音轨 %s 失败：%w", track.ID, err)
		}
	}

	b.mu.Lock()
	b.engine = engine
	b.tracks = paths
	volume, muted := b.volume, b.muted
	b.mu.Unlock()
	if err := engine.SetVolume(volume * 100); err != nil {
		_ = b.Close()
		return err
	}
	if err := engine.SetMuted(muted); err != nil {
		_ = b.Close()
		return err
	}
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
	if p := b.engineSnapshot(); p != nil {
		return p.Play()
	}
	return errors.New("播放器未打开")
}
func (b *PlayerBackend) Pause() error {
	if p := b.engineSnapshot(); p != nil {
		return p.Pause()
	}
	return nil
}
func (b *PlayerBackend) Stop() error {
	if p := b.engineSnapshot(); p != nil {
		return p.Stop()
	}
	return nil
}
func (b *PlayerBackend) SeekNS(ns int64) error {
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
	if p := b.engineSnapshot(); p != nil {
		return p.SetSpeed(rate)
	}
	return nil
}
func (b *PlayerBackend) OnEnd(fn func()) (off func()) {
	b.mu.Lock()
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
	p := b.engineSnapshot()
	if p == nil {
		return errors.New("播放器未打开")
	}
	if id == "" || id == "original" {
		for _, track := range p.AudioTracks() {
			if !track.External && track.Default {
				return p.SelectAudioTrack(track.ID)
			}
		}
		for _, track := range p.AudioTracks() {
			if !track.External {
				return p.SelectAudioTrack(track.ID)
			}
		}
		return p.DisableAudioTrack()
	}

	b.mu.RLock()
	path, ok := b.tracks[id]
	b.mu.RUnlock()
	if !ok {
		return fmt.Errorf("找不到配音音轨：%s", id)
	}
	abs, _ := filepath.Abs(path)
	for _, track := range p.AudioTracks() {
		if track.External && sameTrackPath(track.ExternalFilename, abs) {
			return p.SelectAudioTrack(track.ID)
		}
	}
	// libmpv publishes track-list asynchronously after audio-add. Do not guess
	// IDs; wait for the observed track-list to contain the exact external file.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		for _, track := range p.AudioTracks() {
			if track.External && sameTrackPath(track.ExternalFilename, abs) {
				return p.SelectAudioTrack(track.ID)
			}
		}
	}
	return fmt.Errorf("播放器尚未发布配音音轨：%s", id)
}

func sameTrackPath(a, b string) bool {
	aa, errA := filepath.Abs(strings.TrimSpace(a))
	bb, errB := filepath.Abs(strings.TrimSpace(b))
	return errA == nil && errB == nil && filepath.Clean(aa) == filepath.Clean(bb)
}

func (b *PlayerBackend) Close() error {
	b.mu.Lock()
	p := b.engine
	b.engine = nil
	b.tracks = make(map[string]string)
	b.mu.Unlock()
	if p != nil {
		return p.Close()
	}
	return nil
}
