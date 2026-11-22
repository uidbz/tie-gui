package ui

// Home page refresh behavior: recorded plays must reach the shelves without
// the user having to navigate away and back.

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/data"
)

func newTestHomeView() *homeView {
	// A page with a cover store but no session: the fake builds below carry no
	// albums or tracks, so nothing tries to fetch artwork.
	return newHomeView(&browsePage{covers: newCoverStore(nil)})
}

func TestHomeRefreshWhileLoadingRebuilds(t *testing.T) {
	newTestApp(t)
	h := newTestHomeView()
	var builds atomic.Int32
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	h.buildFn = func() (data.Home, error) {
		if builds.Add(1) == 1 {
			close(firstStarted)
			<-releaseFirst
		}
		return data.Home{
			Built:   time.Now(),
			Shelves: []data.Shelf{{ID: "test", Title: "Test"}},
		}, nil
	}

	h.load()
	<-firstStarted
	// A play is recorded before the in-flight (pre-play) build lands.
	h.refresh()
	if !h.reloadPending {
		t.Fatal("refresh during an in-flight build was dropped")
	}
	close(releaseFirst)
	waitForCond(t, "home rebuilt after a pending refresh", func() bool {
		return builds.Load() == 2 && !h.loading && !h.reloadPending
	})
	if h.built.IsZero() || len(h.home.Shelves) != 1 {
		t.Fatalf("second build not rendered: built=%v shelves=%d", h.built, len(h.home.Shelves))
	}
}

func TestHomeRefreshWhenIdleReloadsNow(t *testing.T) {
	newTestApp(t)
	h := newTestHomeView()
	var builds atomic.Int32
	h.buildFn = func() (data.Home, error) {
		builds.Add(1)
		return data.Home{Built: time.Now()}, nil
	}
	h.load()
	waitForCond(t, "first home build", func() bool { return builds.Load() == 1 && !h.loading })

	first := h.built
	h.refresh()
	waitForCond(t, "home rebuilt", func() bool {
		return builds.Load() == 2 && !h.loading && h.built.After(first)
	})
}

// The startup Home build and the history recorder's first drain race: a play
// recorded while the build is in flight marks the page stale, and the finished
// (pre-play) result must not become final. Common on mobile, where the Home
// page's several round trips outlast the local play log drain.
func TestHomeInvalidatedDuringBuildReloads(t *testing.T) {
	newTestApp(t)
	h := newTestHomeView()
	var builds atomic.Int32
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	h.buildFn = func() (data.Home, error) {
		if builds.Add(1) == 1 {
			close(firstStarted)
			<-releaseFirst
		}
		return data.Home{
			Built:   time.Now(),
			Shelves: []data.Shelf{{ID: "test", Title: "Test"}},
		}, nil
	}

	h.load()
	<-firstStarted
	h.invalidate() // a play was recorded while the build ran
	close(releaseFirst)
	waitForCond(t, "home rebuilt after the mid-build invalidation", func() bool {
		return builds.Load() == 2 && !h.loading && !h.stale
	})
	if len(h.home.Shelves) != 1 {
		t.Fatalf("rebuilt home shelves = %d", len(h.home.Shelves))
	}
}
