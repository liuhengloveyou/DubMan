// Package player provides DubMan's self-owned libmpv media player.
//
// The package is intentionally independent from DubMan's editing and dubbing
// domain. It knows about media files, playback state, render surfaces and
// media tracks; it does not know about projects, dialogue, speakers, takes or
// timeline clips. The application may embed View in a MyGo scene graph while
// controlling playback through Player.
//
// Player methods are safe to call from any goroutine. Snapshot and track
// accessors return copies. Callbacks are invoked without internal locks held.
// Close releases the render context before destroying the underlying mpv
// handle. The libmpv shared library is loaded dynamically at runtime.
package player
