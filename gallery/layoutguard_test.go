package gallery

import (
	"bytes"
	"image"
	"image/jpeg"
	"math"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

// A tile whose dimensions are zero (e.g. a cached 0x0 JPEG thumbnail) or NaN
// must not poison the justified layout. With aspect 0/0 the row height became
// NaN, which placed the "Load Next Page" button at a NaN Y. Fyne's hit test
// rejects bounds with NaN comparisons (all false), so that button then
// intercepted every click in the grid and navigated to the next page instead
// of opening the clicked image.
func TestLayoutHandlesZeroAndNaNTileDimensions(t *testing.T) {
	config := Config{}
	config.General.TileWidth = 300
	config.General.TileGap = 5
	layout := &TileLayout{
		config:         config,
		nextPageButton: widget.NewButton("Load Next Page ▼", nil),
	}

	tiles := make([]*Tile, 8)
	for i := range tiles {
		tiles[i] = testTile()
	}
	tiles[2].width, tiles[2].height = 0, 0
	tiles[4].width, tiles[4].height = float32(math.NaN()), 100

	objects := make([]fyne.CanvasObject, 0, len(tiles)+1)
	for _, tile := range tiles {
		objects = append(objects, tile)
	}
	objects = append(objects, layout.nextPageButton)
	layout.tiles = tiles

	layout.Layout(objects, fyne.NewSize(1000, 800))

	if !finiteFloat(layout.minHeight) || layout.minHeight <= 0 {
		t.Fatalf("minHeight = %v, want finite > 0", layout.minHeight)
	}
	bottom := float32(0)
	for i, tile := range tiles {
		pos, size := tile.Position(), tile.Size()
		if !finiteFloat(pos.X) || !finiteFloat(pos.Y) || !finiteFloat(size.Width) || !finiteFloat(size.Height) {
			t.Fatalf("tile %d has non-finite geometry: pos=%v size=%v", i, pos, size)
		}
		if size.Width <= 0 || size.Height <= 0 {
			t.Fatalf("tile %d has empty geometry: size=%v", i, size)
		}
		if y := pos.Y + size.Height; y > bottom {
			bottom = y
		}
	}
	bpos, bsize := layout.nextPageButton.Position(), layout.nextPageButton.Size()
	if !finiteFloat(bpos.Y) || bsize.Height <= 0 {
		t.Fatalf("next-page button geometry is non-finite: pos=%v size=%v", bpos, bsize)
	}
	if bpos.Y+bsize.Height < bottom {
		t.Fatalf("next-page button (y=%v h=%v) overlaps tiles ending at %v", bpos.Y, bsize.Height, bottom)
	}
}

// A 0x0 JPEG is accepted by Go's jpeg decoder (nil error) but has no pixels.
// Decode must reject it so an empty bitmap never becomes a tile or thumbnail.
func TestDecodeRejectsEmptyImage(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 0, 0)), &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	// Precondition: the raw standard decoder accepts this as a 0x0 image.
	if img, err := jpeg.Decode(bytes.NewReader(buf.Bytes())); err != nil || img.Bounds().Dx() != 0 {
		t.Fatalf("precondition: jpeg.Decode = (%v, %v), want 0x0 with nil error", img, err)
	}
	if img, _, err := Decode(bytes.NewReader(buf.Bytes())); err == nil || img != nil {
		t.Fatalf("Decode(0x0 jpeg) = (%v, %v), want error", img, err)
	}
}

// A tile whose thumbnail failed to load stays a placeholder, but must still be
// clickable and open the entry with the current ImageInfo (previously
// placeholders were built with a no-op tap callback).
func TestPlaceholderTileRemainsClickable(t *testing.T) {
	test.NewApp()
	win := test.NewWindow(nil)

	config := Config{}
	config.General.TileWidth = 300
	config.General.TileGap = 5
	config.General.Workers = 2
	config.General.ImagesPerPage = 10
	config.General.ThumbnailDir = filepath.Join(t.TempDir(), "cache")

	var clicked []*Tile
	viewer := NewGallery(fyne.CurrentApp(), win, config, func(tile *Tile) {
		clicked = append(clicked, tile)
	})
	ft := &flakyThumbnailer{calls: map[string]int{}, failures: -1}
	viewer.Thumbnailer = ft
	viewer.Init()
	viewer.ReadCustom([]CustomReader{memReader{path: "image", data: []byte("x")}})
	win.SetContent(viewer.Content)
	win.Resize(fyne.NewSize(800, 600))
	viewer.LoadGallery()
	viewer.CreateView()
	win.SetContent(viewer.Content)
	settleLayout(viewer)

	tile := viewer.layout.tiles[0]
	tile.Tapped(&fyne.PointEvent{})
	if len(clicked) != 1 || clicked[0] != tile {
		t.Fatalf("placeholder tap callbacks = %d, want 1 for the tile", len(clicked))
	}
	if tile.Info != viewer.imageFiles[0] {
		t.Fatalf("placeholder tile info = %p, want current entry %p", tile.Info, viewer.imageFiles[0])
	}
}

// Tiles served from the per-path tile cache must be rebound to the current
// gallery's ImageInfo (fresh pointer/order), not keep the stale info from the
// query that first populated the cache — showGallery uses Info.order to
// restore the page.
func TestCachedTileRebindsCurrentImageInfo(t *testing.T) {
	dir := t.TempDir()
	writeTestImages(t, dir, 1)
	viewer, _ := setupTestGallery(t, dir, 10, fyne.NewSize(1024, 768))
	first := viewer.imageFiles[0]
	if viewer.layout.tiles[0].Info != first {
		t.Fatal("precondition: tile does not hold the current info")
	}

	// Reload the same directory: fresh ImageInfo pointers, same Path keys,
	// so the thumbnail worker reuses the cached tile.
	viewer.imageFiles = nil
	viewer.ReadImageDir(dir, nil)
	viewer.ChangeGallery()
	settleLayout(viewer)

	second := viewer.imageFiles[0]
	if second == first {
		t.Fatal("precondition: reload reused the same ImageInfo pointer")
	}
	if got := viewer.layout.tiles[0].Info; got != second {
		t.Fatalf("cached tile holds stale ImageInfo %p, want current %p", got, second)
	}
}
