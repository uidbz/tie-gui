package ui

import (
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/config"
	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/data"
	"github.com/uidbz/tie-gui/tiestyle"
)

func newTagExplorerTest(t *testing.T, compact bool) (*tagExplorer, *browsePage, *data.TagIndex) {
	t.Helper()
	newTestApp(t)
	tiestyle.Apply(fyne.CurrentApp())
	t.Setenv("FILESDIR", t.TempDir())
	w := test.NewWindow(nil)
	page := &browsePage{win: w, compact: compact}
	page.session.Store(&data.Session{Cfg: config.AppConfig{}})

	albums := []data.Album{
		{UID: "a", Title: "A", Artist: "Artist One", Year: "1959", Tags: []string{"rock", "live"}, TrackCount: 3},
		{UID: "b", Title: "B", Artist: "Artist Two", Year: "1969", Tags: []string{"rock"}, TrackCount: 2},
		{UID: "c", Title: "C", Artist: "Artist One", Year: "1965", Tags: []string{"jazz", "live"}, TrackCount: 4},
		{UID: "d", Title: "D", Tags: nil},
	}
	idx := data.BuildTagIndex(albums, []string{"rock", "live", "jazz", "unused"}, []string{"jazz"})
	x := newTagExplorer(page)
	page.tagExplorer = x
	x.idx = idx
	x.loadedAt = time.Now()
	x.seeded = true
	x.fav = map[string]bool{"jazz": true}
	w.SetContent(x.Object())
	w.Resize(fyne.NewSize(1000, 700))
	return x, page, idx
}

func TestTagExplorerToggleAndRefine(t *testing.T) {
	x, _, _ := newTagExplorerTest(t, false)

	x.toggleTag("rock")
	if !x.isIncluded("rock") || x.filterTitle() != "rock" {
		t.Fatalf("after toggle: include=%v title=%q", x.include, x.filterTitle())
	}
	if len(x.include) != 1 {
		t.Fatalf("include = %v, want [rock]", x.include)
	}

	x.includeTag("live")
	if !x.isIncluded("live") || x.filterTitle() != "rock + live" {
		t.Fatalf("after refine: include=%v title=%q", x.include, x.filterTitle())
	}
	// The album strip has one match (A) and the detail title reflects both
	// tags; the cloud/list state must update in place.
	if got := len(x.idx.MatchingAlbums(x.include, x.exclude)); got != 1 {
		t.Errorf("matching albums = %d, want 1", got)
	}

	x.excludeTag("live")
	if x.isIncluded("live") || !x.isExcluded("live") {
		t.Fatalf("live not excluded: include=%v exclude=%v", x.include, x.exclude)
	}
	// rock minus live leaves B.
	if got := len(x.idx.MatchingAlbums(x.include, x.exclude)); got != 1 {
		t.Errorf("matching after exclude = %d, want 1", got)
	}

	x.toggleTag("rock")
	if len(x.include) != 0 || len(x.exclude) != 1 {
		t.Fatalf("toggling the include off left include=%v exclude=%v", x.include, x.exclude)
	}
	if x.detailOpen {
		t.Error("desktop detail flag changed")
	}

	x.clearFilter()
	if len(x.include) != 0 || len(x.exclude) != 0 {
		t.Fatalf("clear left %v / %v", x.include, x.exclude)
	}
}

func TestTagExplorerSearchActivatesFirstMatch(t *testing.T) {
	x, _, _ := newTagExplorerTest(t, false)
	x.search.SetText("jaz")
	x.activateFirstMatch()
	if !x.isIncluded("jazz") {
		t.Fatalf("search did not include the first match: %v", x.include)
	}
}

func TestTagExplorerCompactDetailBack(t *testing.T) {
	x, _, _ := newTagExplorerTest(t, true)
	x.detailOpen = false

	x.toggleTag("rock")
	if !x.detailOpen || x.detailBox.Visible() == false {
		t.Fatalf("compact toggle did not open the detail (open=%v)", x.detailOpen)
	}
	if x.bodyBox.Visible() {
		t.Error("compact browser body is still visible under the detail")
	}
	if !x.back() || x.detailOpen {
		t.Fatalf("first back did not close detail: open=%v", x.detailOpen)
	}
	if !x.back() || len(x.include) != 0 {
		t.Fatalf("second back did not clear filter: %v", x.include)
	}
	if x.back() {
		t.Error("empty explorer reported a handled back")
	}
}

func TestTagExplorerCompactReturnsFromAlbum(t *testing.T) {
	x, page, _ := newTagExplorerTest(t, true)
	if x == nil {
		t.Fatal("no explorer")
	}
	// Simulate opening an album from the compact explorer: the flag is set by
	// tagExplorer.openAlbum and showBrowse is the album page's Back target.
	page.explorerOpen = false
	page.explorerReturn = true
	page.showBrowse()
	if !page.tagExplorerOpen() {
		t.Fatal("Back from an explorer album did not restore the explorer")
	}
	if page.explorerReturn {
		t.Error("explorer return flag survived the restore")
	}
}

func TestTagExplorerShowOnWallPassesFilter(t *testing.T) {
	x, _, _ := newTagExplorerTest(t, false)
	var gotIn, gotEx []string
	x.applyFn = func(in, ex []string) {
		gotIn, gotEx = in, ex
	}
	x.includeTag("rock")
	x.excludeTag("live")
	x.showOnWall()
	if len(gotIn) != 1 || gotIn[0] != "rock" || len(gotEx) != 1 || gotEx[0] != "live" {
		t.Fatalf("applied filter = %v / %v, want [rock] / [live]", gotIn, gotEx)
	}
}

func TestTagExplorerStarHook(t *testing.T) {
	x, _, _ := newTagExplorerTest(t, false)
	var gotTag string
	var gotOn bool
	x.starFn = func(tag string, on bool) { gotTag, gotOn = tag, on }
	x.setStar("rock", true)
	if gotTag != "rock" || !gotOn || !x.fav["rock"] {
		t.Fatalf("star hook = %q/%v, fav=%v", gotTag, gotOn, x.fav["rock"])
	}
}

func TestTagExplorerListUpdatesFacetState(t *testing.T) {
	x, _, _ := newTagExplorerTest(t, false)
	x.setMode(config.TagExplorerList)
	x.toggleTag("rock")
	found := false
	for _, tag := range x.listTags {
		if tag.Name == "rock" {
			found = true
			if !tag.Included {
				t.Errorf("list row for rock did not gain the included state: %+v", tag)
			}
		}
	}
	if !found {
		t.Fatal("rock missing from the list")
	}
}

func TestTagExplorerUnusedToggle(t *testing.T) {
	x, _, _ := newTagExplorerTest(t, false)
	if x.showUnused {
		t.Fatal("unused tags visible by default")
	}
	x.toggleUnused()
	if !x.showUnused {
		t.Fatal("toggle did not show unused tags")
	}
	// The virtualized list is the easiest place to assert the registry-only
	// tag is present: switch modes and inspect the generated tag slice.
	x.setMode(config.TagExplorerList)
	found := false
	for _, tag := range x.listTags {
		if tag.Name == "unused" && tag.Unused {
			found = true
		}
	}
	if !found {
		t.Fatalf("unused tag missing from %v", x.listTags)
	}
}

func TestTagExplorerCompactDefaultsToList(t *testing.T) {
	// newTagExplorerTest builds through newTagExplorer, which reads the config;
	// an unset TagExplorerView must choose the touch-friendly list.
	x, _, _ := newTagExplorerTest(t, true)
	if x.mode != config.TagExplorerList {
		t.Errorf("compact default mode = %q, want list", x.mode)
	}
}

func TestValidBrowseViewIncludesTags(t *testing.T) {
	for _, view := range []string{config.BrowseCovers, config.BrowseTable, config.BrowseTags, config.BrowseNowPlaying} {
		if !config.ValidBrowseView(view) {
			t.Errorf("ValidBrowseView(%q) = false", view)
		}
	}
	if config.ValidBrowseView("bogus") {
		t.Error("ValidBrowseView accepted an unknown view")
	}
}

func TestCloudFontSizeMonotonic(t *testing.T) {
	prev := float32(0)
	for _, count := range []int{1, 2, 10, 100} {
		size := cloudFontSize(count, 100)
		if size < prev {
			t.Fatalf("font size fell from %v to %v at count %d", prev, size, count)
		}
		prev = size
	}
	if cloudFontSize(0, 100) != theme.TextSize() {
		t.Error("unused tag should keep the base size")
	}
}
