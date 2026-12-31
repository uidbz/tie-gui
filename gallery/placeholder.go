package gallery

import (
	"bytes"
	_ "embed"
	"errors"
	"image"
	"sync"

	"github.com/fyne-io/oksvg"
	"github.com/srwiley/rasterx"
)

// placeholderSVG is the neutral, greyscale house placeholder shown while a
// gallery thumbnail or a full-size image is loading (and on decode failure).
// It replaces the old tiny loading.png; being an SVG source it stays crisp at
// tile and full-screen sizes.
//
//go:embed placeholder.svg
var placeholderSVG []byte

// placeholderImage rasterizes placeholderSVG once to a shared RGBA bitmap.
// Using one shared bitmap for every tile and image view avoids per-tile SVG
// rasterization on the paint/UI thread (the Fyne SVG cache is keyed by
// object size, so a page of differently-shaped tiles would otherwise
// re-rasterize the SVG on every repaint).
func placeholderImage() image.Image {
	placeholderOnce.Do(func() {
		placeholderPixels = renderPlaceholderSVG(400, 300)
	})
	return placeholderPixels
}

var (
	placeholderOnce   sync.Once
	placeholderPixels *image.RGBA
)

const placeholderW, placeholderH = 400, 300

func renderPlaceholderSVG(w, h int) *image.RGBA {
	fallback := func() *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		return img
	}
	icon, err := oksvg.ReadIconStream(bytes.NewReader(placeholderSVG), oksvg.IgnoreErrorMode)
	if err != nil {
		return fallback()
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	var drawErr error
	func() {
		defer func() {
			if recover() != nil {
				drawErr = errors.New("placeholder SVG render failed")
			}
		}()
		icon.SetTarget(0, 0, float64(w), float64(h))
		scanner := rasterx.NewScannerGV(placeholderW, placeholderH, img, img.Bounds())
		raster := rasterx.NewDasher(w, h, scanner)
		icon.Draw(raster, 1)
	}()
	if drawErr != nil {
		return fallback()
	}
	return img
}
