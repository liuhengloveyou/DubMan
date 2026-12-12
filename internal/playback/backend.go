// Package playback owns DubMan's media-session lifecycle.
//
// Project video playback uses PlayerBackend so the video, embedded audio and
// selectable external voice tracks share one libmpv clock. AudioBackend is
// reserved for standalone sample auditions.
package playback

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/egoist/mygo/audio"
)

// Source describes one playback session.
type Source struct {
	// AudioPath is used only by the standalone sample-audition backend.
	AudioPath string
	// VideoPath opens the master media session; AudioTracks are attached to it.
	VideoPath string
	AudioTracks []AudioTrackSource
	SelectedAudioTrack string
	// StartPaused opens the session on its first frame without starting playback.
	StartPaused bool
	DurationNS int64
}

// Backend is the lifecycle contract shared by the video player and the
// standalone audition player.
type Backend interface {
	Open(ctx context.Context, source Source) error
	Play() error
	Pause() error
	Stop() error
	SeekNS(positionNS int64) error
	PositionNS() int64
	DurationNS() int64
	SetVolume(volume float64) error
	SetMuted(muted bool) error
	SetRate(rate float64) error
	// OnEnd registers a callback for natural playback completion.
	OnEnd(fn func()) (off func())
	Close() error
}

// AudioBackend uses mygo's audio.Player for standalone sample audition.
// It is deliberately separate from the video PlayerBackend, so auditioning a
// TTS/VC sample never destroys or replaces the project's video session.
type AudioBackend struct {
	opMu   sync.Mutex
	mu     sync.RWMutex
	player *audio.Player
	volume float64
	muted  bool
	closed bool
}

var _ Backend = (*AudioBackend)(nil)

func NewAudioBackend() *AudioBackend {
	return &AudioBackend{volume: 1}
}

// Player exposes the underlying audition player for UI state mirroring only.
// Playback control must go through Controller.
func (b *AudioBackend) Player() *audio.Player {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.player
}

func (b *AudioBackend) Open(ctx context.Context, source Source) error {
	b.opMu.Lock()
	defer b.opMu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}
	if source.AudioPath == "" {
		return errors.New("播放源缺少音频路径")
	}

	b.mu.RLock()
	closed := b.closed
	alreadyOpen := b.player != nil
	volume, muted := b.volume, b.muted
	b.mu.RUnlock()
	if closed {
		return errors.New("试听播放器已经关闭")
	}
	if alreadyOpen {
		return errors.New("试听播放器已经打开")
	}

	f, err := os.Open(source.AudioPath)
	if err != nil {
		return err
	}
	p, err := audio.OpenStream(f)
	if err != nil {
		_ = f.Close()
		return err
	}
	if err := ctx.Err(); err != nil {
		p.Close()
		return err
	}
	if muted {
		volume = 0
	}
	p.SetVolume(volume)

	b.mu.Lock()
	if b.closed || ctx.Err() != nil {
		b.mu.Unlock()
		p.Close()
		if err := ctx.Err(); err != nil {
			return err
		}
		return errors.New("试听播放器已经关闭")
	}
	b.player = p
	b.mu.Unlock()
	return nil
}

func (b *AudioBackend) Play() error {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.player == nil {
		return errors.New("播放器未打开")
	}
	b.player.Play()
	return nil
}

func (b *AudioBackend) Pause() error {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.player != nil {
		b.player.Pause()
	}
	return nil
}

func (b *AudioBackend) Stop() error {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.player != nil {
		b.player.Stop()
	}
	return nil
}

func (b *AudioBackend) SeekNS(positionNS int64) error {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.player != nil {
		b.player.Seek(time.Duration(positionNS))
	}
	return nil
}

func (b *AudioBackend) PositionNS() int64 {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.player == nil {
		return 0
	}
	return int64(b.player.Position())
}

func (b *AudioBackend) DurationNS() int64 {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.player == nil {
		return 0
	}
	return int64(b.player.Duration())
}

func (b *AudioBackend) SetVolume(volume float64) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.volume = volume
	b.applyVolumeLocked()
	return nil
}

func (b *AudioBackend) SetMuted(muted bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.muted = muted
	b.applyVolumeLocked()
	return nil
}

// SetRate controls the speed of a standalone audition without changing pitch.
func (b *AudioBackend) SetRate(rate float64) error {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.player == nil {
		return nil
	}
	if rate < 0.98 {
		rate = 0.98
	}
	if rate > 1.02 {
		rate = 1.02
	}
	b.player.SetPreservesPitch(true).SetSpeed(rate)
	return nil
}

func (b *AudioBackend) applyVolumeLocked() {
	if b.player == nil {
		return
	}
	volume := b.volume
	if b.muted {
		volume = 0
	}
	b.player.SetVolume(volume)
}

func (b *AudioBackend) OnEnd(fn func()) func() {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.player == nil {
		return func() {}
	}
	// Do not close the audio player from inside its own completion callback.
	return b.player.OnEnd(func() {
		if fn != nil {
			go fn()
		}
	})
}

func (b *AudioBackend) Close() error {
	b.opMu.Lock()
	defer b.opMu.Unlock()

	b.mu.Lock()
	b.closed = true
	p := b.player
	b.player = nil
	b.mu.Unlock()
	if p != nil {
		p.Close()
	}
	return nil
}
