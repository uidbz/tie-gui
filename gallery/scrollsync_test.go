package gallery

import (
	"testing"

	"fyne.io/fyne/v2"
)

// As thumbnails load, tiles are re-flowed from their square placeholder
// aspect ratio to the real one and the content height changes — but a
// MinSize change does not make Fyne re-run the scroll's layout pass. The
// scrollable range (Content.Size) and the offset must track the new content,
// or the user scrolls past the end into blank space. relayoutGrid's
// syncScrollRange keeps them consistent.
func TestScrollRangeTracksShrinkingContent(t *testing.T) {
	dir := t.TempDir()
	writeTestImages(t, dir, 30) // 2 pages at 15 per page

	viewer, _ := setupTestGallery(t, dir, 15, fyne.NewSize(1024, 768))
	forceGridLayout(viewer, 1024, 700)
	settleLayout(viewer)

	// Scroll partway down the tall (placeholder) content.
	viewer.scroll.ScrollToOffset(fyne.NewPos(0, 400))
	offsetBefore := viewer.scroll.Offset.Y
	if offsetBefore <= 0 {
		t.Fatalf("precondition: scroll offset = %v, want > 0", offsetBefore)
	}

	// Shrink the content: every tile becomes very short (as if the real
	// thumbnails re-flowed the rows), then relayout the way a thumbnail-load
	// flush does — no scroll.Resize, which is exactly what leaves the range
	// stale in production.
	for _, tile := range viewer.layout.tiles {
		tile.width, tile.height = 400, 20
	}
	viewer.layout.relayoutGrid()

	vp := viewer.scroll.Size().Height
	got := viewer.layout.minHeight
	if got >= 1024 {
		t.Fatalf("minHeight = %v, want shrunk below the original", got)
	}
	// The scrollable range must have shrunk with the content.
	if h := viewer.scroll.Content.Size().Height; h > got+1 {
		t.Fatalf("scroll content height = %v, want <= minHeight %v (stale range)", h, got)
	}
	// The offset must be pulled back within the new range.
	maxY := got - vp
	if maxY < 0 {
		maxY = 0
	}
	if viewer.scroll.Offset.Y > maxY {
		t.Fatalf("scroll offset = %v, want <= %v (past the end of the shrunk content)",
			viewer.scroll.Offset.Y, maxY)
	}
}
