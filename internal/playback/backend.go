// Package playback owns DubMan's media-session lifecycle.
//
// All media playback (video and standalone audio auditions) uses PlayerBackend
// and the same libmpv engine implementation.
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


