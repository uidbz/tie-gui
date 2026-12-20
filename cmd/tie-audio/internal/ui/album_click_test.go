package ui

import (
	"testing"

	"github.com/uidbz/tie/client"

	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/data"
	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/playback"
)

// appendBackend models pwplay's queue: Enqueue appends to the status playlist
// so the page's optimistic update reconciles instead of being wiped by the
// next status snapshot.
type appendBackend struct {
	*scriptBackend
}

func (b *appendBackend) Enqueue(urls ...string) error {
	b.mu.Lock()
	b.status.Playlist = append(b.status.Playlist, urls...)
	b.status.TotalTracks = len(b.status.Playlist)
	b.mu.Unlock()
	return nil
}

// Clicking a track in an album appends the whole release once and starts
// playback at the clicked track.
func TestAlbumTrackClickAppendsReleaseAndPlaysClicked(t *testing.T) {
	newTestApp(t)
	backend := &appendBackend{scriptBackend: &scriptBackend{status: playback.Status{
		CurrentTrack: -1,
	}}}
	q := newTestQueuePage(backend)
	cfg := client.DefaultConfig()
	cfg.FileHosts = map[string]client.FileHost{
		"default": {URL: "http://host:1162"},
	}
	cfg.DefaultFileHosts = []string{"default"}
	sess := &data.Session{Tie: client.NewTieClient(cfg), Backend: backend}
	b := &browsePage{transport: q.transport, queue: q}
	b.session.Store(sess)

	tracks := []data.Track{
		{Hash: "h1", Title: "One", AlbumUID: "A"},
		{Hash: "h2", Title: "Two", AlbumUID: "A"},
		{Hash: "h3", Title: "Three", AlbumUID: "A"},
	}
	if !b.playAlbumTrack(tracks, tracks[1]) {
		t.Fatal("playAlbumTrack returned false")
	}
	waitForCond(t, "queue append and jump", func() bool {
		return len(q.playlist) == 3 && backend.jumpCount() == 1
	})
	if backend.jumps[0] != 1 {
		t.Errorf("jump = %d, want 1 (clicked track)", backend.jumps[0])
	}

	// Clicking again must reuse the existing contiguous run, not duplicate it.
	if !b.playAlbumTrack(tracks, tracks[2]) {
		t.Fatal("second playAlbumTrack returned false")
	}
	waitForCond(t, "second jump", func() bool { return backend.jumpCount() == 2 })
	if len(q.playlist) != 3 {
		t.Errorf("queue = %v, want the existing three entries (no duplicate album)", q.playlist)
	}
	if backend.jumps[1] != 2 {
		t.Errorf("second jump = %d, want 2", backend.jumps[1])
	}
}
