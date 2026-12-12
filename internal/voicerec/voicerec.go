// Package voicerec records a voice sample from the system microphone.
// Audio capture is provided by miniaudio through the malgo Go bindings.
package voicerec

// Recorder captures the default microphone into a WAV file.
type Recorder interface {
	// Start begins recording to path. The file is finalized when Stop returns.
	Start(path string) error
	// Stop ends the recording and finalizes the WAV file.
	Stop() error
	// Level returns the current input peak level, from 0 to 1.
	Level() float64
	// Recording reports whether a recording is in progress.
	Recording() bool
}
