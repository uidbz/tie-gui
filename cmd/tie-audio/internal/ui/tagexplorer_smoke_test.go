package ui

// Live integration test for the tag explorer: builds the real App against the
// tie test-env with BrowseView=tags, waits for the index, composes a filter,
// and hands it back to the cover wall. Skipped unless the test-env runs.

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/config"
	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/data"
	"github.com/uidbz/tie-gui/tiestyle"
)

func TestTagExplorerLiveIntegration(t *testing.T) {
	requireSmokeEnv(t)
	t.Setenv("FILESDIR", t.TempDir())
	newTestApp(t)
	tiestyle.Apply(fyne.CurrentApp())

	cfg := config.Default()
	cfg.TieConfig = smokeTieConfig(t)
	cfg.Backend = config.BackendPwplay
	cfg.BrowseView = config.BrowseTags
	cfg.StartupPage = config.StartupLatest
	session := data.NewSession(cfg)
	ensureSmokeAlbums(t, session)
	session.Backend = &statusErrBackend{}

	win := test.NewWindow(nil)
	a := NewApp(win, session)
	a.player.Stop()
	win.SetContent(a.Root())
	win.Resize(fyne.NewSize(1200, 800))

	waitForCond(t, "tag explorer index", func() bool {
		return a.browse.tagExplorer != nil && a.browse.tagExplorer.idx != nil
	})
	x := a.browse.tagExplorer
	if got := x.idx.CountMatching([]string{smokeTag}, nil); got < 2 {
		t.Fatalf("smoketest albums in tag index = %d, want at least 2", got)
	}
	if !a.browse.tagExplorerOpen() {
		t.Fatal("tag explorer is not marked open in BrowseView=tags")
	}

	x.toggleTag(smokeTag)
	if !x.isIncluded(smokeTag) {
		t.Fatalf("toggle did not include %q: %v", smokeTag, x.include)
	}
	if got := len(x.idx.MatchingAlbums(x.include, x.exclude)); got < 2 {
		t.Fatalf("filter matches %d albums, want at least 2", got)
	}

	// Opening an album from the explorer and coming back must restore the
	// explorer, not the cover wall (desktop BrowseView=tags).
	x.page.openAlbum(x.idx.MatchingAlbums(x.include, x.exclude)[0])
	waitForCond(t, "album opens from the explorer", func() bool { return a.browse.albumOpen })
	a.browse.showBrowse()
	waitForCond(t, "explorer restored after album", func() bool { return a.browse.tagExplorerOpen() })

	x.showOnWall()
	waitForCond(t, "wall fed from explorer filter", func() bool {
		return a.browse.feed == feedTags && len(a.browse.albums) >= 2
	})
	if a.session.Cfg.BrowseView != config.BrowseCovers {
		t.Errorf("BrowseView = %q after Show albums, want covers", a.session.Cfg.BrowseView)
	}
	if !contains(win.Content(), a.browse.viewer.Content) {
		t.Error("Show albums did not restore the cover wall")
	}
}
