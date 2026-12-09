package offline

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/uidbz/tie/client"
)

// --- write-back ---------------------------------------------------------------

func TestWritebackReplaysOfflineEdits(t *testing.T) {
	ctx := context.Background()
	fh := newFakeFilehost(t)
	remote := newRemote(t)
	fx := seedTree(t, remote, fh)
	store := openStore(t)

	sync := NewSync(remote, fh.host(), store)
	if err := sync.PinSubject(ctx, fx.tracks[0], KindSubject, "01.flac", nil); err != nil {
		t.Fatal(err)
	}
	if !store.HasWriteback() {
		t.Fatal("pin did not take a writeback baseline")
	}

	// Offline edits, straight against the mirror client:
	if _, err := store.Client.Add(fx.tracks[0], "tag", "offline-added"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Client.Delete(fx.tracks[0], "tag", "jazz"); err != nil {
		t.Fatal(err)
	}
	if err := store.Client.Set(fx.tracks[0], "rating", []string{"4"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Client.Add("tags", "all", "offline-added"); err != nil {
		t.Fatal(err)
	}
	if err := remote.RegisterFavorite("jazz"); err != nil { // star BEFORE baseline? no: after pin baseline
		t.Fatal(err)
	}
	if _, err := store.Client.Add("tags", "favorite", "jazz"); err != nil {
		t.Fatal(err)
	}

	sum, err := store.ApplyWriteback(ctx, remote)
	if err != nil {
		t.Fatalf("apply: %v (%s)", err, sum)
	}
	if sum.Applied < 4 {
		t.Fatalf("applied %d, want >= 4 (%s)", sum.Applied, sum)
	}

	row, err := remote.Get(fx.tracks[0])
	if err != nil {
		t.Fatal(err)
	}
	tags := strings.Join(row.Attributes["tag"], ",")
	if tags != "offline-added" {
		t.Fatalf("remote tags after writeback: %q", tags)
	}
	if got := client.RowFirst(row, "rating"); got != "4" {
		t.Fatalf("remote rating after writeback: %q", got)
	}
	tagsRow, err := remote.Get("tags")
	if err != nil {
		t.Fatal(err)
	}
	if !containsAll(tagsRow.Attributes["all"], "offline-added") {
		t.Fatalf("remote tag registry: %v", tagsRow.Attributes["all"])
	}
	if !containsAll(tagsRow.Attributes["favorite"], "jazz") {
		t.Fatalf("remote favorites: %v", tagsRow.Attributes["favorite"])
	}

	// A second apply is a no-op (the baseline moved).
	sum2, err := store.ApplyWriteback(ctx, remote)
	if err != nil || sum2.Applied != 0 {
		t.Fatalf("second apply: %s (%v)", sum2, err)
	}
}

func TestWritebackSkipsRemoteDeletedSubjects(t *testing.T) {
	ctx := context.Background()
	fh := newFakeFilehost(t)
	remote := newRemote(t)
	fx := seedTree(t, remote, fh)
	store := openStore(t)

	sync := NewSync(remote, fh.host(), store)
	if err := sync.PinSubject(ctx, fx.tracks[0], KindSubject, "01.flac", nil); err != nil {
		t.Fatal(err)
	}

	// The subject dies on the remote while we are away.
	row, err := remote.Get(fx.tracks[0])
	if err != nil {
		t.Fatal(err)
	}
	batch := remote.NewBatch()
	for rel, vals := range row.Attributes {
		for _, v := range vals {
			batch.Delete(fx.tracks[0], rel, v)
		}
	}
	if _, err := remote.Batch(batch); err != nil {
		t.Fatal(err)
	}

	// An offline edit to it must not resurrect it.
	if _, err := store.Client.Add(fx.tracks[0], "tag", "ghost"); err != nil {
		t.Fatal(err)
	}
	sum, err := store.ApplyWriteback(ctx, remote)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if sum.Skipped != 1 {
		t.Fatalf("skipped %d, want 1 (%s)", sum.Skipped, sum)
	}
	if _, err := remote.Get(fx.tracks[0]); err == nil {
		t.Fatal("writeback resurrected a remote-deleted subject")
	}
}

// --- playlist pins ------------------------------------------------------------

func TestPinPlaylistMirrorsTracksAndParents(t *testing.T) {
	ctx := context.Background()
	fh := newFakeFilehost(t)
	remote := newRemote(t)
	fx := seedTree(t, remote, fh)
	store := openStore(t)

	pl := mustHash(t, "playlist-mix")
	cueEntry := fx.tracks[2] + "#cue=0-1500"
	seed(t, remote, pl, map[string][]string{
		"name":                  {"Mix"},
		"tie-type":              {"playlist"},
		client.RelPlaylistTrack: {fx.tracks[0], fx.tracks[1], cueEntry},
	})

	sync := NewSync(remote, fh.host(), store)
	if err := sync.PinPlaylist(ctx, pl, "Mix", nil); err != nil {
		t.Fatal(err)
	}

	// Playlist, entries (cue fragment stripped) and the parent album row
	// all mirrored, with blobs.
	for _, key := range []string{pl, fx.tracks[0], fx.tracks[1], fx.tracks[2], fx.albumUID} {
		if _, err := store.Client.Get(key); err != nil {
			t.Fatalf("mirrored %s missing: %v", short(key), err)
		}
	}
	for _, h := range fx.tracks {
		if !store.Blobs.Exists(h) {
			t.Fatalf("track blob %s not downloaded", short(h))
		}
	}
	// The pin's closure keeps the tracks' thumbnails too.
	if !store.Blobs.Exists(fx.thumbOf[fx.tracks[0]]) {
		t.Fatal("thumbnail blob not downloaded")
	}

	est, err := sync.EstimatePlaylist(ctx, pl)
	if err != nil {
		t.Fatal(err)
	}
	if est.Files != 3 {
		t.Fatalf("estimate files %d, want 3", est.Files)
	}

	// Unpin prunes the playlist closure — including the parent album row —
	// but a second pin (the album) would keep it; test plain unpin here.
	if err := sync.Unpin(ctx, pl); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Client.Get(pl); err == nil {
		t.Fatal("playlist row survived the unpin")
	}
	for _, h := range fx.tracks {
		if store.Blobs.Exists(h) {
			t.Fatalf("track blob %s survived the unpin", short(h))
		}
	}
}

// --- garbage collection ---------------------------------------------------------

func TestGarbageCollectRemovesOrphans(t *testing.T) {
	dir := t.TempDir()
	fh := newFakeFilehost(t)
	remote := newRemote(t)
	fx := seedTree(t, remote, fh)

	// Store A: one pinned track (referenced blob + thumbnail). Opened
	// through the registry so the GC joins the same handle.
	a, err := acquireStore(dir, "A")
	if err != nil {
		t.Fatal(err)
	}
	defer releaseStore(dir, "A")
	syncA := NewSync(remote, fh.host(), a)
	if err := syncA.PinSubject(context.Background(), fx.tracks[0], KindSubject, "01.flac", nil); err != nil {
		t.Fatal(err)
	}

	// Store B: a pinned track whose collection later vanishes from the config.
	b, err := Open(dir, "B")
	if err != nil {
		t.Fatal(err)
	}
	syncB := NewSync(remote, fh.host(), b)
	if err := syncB.PinSubject(context.Background(), fx.tracks[1], KindSubject, "02.flac", nil); err != nil {
		t.Fatal(err)
	}
	b.Close()

	// A stray blob nothing references.
	blobs, err := OpenBlobs(filepath.Join(dir, "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	stray := mustHash(t, "stray-bytes")
	if err := blobs.PutBytes(stray, []byte("stray-bytes")); err != nil {
		t.Fatal(err)
	}

	removed, err := GarbageCollect(dir, []string{"A"})
	if err != nil {
		t.Fatal(err)
	}

	// Orphan store file (and its writeback sibling) gone.
	if _, err := os.Stat(filepath.Join(dir, "B.tie")); !os.IsNotExist(err) {
		t.Fatal("orphan store B.tie survived")
	}
	// B's blobs and the stray blob deleted; A's kept.
	if blobs.Exists(fx.tracks[1]) {
		t.Fatal("orphan store blob survived GC")
	}
	if blobs.Exists(stray) {
		t.Fatal("unreferenced blob survived GC")
	}
	if !blobs.Exists(fx.tracks[0]) || !blobs.Exists(fx.thumbOf[fx.tracks[0]]) {
		t.Fatal("referenced blobs were deleted by GC")
	}
	if removed < 2 {
		t.Fatalf("removed %d, want >= 2", removed)
	}
}

func TestGarbageCollectAbortsOnLockedStore(t *testing.T) {
	dir := t.TempDir()
	// A store for a valid collection that cannot open cleanly: a directory
	// in place of the .tie file makes Open fail → GC must abort, not delete.
	if err := os.MkdirAll(filepath.Join(dir, "locked.tie"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := GarbageCollect(dir, []string{"locked"}); err == nil {
		t.Fatal("GC should abort when a valid store cannot open")
	}
	if _, err := os.Stat(filepath.Join(dir, "locked.tie")); err != nil {
		t.Fatal("GC touched the unopenable store")
	}
}

// --- helpers -------------------------------------------------------------------

func containsAll(values []string, want ...string) bool {
	for _, w := range want {
		found := false
		for _, v := range values {
			if v == w {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func short(s string) string {
	if len(s) > 10 {
		return s[:10]
	}
	return s
}
