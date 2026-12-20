package data

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/uidbz/tie/client"

	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/config"
	"github.com/uidbz/tie-gui/offline"
)

// writeTestEnvTieConfig writes a tie client config for the test-env (one
// collection "Main", namespace, credentials, filehost) and returns its path —
// the TieConfig value for a Session that talks to the test server.
func writeTestEnvTieConfig(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tie.toml")
	text := `Namespace = 'Collections'
DefaultCollection = 'Main'
TripleStoreURL = 'http://localhost:2161'
Username = 'defaultuser'
Password = 'defaultpassword'
DefaultFileHosts = ['default']

[FileHosts.default]
URL = 'http://localhost:2162'

[Collections.Main]
Collection = 'Main'
`
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestOfflinePinPlaybackIntegration runs the whole Bandcamp-style flow
// against the live tie test-env: import a fixture album as an audio-dir, pin
// it through the sync engine, then build an offline Session (no server
// needed) and open + resolve playback for the album from the mirror alone.
func TestOfflinePinPlaybackIntegration(t *testing.T) {
	requireTestEnv(t)

	tieCfgPath := writeTestEnvTieConfig(t)
	baseCfg := config.AppConfig{
		TieConfig:     tieCfgPath,
		TieCollection: "Main",
	}

	// Import the tagged FLAC fixtures as an audio-dir album, tagged so the
	// wall query finds it. Re-importing the same dest reconciles.
	src, err := filepath.Abs("testdata/archive-src")
	if err != nil {
		t.Fatal(err)
	}
	setup := NewSession(baseCfg)
	if c, ok := setup.Backend.(io.Closer); ok {
		defer c.Close()
	}
	host := setup.Host()
	if host.URL == "" {
		t.Fatal("test-env config carries no filehost")
	}
	if err := setup.Tie.ImportDir(src, host, "audio-dir", []string{"offlinesmoke"}, "/offline-smoke", client.TieType(0)); err != nil {
		t.Fatalf("seed import: %v", err)
	}
	// No teardown: re-importing the same dest reconciles (the other
	// integration tests leave their fixtures too — the test-env is disposable).

	// Online: find the album and pin it (mirror triples + blobs).
	mgr := offline.NewManager(t.TempDir())
	online := NewSessionWith(baseCfg, mgr)
	if online.Mirror == nil {
		t.Fatalf("offline mirror did not open: %v", online.OfflineErr)
	}
	albums, err := online.QueryAlbums([]string{"offlinesmoke"}, nil)
	if err != nil || len(albums) == 0 {
		t.Fatalf("finding seeded album: albums=%d err=%v", len(albums), err)
	}
	// The wall query returns everything tagged offlinesmoke — the seeded
	// dir plus any playlist a previous run left behind (the playlist this
	// test creates below is tagged the same). Pick the dir, not albums[0].
	var album Album
	found := false
	for _, a := range albums {
		if a.Kind == AlbumDir {
			album = a
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("seeded AlbumDir not among %d offlinesmoke albums", len(albums))
	}
	sync := online.OfflineSync()
	if sync == nil {
		t.Fatal("online session offers no sync")
	}
	var events int
	if err := sync.PinAlbum(context.Background(), album.UID, true, album.Title, func(offline.ProgressEvent) { events++ }); err != nil {
		t.Fatalf("pin album: %v", err)
	}
	if events == 0 {
		t.Fatal("pin reported no progress")
	}
	if pin, pinned, err := online.PinState(album.UID); err != nil || !pinned || !pin.Synced() {
		t.Fatalf("pin state after sync: pinned=%v synced=%v err=%v", pinned, pin.Synced(), err)
	}

	// Offline: a fresh session bound to the mirror — same manager, so the
	// direct-mode lock is shared, not re-taken.
	offlineCfg := baseCfg
	offlineCfg.Offline = true
	off := NewSessionWith(offlineCfg, mgr)
	if !off.OfflineMode() {
		t.Fatalf("offline session did not bind the mirror: %v", off.OfflineErr)
	}

	// The pinned wall feed finds the album offline.
	pinnedAlbums, err := off.PinnedAlbums()
	if err != nil {
		t.Fatalf("pinned albums: %v", err)
	}
	if len(pinnedAlbums) != 1 || pinnedAlbums[0].UID != album.UID {
		t.Fatalf("pinned albums = %d, want the one seeded album", len(pinnedAlbums))
	}

	// The album opens offline with its tagged tracks.
	tracks, err := off.AlbumTracks(album)
	if err != nil {
		t.Fatalf("offline AlbumTracks: %v", err)
	}
	if len(tracks) == 0 {
		t.Fatal("offline album has no tracks")
	}

	// Every track resolves to an existing local playback path, and the
	// registry round-trip (URL → queue key) maps back.
	for _, tr := range tracks {
		url := off.StreamURLForTrack(tr)
		if url == "" {
			t.Logf("track %q hash=%.10s trackMediaType=%q dbMediaType=%q blob=%v",
				tr.Title, tr.Hash, tr.MediaType, off.dbMediaType(tr.Hash), off.Mirror.Blobs.Exists(tr.Hash))
			t.Fatalf("no playback path for %q", tr.Title)
		}
		if _, err := os.Stat(url); err != nil {
			t.Fatalf("playback path %s: %v", url, err)
		}
		if key := TrackKeyFromURL(url); key != tr.Key() && key != tr.Hash {
			t.Fatalf("URL %s maps to key %q, want %q", url, key, tr.Key())
		}
		if _, err := off.fetchBlob(tr.Hash); err != nil {
			t.Fatalf("offline blob for %q: %v", tr.Title, err)
		}
	}

	// Unpin prunes: the blobs go, the pin is gone.
	if err := sync.Unpin(context.Background(), album.UID); err != nil {
		t.Fatalf("unpin: %v", err)
	}
	if _, pinned, _ := online.PinState(album.UID); pinned {
		t.Fatal("pin survived unpin")
	}
	for _, tr := range tracks {
		if online.Mirror.Blobs.Exists(tr.Hash) {
			t.Errorf("blob %s still in the mirror after unpin", fmt.Sprintf("%.8s", tr.Hash))
		}
	}

	// Playlists pin too: create one on the server from the fixture tracks,
	// pin it, and check the mirror holds the playlist row, its entries and
	// the track blobs; unpin prunes them again.
	hashes := make([]string, 0, len(tracks))
	for _, tr := range tracks {
		hashes = append(hashes, tr.Hash)
	}
	plUID, err := online.Tie.CreatePlaylist("offline-smoke-playlist", hashes, []string{"offlinesmoke"})
	if err != nil {
		t.Fatalf("create playlist: %v", err)
	}
	// The playlist subject outlives the test otherwise: every run would
	// leave one tagged offlinesmoke behind, and the wall query above would
	// pick one up as a second album. Delete it so the test-env stays clean.
	defer func() {
		if err := online.Tie.DeletePlaylist(plUID); err != nil {
			t.Logf("delete playlist: %v", err)
		}
	}()
	if err := sync.PinPlaylist(context.Background(), plUID, "offline-smoke-playlist", func(offline.ProgressEvent) {}); err != nil {
		t.Fatalf("pin playlist: %v", err)
	}
	if pin, pinned, err := online.PinState(plUID); err != nil || !pinned || !pin.Synced() {
		t.Fatalf("playlist pin state: pinned=%v synced=%v err=%v", pinned, pin.Synced(), err)
	}
	row, err := online.Mirror.Client.Get(plUID)
	if err != nil {
		t.Fatalf("mirror playlist row: %v", err)
	}
	if got := client.PlaylistTracks(row); len(got) != len(hashes) {
		t.Fatalf("mirror playlist entries = %d, want %d", len(got), len(hashes))
	}
	for _, h := range hashes {
		if !online.Mirror.Blobs.Exists(h) {
			t.Errorf("playlist track blob %.8s missing from the mirror", h)
		}
	}
	if err := sync.Unpin(context.Background(), plUID); err != nil {
		t.Fatalf("unpin playlist: %v", err)
	}
	for _, h := range hashes {
		if online.Mirror.Blobs.Exists(h) {
			t.Errorf("blob %.8s still in the mirror after playlist unpin", h)
		}
	}
}
