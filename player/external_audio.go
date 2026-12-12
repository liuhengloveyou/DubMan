package player

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// AddAudioFile adds an external audio file to the currently opened media.
//
// The file is added through libmpv's audio-add command. The new track becomes
// visible in AudioTracks after libmpv publishes its track-list update; callers
// should observe Player state changes rather than assuming the track snapshot
// is updated before this method returns. Existing audio selection is retained
// when an audio track is already selected.
func (p *Player) AddAudioFile(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return errors.New("player: audio file path is empty")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("player: resolve audio file path: %w", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return fmt.Errorf("player: stat audio file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("player: audio source is not a regular file: %s", abs)
	}
	return p.changeTracks(func() error {
		return p.client.Command("audio-add", abs, "auto")
	}, false)
}

// RemoveAudioTrack removes an external audio track from the current media.
//
// Only external audio tracks can be removed. Embedded tracks belong to the
// source video and can only be deselected with DisableAudioTrack.
func (p *Player) RemoveAudioTrack(id int64) error {
	if id <= 0 {
		return errors.New("player: invalid audio track id")
	}
	var found bool
	for _, track := range p.AudioTracks() {
		if track.ID == id && track.External {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("player: external audio track %d not found", id)
	}
	return p.changeTracks(func() error {
		return p.client.Command("audio-remove", strconv.FormatInt(id, 10))
	}, false)
}
