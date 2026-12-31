package gallery

import (
	"bytes"
	"errors"
	"image/color"
	"io"
	"sync"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

// blockingReader is a CustomReader whose GetReader blocks until release is
// closed, letting tests observe the loading placeholder state and assert that
// the UI-thread entry points do not wait for storage/decode.
type blockingReader struct {
	path    string
	data    []byte
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func newBlockingReader(path string, data []byte) *blockingReader {
	return &blockingReader{
		path:    path,
		data:    data,
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
}

func (b *blockingReader) GetReader() (io.ReadSeeker, error) {
	b.once.Do(func() { close(b.started) })
	<-b.release
	return bytes.NewReader(b.data), nil
}

func (b *blockingReader) Path() string { return b.path }

// ChangeImage must return immediately with a placeholder view even when the
// image's bytes are still downloading/decoding, and then show the decoded
// bitmap once the background load lands.
func TestChangeImageLoadsOffUIThread(t *testing.T) {
	test.NewApp()
	win := test.NewWindow(nil)
	config := Config{}
	config.General.TileWidth = 300
	config.General.TileGap = 5
	config.General.ImagesPerPage = 10
	viewer := NewGallery(fyne.CurrentApp(), win, config, nil)
	viewer.Init()

	br := newBlockingReader("slow", testJPEGBytes(t, 64, 48, color.RGBA{1, 2, 3, 255}))
	info := NewImageInfoCustomReader(0, br)
	info.Path = br.path
	viewer.imageFiles = []*ImageInfo{info}
	viewer.ReadCustom([]CustomReader{br})
	viewer.imageFiles[0].order = 0

	done := make(chan struct{})
	go func() {
		viewer.ChangeImage(viewer.imageFiles[0])
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("ChangeImage blocked on image download/decode (freezes the UI)")
	}
	select {
	case <-br.started:
	case <-time.After(2 * time.Second):
		t.Fatal("background image load never started")
	}
	if !viewer.ImageViewActive() {
		t.Fatal("image view not active while image is loading")
	}
	if viewer.CurrentImageView == nil || viewer.CurrentImageView.imageLoaded() {
		t.Fatal("image reported loaded before GetReader returned")
	}
	if viewer.CurrentImageView.fyneImage == nil || viewer.CurrentImageView.fyneImage.Image != placeholderImage() {
		t.Fatal("SVG placeholder bitmap missing while loading")
	}

	close(br.release)
	waitFor(t, func() bool {
		return viewer.CurrentImageView != nil && viewer.CurrentImageView.imageLoaded()
	}, "background image load to complete")
	if b := viewer.CurrentImageView.fyneImage.Image.Bounds(); b.Dx() != 64 || b.Dy() != 48 {
		t.Fatalf("loaded bitmap bounds = %v, want 64x48", b)
	}
}

// Returning to the grid keeps a bounded LRU of decoded views (previous
// pictures stay cached), while views beyond the limit are released.
func TestImageViewCacheRetainsLRU(t *testing.T) {
	test.NewApp()
	win := test.NewWindow(nil)
	config := Config{}
	config.General.TileWidth = 300
	config.General.TileGap = 5
	config.General.ImagesPerPage = 10
	viewer := NewGallery(fyne.CurrentApp(), win, config, nil)
	viewer.Init()
	viewer.platform = NewPlatformFor(true) // mobile cache limit (5)

	data := testJPEGBytes(t, 32, 24, color.RGBA{4, 5, 6, 255})
	readers := make([]CustomReader, 0, 7)
	for i := 0; i < 7; i++ {
		readers = append(readers, &memReader{path: string(rune('a' + i)), data: data})
	}
	viewer.ReadCustom(readers)
	for _, info := range viewer.imageFiles {
		viewer.LoadImageToCache(info)
	}
	limit := viewer.imageViewCacheLimit()
	viewer.cacheMu.Lock()
	size := len(viewer.cache)
	viewer.cacheMu.Unlock()
	if size != limit {
		t.Fatalf("cache size = %d, want %d", size, limit)
	}
	// The oldest entries were evicted and released; the newest are retained.
	oldest := viewer.imageFiles[0]
	newest := viewer.imageFiles[len(viewer.imageFiles)-1]
	viewer.cacheMu.Lock()
	oldView := viewer.cache[oldest.Path]
	newView := viewer.cache[newest.Path]
	viewer.cacheMu.Unlock()
	if oldView != nil {
		t.Fatal("oldest image view was not evicted")
	}
	if newView == nil || !newView.imageLoaded() {
		t.Fatal("newest image view not retained/loaded in cache")
	}
	// Returning to the grid keeps the cached pictures.
	viewer.ChangeImage(newest)
	viewer.showGallery()
	viewer.cacheMu.Lock()
	stillCached := viewer.cache[newest.Path] != nil
	viewer.cacheMu.Unlock()
	if !stillCached || !newView.imageLoaded() {
		t.Fatal("showGallery discarded cached ImageViews")
	}
}

// A page change must not wait on in-flight thumbnail workers (which may be
// blocked on slow network I/O): stale loads are cancelled by generation and
// their results dropped instead.
func TestChangePageDoesNotWaitForThumbnailWorkers(t *testing.T) {
	test.NewApp()
	win := test.NewWindow(nil)
	config := Config{}
	config.General.TileWidth = 300
	config.General.TileGap = 5
	config.General.Workers = 2
	config.General.ImagesPerPage = 1
	config.General.ThumbnailDir = t.TempDir()

	slow := &blockingThumbnailer{
		started: make(chan struct{}),
		release: make(chan struct{}),
		jpeg:    testJPEGBytes(t, 40, 30, color.RGBA{7, 8, 9, 255}),
	}
	viewer := NewGallery(fyne.CurrentApp(), win, config, nil)
	viewer.Thumbnailer = slow
	viewer.Init()
	viewer.ReadCustom([]CustomReader{
		&memReader{path: "a", data: []byte("a")},
		&memReader{path: "b", data: []byte("b")},
	})
	win.SetContent(viewer.Content)
	win.Resize(fyne.NewSize(800, 600))
	viewer.LoadGallery()
	viewer.CreateView()
	win.SetContent(viewer.Content)

	select {
	case <-slow.started:
	case <-time.After(2 * time.Second):
		t.Fatal("thumbnail worker never started")
	}
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(slow.release) }) }
	defer release()

	done := make(chan struct{})
	go func() {
		viewer.ChangePage(1)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("ChangePage blocked waiting for an in-flight thumbnail download")
	}
	if viewer.currentPage != 1 {
		t.Fatalf("currentPage = %d, want 1", viewer.currentPage)
	}
	release()
	settleLayout(viewer)
}

type blockingThumbnailer struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
	jpeg    []byte
}

func (b *blockingThumbnailer) GetThumbnail(*ImageInfo) (io.ReadSeeker, error) {
	b.once.Do(func() { close(b.started) })
	<-b.release
	if len(b.jpeg) == 0 {
		return nil, errors.New("no thumbnail")
	}
	return bytes.NewReader(b.jpeg), nil
}

// Mobile keeps prefetching the next image and retains previous pictures in
// its bounded ImageView LRU across showGallery.
func TestMobilePrefetchesNextAndKeepsPrevious(t *testing.T) {
	test.NewApp()
	win := test.NewWindow(nil)
	config := Config{}
	config.General.TileWidth = 300
	config.General.TileGap = 5
	config.General.ImagesPerPage = 10
	viewer := NewGallery(fyne.CurrentApp(), win, config, nil)
	viewer.Init()
	viewer.platform = NewPlatformFor(true) // mobile: cache limit 5

	data := testJPEGBytes(t, 32, 24, color.RGBA{9, 8, 7, 255})
	r1 := &memReader{path: "one", data: data}
	r2 := &memReader{path: "two", data: data}
	viewer.ReadCustom([]CustomReader{r1, r2})
	viewer.ChangeImage(viewer.imageFiles[0])
	waitFor(t, func() bool {
		return viewer.CurrentImageView != nil && viewer.CurrentImageView.imageLoaded()
	}, "first image load")
	// The next image is prefetched after the current load completes (mobile too).
	waitFor(t, func() bool {
		viewer.cacheMu.Lock()
		iv := viewer.cache["two"]
		viewer.cacheMu.Unlock()
		return iv != nil && iv.imageLoaded()
	}, "next image prefetch")

	viewer.showGallery()
	viewer.cacheMu.Lock()
	prev := viewer.cache["one"]
	next := viewer.cache["two"]
	viewer.cacheMu.Unlock()
	if prev == nil || !prev.imageLoaded() {
		t.Fatal("previous picture was dropped from the cache on showGallery")
	}
	if next == nil || !next.imageLoaded() {
		t.Fatal("prefetched next picture was not retained")
	}
}
