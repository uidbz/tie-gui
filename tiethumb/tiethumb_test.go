package tiethumb

import (
	"bytes"
	"image"
	"image/jpeg"
	"testing"

	"github.com/uidbz/tie/client"
)

func testConfig() client.Config {
	return client.Config{
		TripleStoreURL:   "http://store:1161",
		Namespace:        "Collections",
		Collection:       "images",
		DefaultFileHosts: []string{"top"},
		FileHosts: map[string]client.FileHost{
			"top":  {URL: "http://top:1162"},
			"coll": {URL: "http://coll:1162"},
		},
		Collections: map[string]client.CollectionEntry{
			"images": {TripleStoreURL: "http://store:1161", FileHosts: []string{"coll"}},
			"plain":  {TripleStoreURL: "http://store:1161"},
		},
	}
}

func TestFileHostUsesActiveCollection(t *testing.T) {
	tc := client.NewTieClientFor(testConfig(), "images")
	if got := FileHost(tc); got.URL != "http://coll:1162" {
		t.Fatalf("FileHost = %q, want the collection's host", got.URL)
	}
}

func TestFileHostFallsBackToTopLevel(t *testing.T) {
	tc := client.NewTieClientFor(testConfig(), "plain")
	if got := FileHost(tc); got.URL != "http://top:1162" {
		t.Fatalf("FileHost = %q, want the top-level default host", got.URL)
	}
}

func TestFileHostPrefersFast(t *testing.T) {
	tc := client.NewTieClientFor(testConfig(), "images")
	cfg := tc.Config
	cfg.FileHosts["fast"] = client.FileHost{URL: "http://fast:1162"}
	tc = client.NewTieClientFor(cfg, "images")
	if got := FileHost(tc); got.URL != "http://fast:1162" {
		t.Fatalf("FileHost = %q, want the fast host", got.URL)
	}
}

func TestFileHostNilClient(t *testing.T) {
	if got := FileHost(nil); got.URL != "" {
		t.Fatalf("FileHost(nil) = %+v, want zero", got)
	}
}

func encodeJPEGForTest(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h)), &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestValidThumbnailRejectsEmptyJPEG(t *testing.T) {
	if validThumbnail(encodeJPEGForTest(t, 0, 0)) {
		t.Fatal("0x0 JPEG accepted as a valid cached thumbnail")
	}
	if !validThumbnail(encodeJPEGForTest(t, 4, 3)) {
		t.Fatal("valid JPEG rejected as a cached thumbnail")
	}
	if validThumbnail([]byte("not a jpeg")) {
		t.Fatal("garbage accepted as a valid cached thumbnail")
	}
}

// A cached 0x0 thumbnail must be treated as a cache miss so GetThumbnail
// regenerates from the original instead of handing the gallery an empty tile.
func TestCorruptCachedThumbnailIsMiss(t *testing.T) {
	bad := encodeJPEGForTest(t, 0, 0)
	th := &Thumbnailer{tileWidth: 300}
	th.local = func() BlobSource { return fakeBlobSource{data: bad} }
	th.tie = func() *client.TieClient { return client.NewTieClientFor(testConfig(), "images") }
	th.host = func() client.FileHost { return client.FileHost{} }

	tr := fakeThumbReader{path: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", thumb: "thumb"}
	if rs, ok := th.thumbnailReader(&tr); ok || rs != nil {
		t.Fatalf("corrupt cached thumbnail accepted: rs=%v ok=%v", rs, ok)
	}
}

type fakeBlobSource struct{ data []byte }

func (f fakeBlobSource) Exists(string) bool             { return true }
func (f fakeBlobSource) ReadAll(string) ([]byte, error) { return f.data, nil }
func (f fakeBlobSource) PutBytes(string, []byte) error  { return nil }

type fakeThumbReader struct {
	path  string
	thumb string
}

func (f *fakeThumbReader) Path() string                 { return f.path }
func (f *fakeThumbReader) ThumbHash() string            { return f.thumb }
func (f *fakeThumbReader) SetThumbCache(string, string) {}
func (f *fakeThumbReader) IsVideo() bool                { return false }
