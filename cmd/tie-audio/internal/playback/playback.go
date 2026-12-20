// Package playback defines the audio playback abstraction used by the UI and
// its concrete backends. audioRemote drives a pwplay-server over HTTP;
// localBackend plays on the device itself using pwplay's player engine
// (PipeWire on Linux, OpenSL ES on Android) behind the same interface.
package playback

// Status is a backend-agnostic snapshot of the player, polled by the transport
// bar. It mirrors the fields pwplay reports.
type Status struct {
	Playing bool
	Paused  bool
	Stopped bool
	// Buffering reports playback is running but the ring holds too little audio
	// to play smoothly — a track still streaming in or an underrun. The UI shows
	// a loading state instead of "playing" while it is true.
	Buffering     bool
	CurrentTrack  int      // index into Playlist, -1 when nothing is loaded
	CurrentFile   string   // backend's identifier for the current track
	Playlist      []string // ordered queue entries (URLs for the remote backend)
	TotalTracks   int
	Position      float64 // seconds into the current track
	TrackDuration float64 // seconds, 0 when unknown
	Volume        float64 // 0.0 silent … 1.0 default … 2.0 max
}

// PlaybackBackend controls a queue-based audio player. Implementations are not
// required to be safe for concurrent use; the session wraps them with
// Serialized, which enforces "one action at a time" no matter how many
// goroutines (transport poll, per-click actions, queue commits) call through.
type PlaybackBackend interface {
	// Enqueue appends tracks (stream URLs for the remote backend) to the queue.
	Enqueue(urls ...string) error
	// Insert adds tracks so the first lands at index `at` in the queue (clamped
	// to [0, len]); it appends when `at` is at or past the end.
	Insert(at int, urls ...string) error
	// Clear removes every track from the queue.
	Clear() error
	// Remove drops the queue item at index.
	Remove(index int) error
	// PlayAlbum replaces the whole queue with urls and starts playback.
	PlayAlbum(urls []string) error

	Play() error
	Pause() error
	Stop() error
	Next() error
	Previous() error
	// Jump plays the queue item at index.
	Jump(index int) error

	// Seek moves to an absolute position in seconds within the current track.
	Seek(sec float64) error
	// SeekRelative moves by an offset in seconds (negative rewinds).
	SeekRelative(sec float64) error
	// SetVolume sets the volume (0.0 silent, 1.0 default, 2.0 max).
	SetVolume(v float64) error

	// MoveItems relocates the queue range [from, from+count) to start at dst,
	// where dst is measured against the queue before the items are removed.
	MoveItems(from, count, dst int) error

	// Status returns a current snapshot for the transport bar.
	Status() (Status, error)
}
