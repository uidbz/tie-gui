package gallery

import (
	"fmt"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"
)

// contentBottom returns the lowest y reached by the placed tiles (plus the
// next-page button when present) — the real end of the grid content.
func contentBottom(viewer *Gallery) float32 {
	bottom := float32(0)
	for _, t := range viewer.layout.tiles {
		if y := t.Position().Y + t.Size().Height; y > bottom {
			bottom = y
		}
	}
	if len(viewer.layout.grid.Objects) > len(viewer.layout.tiles) && viewer.layout.nextPageButton != nil {
		if y := viewer.layout.nextPageButton.Position().Y + viewer.layout.nextPageButton.Size().Height; y > bottom {
			bottom = y
		}
	}
	return bottom
}

func countPageLinks(viewer *Gallery) (links, ellipses int) {
	for _, obj := range viewer.bottomBar.Objects[2:] {
		switch o := obj.(type) {
		case *widget.Hyperlink:
			links++
		case *widget.Label:
			if o.Text == "…" {
				ellipses++
			}
		}
	}
	return links, ellipses
}

// Every page of a multi-page gallery must place its tiles, and the scrollable
// content height (layout.minHeight, which the scroll renderer turns into the
// content size) must match the bottom of the last tile — no dead space below
// the content ("scroll past the end") and no page left blank.
func TestEveryPagePlacesAndScrollRangeMatchesContent(t *testing.T) {
	dir := t.TempDir()
	writeTestImages(t, dir, 23) // 4 pages: 6, 6, 6, 5

	viewer, _ := setupTestGallery(t, dir, 6, fyne.NewSize(1024, 768))
	forceGridLayout(viewer, 1024, 700)

	if viewer.maxPages != 4 {
		t.Fatalf("maxPages = %d, want 4", viewer.maxPages)
	}
	for page := 0; page < viewer.maxPages; page++ {
		viewer.ChangePage(page)
		settleLayout(viewer)
		forceGridLayout(viewer, 1024, 700)

		want := 6
		if page == viewer.maxPages-1 {
			want = 23 - page*6
		}
		if len(viewer.layout.tiles) != want {
			t.Fatalf("page %d: placed %d tiles, want %d", page, len(viewer.layout.tiles), want)
		}
		for i, tile := range viewer.layout.tiles {
			if tile.Size().Height <= 0 || tile.Position().Y < 0 {
				t.Fatalf("page %d tile %d not laid out: pos=%v size=%v",
					page, i, tile.Position(), tile.Size())
			}
		}
		bottom := contentBottom(viewer)
		if bottom <= 0 {
			t.Fatalf("page %d: content bottom = %v, want > 0", page, bottom)
		}
		// minHeight drives the scroll content size; it must not exceed the
		// real content bottom (dead space => scroll past the end), allowing
		// for the trailing row gap the layout reserves.
		if slack := viewer.layout.minHeight - bottom; slack > 6 {
			t.Fatalf("page %d: minHeight %.1f exceeds content bottom %.1f by %.1f (scroll past the end)",
				page, viewer.layout.minHeight, bottom, slack)
		}
		fmt.Printf("page %d: tiles=%d bottom=%.1f minHeight=%.1f\n",
			page, len(viewer.layout.tiles), bottom, viewer.layout.minHeight)
	}
}

// An empty result (a tag query that matched nothing) must clear the grid and
// its scrollable height: keeping the previous page's minHeight leaves a tall
// blank area below nothing that can be scrolled past.
func TestEmptyGalleryClearsScrollRange(t *testing.T) {
	dir := t.TempDir()
	writeTestImages(t, dir, 40) // 2 pages at 20 per page

	viewer, _ := setupTestGallery(t, dir, 20, fyne.NewSize(1024, 768))
	forceGridLayout(viewer, 1024, 700)
	if viewer.layout.minHeight <= 700 {
		t.Fatalf("precondition: minHeight = %v, want > viewport", viewer.layout.minHeight)
	}

	viewer.imageFiles = nil
	viewer.ChangeGallery()
	settleLayout(viewer)
	forceGridLayout(viewer, 1024, 700)

	if len(viewer.layout.tiles) != 0 {
		t.Fatalf("tiles = %d, want 0", len(viewer.layout.tiles))
	}
	if viewer.layout.minHeight > 700 {
		t.Fatalf("minHeight = %v after clearing, want <= viewport (no dead scroll space)",
			viewer.layout.minHeight)
	}
}

// The size watcher is stacked below the scroll container, so the window's
// layout cascade resizes it *before* the scroll resizes the grid: at the
// moment the pagination is rebuilt, grid.Size() is still stale (0x0 at
// startup). The reported width must drive the slot count, or a wide window is
// stuck showing only the first/last page links ("missing pages").
func TestPaginationUsesReportedGridWidth(t *testing.T) {
	dir := t.TempDir()
	writeTestImages(t, dir, 72) // 12 pages at 6 per page

	viewer, _ := setupTestGallery(t, dir, 6, fyne.NewSize(1024, 768))
	if viewer.layout.grid.Size().Width != 0 {
		t.Skipf("precondition: grid already sized %v", viewer.layout.grid.Size())
	}

	// Simulate the cascade: the size watcher reports the real grid width
	// while the grid itself has not been resized yet.
	viewer.sizeWatcher.Resize(fyne.NewSize(1024, 700))

	// 1024px fits 5 numbered page links (paginationSlotCount(1024) == 5);
	// with 12 pages the middle range elides to one "…".
	links, ellipses := countPageLinks(viewer)
	if links != 5 || ellipses != 1 {
		t.Fatalf("after the size watcher reports 1024px: links=%d ellipses=%d, "+
			"want 5 links and 1 ellipsis (grid size still %v)",
			links, ellipses, viewer.layout.grid.Size())
	}
}

// Two overlapping placements (rapid page changes): the mutex serialises them,
// but goroutines do not acquire it in launch order. A placement whose sequence
// is older than one already installed must skip, so the newest request wins
// even when it runs first — otherwise the stale page's tiles overwrite the
// newer page's and its thumbnails are dropped as "stale", leaving the page
// blank (placeholders).
func TestStalePlacementSkips(t *testing.T) {
	dir := t.TempDir()
	writeTestImages(t, dir, 40) // 2 pages at 20 per page

	viewer, _ := setupTestGallery(t, dir, 20, fyne.NewSize(1024, 768))
	settleLayout(viewer)

	// A newer placement (page 1, seq 9) wins the lock and installs first...
	viewer.layout.placeTiles(viewer.imageFiles, 20, 9)
	settleLayout(viewer)

	// ...then a stale page-0 placement (seq 4) runs and must skip.
	viewer.layout.placeTiles(viewer.imageFiles, 0, 4)
	settleLayout(viewer)

	// Page 1's tiles must still be installed, not the stale page 0's.
	if len(viewer.layout.tiles) != 20 {
		t.Fatalf("tiles = %d, want 20", len(viewer.layout.tiles))
	}
	for i, tile := range viewer.layout.tiles {
		if tile.Info != viewer.imageFiles[20+i] {
			t.Fatalf("tile %d holds %q, want page 1's entry %q (stale placement overwrote it)",
				i, tile.Info.Path, viewer.imageFiles[20+i].Path)
		}
	}
}
