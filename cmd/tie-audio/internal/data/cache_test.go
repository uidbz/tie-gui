package data

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/uidbz/tie/client"
	"github.com/uidbz/tie/metadata"

	"github.com/uidbz/tie-gui/offline"
)

func testHash(t *testing.T, content string) string {
	t.Helper()
	h, err := metadata.HashReader(strings.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestCacheHashFromURL(t *testing.T) {
	h := testHash(t, "x")
	cases := []struct{ url, want string }{
		{"http://user:pass@host:1162/" + h, h},
		{"http://host:1162/" + h + "?v=2", h},
		{"http://host:1162/" + h + "#cue=0-1000", h},
		{"http://host:1162/notahash", ""},
		{"http://host:1162/", ""},
	}
	for _, c := range cases {
		if got := cacheHashFromURL(c.url); got != c.want {
			t.Errorf("cacheHashFromURL(%q) = %q, want %q", c.url, got, c.want)
		}
	}
}

func TestPlaybackCacheHit(t *testing.T) {
	content := "fake audio blob"
	h := testHash(t, content)
	blobs, err := offline.OpenBlobs(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := blobs.PutBytes(h, []byte(content)); err != nil {
		t.Fatal(err)
	}
	c := &playbackCache{
		blobs:     blobs,
		capBytes:  defaultCacheCap,
		mediaType: func(string) string { return "audio/flac" },
	}
	got, err := c.path("http://host:1162/"+h, false)
	if err != nil {
		t.Fatal(err)
	}
	if got == "" {
		t.Fatal("hit returned an empty path")
	}
	if fi, err := os.Stat(got); err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("playback path %q not a regular file: %v", got, err)
	}
	if filepath.Ext(got) != ".flac" {
		t.Errorf("playback path ext = %q, want .flac", filepath.Ext(got))
	}
}

// TestPlaybackCacheOnDemandMissReturnsEmpty verifies that an on-demand miss
// (prime=false) does not block on a download — the player streams instead.
func TestPlaybackCacheOnDemandMissReturnsEmpty(t *testing.T) {
	h := testHash(t, "x")
	blobs, err := offline.OpenBlobs(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// No server is configured: a download would fail, but prime=false must not
	// attempt one.
	c := &playbackCache{
		blobs:     blobs,
		host:      client.FileHost{URL: "http://127.0.0.1:1"}, // unreachable
		http:      &http.Client{},
		capBytes:  defaultCacheCap,
		mediaType: func(string) string { return "audio/flac" },
	}
	got, err := c.path("http://host:1162/"+h, false)
	if err != nil {
		t.Fatalf("on-demand miss: %v", err)
	}
	if got != "" {
		t.Errorf("on-demand miss = %q, want empty (player streams)", got)
	}
	if blobs.Exists(h) {
		t.Error("on-demand miss downloaded the blob; it should not have")
	}
}

// TestPlaybackCachePrimeMissDownloads verifies that a pre-fetch miss
// (prime=true) downloads the blob into the cache and returns its path.
func TestPlaybackCachePrimeMissDownloads(t *testing.T) {
	content := "fake audio blob fetched on a pre-fetch"
	h := testHash(t, content)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(content))
	}))
	defer srv.Close()

	blobs, err := offline.OpenBlobs(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &playbackCache{
		blobs:     blobs,
		host:      client.FileHost{URL: srv.URL},
		http:      srv.Client(),
		capBytes:  defaultCacheCap,
		mediaType: func(string) string { return "audio/mpeg" },
	}
	got, err := c.path("http://host:1162/"+h, true)
	if err != nil {
		t.Fatal(err)
	}
	if got == "" {
		t.Fatal("prime miss returned an empty path")
	}
	if !blobs.Exists(h) {
		t.Fatal("blob was not cached after a prime miss")
	}
	if filepath.Ext(got) != ".mp3" {
		t.Errorf("playback path ext = %q, want .mp3", filepath.Ext(got))
	}
}

func TestPlaybackCacheUnknownFormatFallsBack(t *testing.T) {
	h := testHash(t, "x")
	blobs, err := offline.OpenBlobs(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &playbackCache{
		blobs:     blobs,
		capBytes:  defaultCacheCap,
		mediaType: func(string) string { return "" },
	}
	got, err := c.path("http://host:1162/"+h, true)
	if err != nil {
		t.Fatal(err)
	}
	if got != "" {
		t.Errorf("unknown format: got %q, want empty (player falls back)", got)
	}
}

func TestPlaybackCacheStreamCachesOnEOF(t *testing.T) {
	content := "streamed audio blob content"
	h := testHash(t, content)
	blobs, err := offline.OpenBlobs(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &playbackCache{
		blobs:     blobs,
		capBytes:  defaultCacheCap,
		mediaType: func(string) string { return "audio/flac" },
	}
	rc, err := c.stream("http://host:1162/"+h, strings.NewReader(content), "audio/flac")
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != content {
		t.Errorf("stream content = %q, want %q", got, content)
	}
	if err := rc.Close(); err != nil {
		t.Fatal(err)
	}
	if !blobs.Exists(h) {
		t.Fatal("blob was not cached after the stream reached EOF")
	}
	stored, err := blobs.ReadAll(h)
	if err != nil {
		t.Fatal(err)
	}
	if string(stored) != content {
		t.Error("cached blob does not match the streamed content")
	}
}

func TestPlaybackCacheStreamDiscardsOnEarlyClose(t *testing.T) {
	content := "some streamed content that is only partly read"
	h := testHash(t, content)
	blobs, err := offline.OpenBlobs(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &playbackCache{
		blobs:     blobs,
		capBytes:  defaultCacheCap,
		mediaType: func(string) string { return "audio/flac" },
	}
	rc, err := c.stream("http://host:1162/"+h, strings.NewReader(content), "audio/flac")
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(rc, buf); err != nil {
		t.Fatal(err)
	}
	if err := rc.Close(); err != nil {
		t.Fatal(err)
	}
	if blobs.Exists(h) {
		t.Error("a partially-read stream was cached; expected discard on early close")
	}
}

func TestPlaybackCacheStreamUncacheablePassthrough(t *testing.T) {
	content := "x"
	blobs, err := offline.OpenBlobs(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &playbackCache{
		blobs:     blobs,
		capBytes:  defaultCacheCap,
		mediaType: func(string) string { return "" }, // unknown format
	}
	rc, err := c.stream("http://host:1162/" + testHash(t, content), strings.NewReader(content), "")
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	rc.Close()
	if string(got) != content {
		t.Errorf("passthrough content = %q, want %q", got, content)
	}
}

func TestPlaybackCacheEvictsOldest(t *testing.T) {
	blobs, err := offline.OpenBlobs(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	put := func(content string) string {
		h := testHash(t, content)
		if err := blobs.PutBytes(h, []byte(content)); err != nil {
			t.Fatal(err)
		}
		return h
	}
	ha := put("aaaa")
	hb := put("bbbb")
	hc := put("cccc")

	// Distinct mtimes: a oldest, c newest.
	base := time.Now()
	for h, d := range map[string]time.Duration{ha: -3 * time.Minute, hb: -2 * time.Minute, hc: -time.Minute} {
		if err := os.Chtimes(blobs.Path(h), base.Add(d), base.Add(d)); err != nil {
			t.Fatal(err)
		}
	}

	// Total is 12 bytes; a cap of 9 forces exactly the oldest (a) out.
	c := &playbackCache{blobs: blobs, capBytes: 9}
	c.evict()

	if blobs.Exists(ha) {
		t.Error("oldest blob was not evicted")
	}
	if !blobs.Exists(hb) || !blobs.Exists(hc) {
		t.Error("newer blobs were evicted too early")
	}
}