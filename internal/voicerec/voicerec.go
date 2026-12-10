// Package voicerec records a voice sample from the system's microphone.
// Its interface is implemented natively; see AGENTS.md.
package voicerec

// Recorder captures the default microphone into a WAV file.
//
//mygo:native
type Recorder interface {
	// Start begins recording to path. The file is written when Stop returns.
	Start(path string) error
	// Stop ends the recording and finalizes the WAV file.
	Stop() error
	// Level returns the current input level, from 0 to 1.
	Level() float64
	// Recording reports whether a recording is in progress.
	Recording() bool
}
