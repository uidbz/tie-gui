package offline

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/uidbz/tie/client"
	"github.com/uidbz/tie/metadata"
)

// --- fake filehost -----------------------------------------------------------

type fakeFilehost struct {
	server *httptest.Server
	blobs  map[string][]byte
}

func newFakeFilehost(t *testing.T) *fakeFilehost {
	t.Helper()
	f := &fakeFilehost{blobs: map[string][]byte{}}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hash := strings.Trim(r.URL.Path, "/")
		blob, ok := f.blobs[hash]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodGet {
			w.Write(blob)
		}
	}))
	t.Cleanup(f.server.Close)
	return f
}

// add stores content on the fake host and returns its content hash.
func (f *fakeFilehost) add(t *testing.T, content string) string {
	t.Helper()
	hash, err := metadata.HashReader(strings.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	f.blobs[hash] = []byte(content)
	return hash
}

func (f *fakeFilehost) host() client.FileHost {
	return client.FileHost{URL: f.server.URL}
}

// --- remote fixture ----------------------------------------------------------

func mustHash(t *testing.T, s string) string {
	t.Helper()
	h, err := metadata.HashReader(strings.NewReader(s))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// newRemote opens a direct-mode .tie as the "server" side of the sync tests.
func newRemote(t *testing.T) *client.TieClient {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, "images.tie")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	tc := client.NewTieClient(client.Config{
		Namespace:         "",
		Collection:        "images",
		DefaultCollection: "images",
		TripleStoreFile:   file,
		ReverseRelations:  []string{"tag", "path", "parent", "tie-type", "version-of", "member-of"},
	})
	t.Cleanup(func() { tc.Close() })
	return tc
}

func seed(t *testing.T, tc *client.TieClient, key string, rels map[string][]string) {
	t.Helper()
	batch := tc.NewBatch()
	for rel, vals := range rels {
		for _, v := range vals {
			batch.Add(key, rel, v)
		}
	}
	if _, err := tc.Batch(batch); err != nil {
		t.Fatalf("seed %s: %v", key, err)
	}
}

// seedTree builds:
//
//	/music/album      (dir)
//	  01.flac 02.flac  (tag jazz, thumbnail relations)
//	  album.zip        (audio-archive blob)
//	/music/album/cd2  (dir)
//	  03.flac          (tag jazz)
//
// and returns the album dir UID plus per-file info.
type treeFixture struct {
	albumUID string
	tracks   []string // all three audio hashes
	archive  string
	thumbOf  map[string]string
}

func seedTree(t *testing.T, remote *client.TieClient, fh *fakeFilehost) treeFixture {
	t.Helper()
	music := mustHash(t, "dir-music")
	album := mustHash(t, "dir-album")
	cd2 := mustHash(t, "dir-album-cd2")

	seed(t, remote, music, map[string][]string{
		"path": {"/music"}, "tie-type": {"directory"},
	})
	seed(t, remote, album, map[string][]string{
		"path": {"/music/album"}, "tie-type": {"directory"}, "parent": {music},
		"name": {"Blue Train"}, "album": {"Blue Train"}, "album-artist": {"GV"},
	})
	seed(t, remote, cd2, map[string][]string{
		"path": {"/music/album/cd2"}, "tie-type": {"directory"}, "parent": {album},
		"name": {"cd2"},
	})

	fx := treeFixture{albumUID: album, thumbOf: map[string]string{}}
	track := func(name, parent, path string) string {
		hash := fh.add(t, "audio-bytes:"+name)
		thumb := fh.add(t, "thumb-bytes:"+name)
		seed(t, remote, hash, map[string][]string{
			"filename":   {name},
			"path":       {path},
			"parent":     {parent},
			"tie-type":   {"audio-file"},
			"media-type": {"audio/flac"},
			"filesize":   {fmt.Sprint(len("audio-bytes:" + name))},
			"tag":        {"jazz"},
			"thumbnail":  {thumb},
			"dimensions": {"1x1"},
		})
		fx.tracks = append(fx.tracks, hash)
		fx.thumbOf[hash] = thumb
		return hash
	}
	track("01.flac", album, "/music/album/01.flac")
	track("02.flac", album, "/music/album/02.flac")
	track("03.flac", cd2, "/music/album/cd2/03.flac")

	fx.archive = fh.add(t, "zip-bytes:album")
	seed(t, remote, fx.archive, map[string][]string{
		"filename":   {"album.zip"},
		"path":       {"/music/album/album.zip"},
		"parent":     {album},
		"tie-type":   {"audio-archive"},
		"filesize":   {fmt.Sprint(len("zip-bytes:album"))},
		"media-type": {"application/zip"},
	})
	return fx
}

func openStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir(), "images")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// --- tests --------------------------------------------------------------------

func TestPinDirMirrorsTriplesAndBlobs(t *testing.T) {
	fh := newFakeFilehost(t)
	remote := newRemote(t)
	fx := seedTree(t, remote, fh)
	store := openStore(t)

	sync := NewSync(remote, fh.host(), store)
	if err := sync.PinDir(context.Background(), fx.albumUID, KindDir, "Blue Train", nil); err != nil {
		t.Fatal(err)
	}

	// The whole subtree's triples landed.
	row, err := store.Client.Get(fx.tracks[0])
	if err != nil {
		t.Fatalf("mirrored track missing: %v", err)
	}
	if got := row.Attributes["tag"]; len(got) != 1 || got[0] != "jazz" {
		t.Errorf("tags = %v, want [jazz]", got)
	}
	if _, err := store.Client.Get(fx.albumUID); err != nil {
		t.Errorf("album dir row missing: %v", err)
	}
	if _, err := store.Client.Get(fx.tracks[2]); err != nil {
		t.Errorf("nested cd2 track missing: %v", err)
	}
	if _, err := store.Client.Get(fx.archive); err != nil {
		t.Errorf("archive row missing: %v", err)
	}

	// Offline tag query answers from the local store.
	rows, _, err := store.Client.Query(client.QuerySpec{Terms: []string{"jazz"}, Reverse: true, Expand: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Errorf("offline tag query returned %d rows, want 3", len(rows))
	}

	// Offline tree listing works.
	dir, err := client.ReadTieDir(store.Client, client.DirUID(fx.albumUID))
	if err != nil {
		t.Fatal(err)
	}
	if len(dir.Files) != 2 || len(dir.SubDirs) != 1 || len(dir.Archives) != 1 {
		t.Errorf("offline listing: files=%d subdirs=%d archives=%d, want 2/1/1",
			len(dir.Files), len(dir.SubDirs), len(dir.Archives))
	}

	// Every blob and thumbnail is stored.
	for _, h := range fx.tracks {
		if !store.Blobs.Exists(h) {
			t.Errorf("track blob %s not downloaded", h[:8])
		}
		if !store.Blobs.Exists(fx.thumbOf[h]) {
			t.Errorf("thumbnail %s not downloaded", fx.thumbOf[h][:8])
		}
	}
	if !store.Blobs.Exists(fx.archive) {
		t.Errorf("archive blob not downloaded")
	}

	// The pin is listed and marked synced.
	pins, err := store.Pins()
	if err != nil {
		t.Fatal(err)
	}
	if len(pins) != 1 || pins[0].UID != fx.albumUID || pins[0].Label != "Blue Train" || !pins[0].Synced() {
		t.Errorf("pins = %+v", pins)
	}
}

func TestUnpinPrunesTriplesAndBlobs(t *testing.T) {
	fh := newFakeFilehost(t)
	remote := newRemote(t)
	fx := seedTree(t, remote, fh)
	store := openStore(t)
	sync := NewSync(remote, fh.host(), store)

	ctx := context.Background()
	if err := sync.PinDir(ctx, fx.albumUID, KindDir, "album", nil); err != nil {
		t.Fatal(err)
	}
	if err := sync.Unpin(ctx, fx.albumUID); err != nil {
		t.Fatal(err)
	}

	for _, h := range fx.tracks {
		if _, err := store.Client.Get(h); !errors.Is(err, client.ErrNotFound) {
			t.Errorf("track %s still present after unpin (err=%v)", h[:8], err)
		}
		if store.Blobs.Exists(h) {
			t.Errorf("track blob %s not pruned", h[:8])
		}
		if store.Blobs.Exists(fx.thumbOf[h]) {
			t.Errorf("thumbnail %s not pruned", fx.thumbOf[h][:8])
		}
	}
	if store.Blobs.Exists(fx.archive) {
		t.Errorf("archive blob not pruned")
	}
	pins, _ := store.Pins()
	if len(pins) != 0 {
		t.Errorf("pins remain after unpin: %+v", pins)
	}
}

func TestUnpinKeepsSharedSubjects(t *testing.T) {
	fh := newFakeFilehost(t)
	remote := newRemote(t)
	fx := seedTree(t, remote, fh)
	store := openStore(t)
	sync := NewSync(remote, fh.host(), store)
	ctx := context.Background()

	// Pin the whole album and, separately, its cd2 subdir.
	if err := sync.PinDir(ctx, fx.albumUID, KindDir, "album", nil); err != nil {
		t.Fatal(err)
	}
	cd2 := mustHash(t, "dir-album-cd2")
	if err := sync.PinDir(ctx, cd2, KindDir, "cd2", nil); err != nil {
		t.Fatal(err)
	}
	if err := sync.Unpin(ctx, fx.albumUID); err != nil {
		t.Fatal(err)
	}

	// cd2's track survives; the album-only tracks and archive are pruned.
	if _, err := store.Client.Get(fx.tracks[2]); err != nil {
		t.Errorf("cd2 track pruned although still pinned: %v", err)
	}
	if !store.Blobs.Exists(fx.tracks[2]) {
		t.Errorf("cd2 blob pruned although still pinned")
	}
	if _, err := store.Client.Get(fx.tracks[0]); !errors.Is(err, client.ErrNotFound) {
		t.Errorf("album-only track survived unpin")
	}
	if store.Blobs.Exists(fx.archive) {
		t.Errorf("archive blob survived unpin")
	}
}

func TestPinSubjectWithThumbnail(t *testing.T) {
	fh := newFakeFilehost(t)
	remote := newRemote(t)
	hash := fh.add(t, "image-bytes")
	thumb := fh.add(t, "image-thumb")
	seed(t, remote, hash, map[string][]string{
		"filename": {"photo.jpg"}, "tie-type": {"image-file"},
		"media-type": {"image/jpeg"}, "filesize": {"11"},
		"tag": {"favorite"}, "thumbnail": {thumb}, "dimensions": {"2x3"},
	})
	store := openStore(t)
	sync := NewSync(remote, fh.host(), store)

	if err := sync.PinSubject(context.Background(), hash, KindSubject, "photo.jpg", nil); err != nil {
		t.Fatal(err)
	}
	if !store.Blobs.Exists(hash) || !store.Blobs.Exists(thumb) {
		t.Errorf("subject or thumbnail blob missing")
	}
	if !store.IsPinned(hash) {
		t.Errorf("IsPinned false after pin")
	}

	// Re-pin is the update path: blobs are not re-fetched (fake host would
	// happily serve them again; existence check short-circuits).
	if err := sync.PinSubject(context.Background(), hash, KindSubject, "photo.jpg", nil); err != nil {
		t.Fatal(err)
	}
	pin, ok, err := store.PinFor(hash)
	if err != nil || !ok || !pin.Synced() {
		t.Errorf("pin state after re-pin: %+v ok=%v err=%v", pin, ok, err)
	}
}

func TestResyncPicksUpRemoteChanges(t *testing.T) {
	fh := newFakeFilehost(t)
	remote := newRemote(t)
	hash := fh.add(t, "img")
	seed(t, remote, hash, map[string][]string{
		"tie-type": {"image-file"}, "filesize": {"3"}, "tag": {"a"},
	})
	store := openStore(t)
	sync := NewSync(remote, fh.host(), store)
	ctx := context.Background()

	if err := sync.PinSubject(ctx, hash, KindSubject, "img", nil); err != nil {
		t.Fatal(err)
	}
	// Remote gains a tag and loses another.
	seed(t, remote, hash, map[string][]string{"tag": {"b"}})
	if _, err := remote.Delete(hash, "tag", "a"); err != nil {
		t.Fatal(err)
	}
	if err := sync.PinSubject(ctx, hash, KindSubject, "img", nil); err != nil {
		t.Fatal(err)
	}
	row, err := store.Client.Get(hash)
	if err != nil {
		t.Fatal(err)
	}
	tags := row.Attributes["tag"]
	if len(tags) != 1 || tags[0] != "b" {
		t.Errorf("resync tags = %v, want [b]", tags)
	}
}

func TestEstimateDir(t *testing.T) {
	fh := newFakeFilehost(t)
	remote := newRemote(t)
	fx := seedTree(t, remote, fh)
	store := openStore(t)
	sync := NewSync(remote, fh.host(), store)

	est, err := sync.EstimateDir(context.Background(), fx.albumUID)
	if err != nil {
		t.Fatal(err)
	}
	// 3 tracks + 1 archive.
	if est.Files != 4 {
		t.Errorf("Files = %d, want 4", est.Files)
	}
	if est.Bytes <= 0 {
		t.Errorf("Bytes = %d, want > 0", est.Bytes)
	}
}

func TestSyncFailureRecorded(t *testing.T) {
	fh := newFakeFilehost(t)
	remote := newRemote(t)
	hash := mustHash(t, "missing-blob-content") // not on the filehost
	seed(t, remote, hash, map[string][]string{
		"tie-type": {"image-file"}, "filesize": {"5"},
	})
	store := openStore(t)
	sync := NewSync(remote, fh.host(), store)

	err := sync.PinSubject(context.Background(), hash, KindSubject, "gone.jpg", nil)
	if err == nil {
		t.Fatal("expected a download failure")
	}
	pin, ok, err := store.PinFor(hash)
	if err != nil || !ok {
		t.Fatalf("pin should exist even when sync failed: ok=%v err=%v", ok, err)
	}
	if pin.Synced() || pin.SyncError == "" {
		t.Errorf("pin = %+v, want a recorded sync error", pin)
	}
}

// --- blob store ---------------------------------------------------------------

func TestBlobStorePutVerifyAndPlayback(t *testing.T) {
	blobs, err := OpenBlobs(filepath.Join(t.TempDir(), "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	content := []byte("flac-bytes-here")
	hash := mustHash(t, string(content))

	if err := blobs.PutBytes(hash, []byte("wrong bytes")); err == nil {
		t.Error("PutBytes accepted content with the wrong hash")
	}
	if err := blobs.PutBytes(hash, content); err != nil {
		t.Fatal(err)
	}
	if !blobs.Exists(hash) {
		t.Fatal("blob missing after PutBytes")
	}
	if err := blobs.Put(hash, bytes.NewReader(content)); err != nil {
		t.Errorf("Put over existing: %v", err)
	}

	got, err := blobs.ReadAll(hash)
	if err != nil || !bytes.Equal(got, content) {
		t.Errorf("ReadAll = %q, %v", got, err)
	}

	link, err := blobs.PlaybackPath(hash, ".flac")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(link, hash+".flac") {
		t.Errorf("playback path %q lacks hash+ext", link)
	}
	pb, err := os.Open(link)
	if err != nil {
		t.Fatal(err)
	}
	defer pb.Close()
	data, _ := io.ReadAll(pb)
	if !bytes.Equal(data, content) {
		t.Errorf("playback link served %q", data)
	}

	size, err := blobs.Size(hash)
	if err != nil || size != int64(len(content)) {
		t.Errorf("Size = %d, %v", size, err)
	}
	total, err := blobs.TotalSize()
	if err != nil || total < size {
		t.Errorf("TotalSize = %d, %v", total, err)
	}
	if err := blobs.Delete(hash); err != nil {
		t.Fatal(err)
	}
	if blobs.Exists(hash) {
		t.Error("blob survived Delete")
	}
}
