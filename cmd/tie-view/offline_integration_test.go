package main

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/uidbz/tie/client"

	"github.com/uidbz/tie-gui/gallery"
	"github.com/uidbz/tie-gui/offline"
)

// requireTieTestEnv skips unless the tie test-env (../tie/test-env/start.sh)
// answers: a HEAD of a nonexistent blob still means the filehost is up.
func requireTieTestEnv(t *testing.T) {
	t.Helper()
	req, err := http.NewRequest(http.MethodHead, "http://localhost:2162/"+strings.Repeat("0", 64), nil)
	if err != nil {
		t.Skip(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Skipf("tie test-env not running (start it with ../tie/test-env/start.sh): %v", err)
	}
	resp.Body.Close()
}

// writeTestEnvTieConfig writes a tie client config for the test-env (flat
// top-level TripleStoreURL/FileHosts — nested per-collection tables fail to
// parse) and returns the path plus the parsed config.
func writeTestEnvTieConfig(t *testing.T) (string, client.Config) {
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
	cfg, err := client.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	return path, cfg
}

// TestOfflinePinReadersIntegration runs tie-view's offline path against the
// live test-env: import an image, pin it through the sync engine, then read
// it back through the mirror client exactly the way the gallery does when
// "Work offline" is on — query rows → buildReaders → tieReader.GetReader
// from the local blob store, no filehost.
func TestOfflinePinReadersIntegration(t *testing.T) {
	requireTieTestEnv(t)

	_, cfg := writeTestEnvTieConfig(t)
	live := client.NewTieClient(cfg)
	host := tieFileHost(live)
	if host.URL == "" {
		t.Fatal("test-env config carries no filehost")
	}

	// Seed: one small PNG imported as an image-dir under a stable dest
	// (re-import reconciles, so reruns are cheap and no teardown is needed).
	src := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for x := 0; x < 8; x++ {
		for y := 0; y < 8; y++ {
			img.Set(x, y, color.NRGBA{uint8(x * 32), uint8(y * 32), 128, 255})
		}
	}
	imgPath := filepath.Join(src, "offline-view-smoke.png")
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()
	if err := live.ImportDir(src, host, "image-dir", []string{"offlinesmoke"}, "/offline-view-smoke", client.TieType(0)); err != nil {
		t.Fatalf("seed import: %v", err)
	}

	uid, err := live.DirUIDFromPath("/offline-view-smoke")
	if err != nil {
		t.Fatalf("dir uid: %v", err)
	}
	dir, err := client.ReadTieDir(live, uid)
	if err != nil || len(dir.Files) == 0 {
		t.Fatalf("listing: %v (files=%d)", err, len(dir.Files))
	}
	hash := dir.Files[0].Uid

	// Pin online.
	mgr := offline.NewManager(filepath.Join(t.TempDir(), "offline"))
	defer mgr.Close()
	store, err := mgr.Store("Main")
	if err != nil {
		t.Fatalf("open mirror: %v", err)
	}
	// Point the package's active-store handle at it: offlineBlobs (used by
	// buildReaders and the tree) resolves through it.
	prevStore := offStore.Load()
	offStore.Store(store)
	defer offStore.Store(prevStore)

	sync := offline.NewSync(live, host, store)
	if err := sync.PinSubject(context.Background(), hash, offline.KindSubject, "smoke", nil); err != nil {
		t.Fatalf("pin: %v", err)
	}

	// Offline read path: the pin gallery's query against the mirror, turned
	// into readers exactly as showDownloaded does (viewer is only captured
	// in open closures, never invoked here).
	rows, _, err := store.Client.Query(client.QuerySpec{
		HasRelation: offline.RelPin,
		Expand:      true,
		Limit:       -1,
	})
	if err != nil && !errors.Is(err, client.ErrNotFound) {
		t.Fatalf("pin query: %v", err)
	}
	readers := buildReaders(&gallery.Gallery{}, store.Client, rows, func(client.DirUID) {})
	if len(readers) != 1 {
		t.Fatalf("pinned readers: got %d, want 1", len(readers))
	}
	tr, ok := readers[0].(*tieReader)
	if !ok {
		t.Fatalf("pinned reader is %T, want *tieReader", readers[0])
	}
	if tr.blobs == nil {
		t.Fatal("mirror-built reader has no blob store")
	}
	if tr.hash != hash {
		t.Fatalf("reader hash %s, want %s", tr.hash, hash)
	}
	r, err := tr.GetReader()
	if err != nil {
		t.Fatalf("offline GetReader: %v", err)
	}
	want, err := os.ReadFile(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	var got bytes.Buffer
	if _, err := got.ReadFrom(r); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes(), want) {
		t.Fatal("offline blob bytes differ from the imported image")
	}

	// Unpin prunes the blob again.
	if err := sync.Unpin(context.Background(), hash); err != nil {
		t.Fatalf("unpin: %v", err)
	}
	if store.Blobs.Exists(hash) {
		t.Fatal("blob survived the unpin")
	}
}
