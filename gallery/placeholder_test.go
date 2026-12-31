package gallery

import (
	"testing"

	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
)

// The placeholder SVG must rasterize to the shared greyscale house bitmap
// (non-empty, transparent background) rather than an empty/blank image.
func TestPlaceholderSVGRendersHouse(t *testing.T) {
	img := placeholderImage()
	if img == nil {
		t.Fatal("placeholderImage() returned nil")
	}
	b := img.Bounds()
	if b.Dx() != placeholderW || b.Dy() != placeholderH {
		t.Fatalf("placeholder bounds = %v, want %dx%d", b, placeholderW, placeholderH)
	}
	opaque := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			_, _, _, a := img.At(x, y).RGBA()
			if a > 0 {
				opaque++
			}
		}
	}
	if opaque < 1000 {
		t.Fatalf("placeholder has only %d non-transparent pixels, want the house artwork", opaque)
	}
}

// Labels are created lazily on the UI goroutine only when filenames are shown;
// toggling them on must attach them to an already-created renderer's objects.
func TestTileLabelsCreatedLazily(t *testing.T) {
	test.NewApp()
	config := Config{}
	config.General.TileWidth = 300
	layout := &TileLayout{config: config, showLabels: false}
	info := &ImageInfo{DisplayName: "photo.jpg", Subtitle: "album"}
	img := canvas.NewImageFromImage(placeholderImage())
	tile := layout.newTile(info, img, func(*Tile) {})
	if tile.nameLabel != nil || tile.subLabel != nil {
		t.Fatal("labels created while showLabels is false")
	}
	renderer := tile.CreateRenderer().(*TileRenderer)
	if len(renderer.Objects()) != 1 {
		t.Fatalf("renderer objects = %d without labels, want 1", len(renderer.Objects()))
	}
	layout.showLabels = true
	layout.syncTileLabels(tile)
	if tile.nameLabel == nil || tile.subLabel == nil {
		t.Fatal("labels not created when showLabels turned on")
	}
	if len(renderer.Objects()) != 3 {
		t.Fatalf("renderer objects = %d with labels, want 3", len(renderer.Objects()))
	}
	if !tile.nameLabel.Visible() || !tile.subLabel.Visible() {
		t.Fatal("labels hidden while showLabels is true")
	}
	layout.showLabels = false
	layout.syncTileLabels(tile)
	if tile.nameLabel.Visible() || tile.subLabel.Visible() {
		t.Fatal("labels still visible after showLabels turned off")
	}
}

// Evicting a tile from the thumbnail cache immediately drops its decoded
// bitmap so Fyne's expiring renderer cache cannot retain the RGBA buffer.
func TestTileCacheEvictionReleasesBitmap(t *testing.T) {
	test.NewApp()
	cache := newTileCache(1)
	mk := func() *Tile {
		return &Tile{Content: canvas.NewImageFromImage(placeholderImage())}
	}
	a, b := mk(), mk()
	cache.put("a", a)
	cache.put("b", b)
	if a.Content.Image != nil {
		t.Fatal("evicted tile still holds its decoded bitmap")
	}
	if b.Content.Image == nil {
		t.Fatal("cached tile lost its bitmap on eviction of another entry")
	}
	// Cache access refresh keeps a visible-page tile from being evicted.
	cache = newTileCache(2)
	a, b, c := mk(), mk(), mk()
	cache.put("a", a)
	cache.put("b", b)
	if _, ok := cache.get("a"); !ok {
		t.Fatal("cache miss for present tile")
	}
	cache.put("c", c)
	if b.Content.Image != nil {
		t.Fatal("least-recently-used tile was not evicted after cache.get refresh")
	}
	if a.Content.Image == nil {
		t.Fatal("recently accessed tile was evicted")
	}
}
