package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/uidbz/tie/client"

	"github.com/uidbz/tie-gui/gallery"
	"github.com/uidbz/tie-gui/offline"
)

// Offline mode ("Bandcamp style"): pinned subjects — images, archives and
// recursive directories — live in a local mirror of the tie collection (a
// real .tie database opened in tie's direct mode, see the offline package)
// plus a content-addressed blob store. Toggling "Work offline" swaps the
// live tie client (tieRef) for the mirror's direct-mode client: every query,
// the files tree and the tag lists then answer from the pinned closure, and
// readers fetch content from the blob store instead of a filehost.

// prefOffline is the Preferences key remembering whether the app starts in
// offline mode.
const prefOffline = "offline.enabled"

var (
	// offMgr owns this run's mirror stores (one per collection, cached
	// process-wide by the offline package — direct mode locks the file).
	offMgr *offline.Manager
	// offStore is the mirror of the ACTIVE collection. It is open in both
	// modes: online it answers the pin manifest so download/remove actions
	// and pin badges work; offline it IS the data source. Atomic because
	// fetch goroutines read it while the UI goroutine swaps it on a
	// collection switch.
	offStore atomic.Pointer[offline.Store]
	// offlineOn says the live tie client currently IS the mirror.
	offlineOn atomic.Bool
)

// offlineDir is tie-view's offline root: one .tie mirror per collection plus
// the shared blob store, under the app's config dir ($FILESDIR on Android,
// so downloads survive reinstalls).
func offlineDir() string {
	return filepath.Join(quickTagConfigDir(), "offline")
}

// offlineBlobs returns the local blob store backing tc when tc is an
// offline mirror client — readers built through it must fetch content by
// hash from disk, not from a (nonexistent) filehost. nil = live network
// client (or no store open).
func offlineBlobs(tc *client.TieClient) *offline.BlobStore {
	if tc != nil && tc.Config.TripleStoreFile != "" {
		if s := offStore.Load(); s != nil {
			return s.Blobs
		}
	}
	return nil
}

// openOffline (re)opens the mirror for the named collection. Managers
// refcount, so switching back to a collection reuses its already-open store.
// A failure closes the offline mode: there is no mirror to be offline with.
func openOffline(name string) error {
	if offMgr == nil {
		return errors.New("offline manager not initialized")
	}
	store, err := offMgr.Store(name)
	if err != nil {
		offStore.Store(nil)
		return err
	}
	offStore.Store(store)
	return nil
}

// newOfflineSync builds a sync engine for pinning from the LIVE remote client
// into the current mirror. Returns nil when offline (nothing to download
// from) or without a mirror.
func newOfflineSync(ref *tieRef) *offline.Sync {
	if offlineOn.Load() {
		return nil
	}
	s := offStore.Load()
	if s == nil {
		return nil
	}
	tc := ref.get()
	return offline.NewSync(tc, tieFileHost(tc), s)
}

// flushWriteback replays the offline edits (tags, ratings, favorites) made
// against the mirror back onto the live remote. Best-effort and off the UI
// goroutine: failures are logged, and a later pin sync or online session
// retries (the baseline snapshot only moves when a replay succeeds).
func flushWriteback(live *client.TieClient) {
	s := offStore.Load()
	if s == nil || live == nil || !s.HasWriteback() {
		return
	}
	go func() {
		sum, err := s.ApplyWriteback(context.Background(), live)
		if sum.Applied > 0 || err != nil {
			fmt.Println("offline writeback:", sum.String(), err)
		}
	}()
}

// runOfflineGC reclaims offline disk space in the background: blobs no
// mirror references anymore and mirror stores of collections that left the
// tie config. It aborts harmlessly if a store is busy.
func runOfflineGC(collections []string) {
	go func() {
		removed, err := offline.GarbageCollect(offlineDir(), collections)
		if err != nil {
			fmt.Println("offline gc:", err)
		} else if removed > 0 {
			fmt.Printf("offline gc: removed %d unreferenced blob(s)\n", removed)
		}
	}()
}

// --- current tie directory (the "Download folder" target) ---------------

var (
	curTieDirMu sync.Mutex
	curTieUID   client.DirUID
	curTieLabel string
)

// setCurTieDir records the directory whose listing the gallery is showing
// (called from fetch goroutines by tieFSTree.showDir/showDirUID).
func setCurTieDir(uid client.DirUID, label string) {
	curTieDirMu.Lock()
	curTieUID, curTieLabel = uid, label
	curTieDirMu.Unlock()
}

// clearCurTieDir drops the target: the gallery now shows a tag query, an
// archive's members, local content or nothing.
func clearCurTieDir() {
	curTieDirMu.Lock()
	curTieUID, curTieLabel = "", ""
	curTieDirMu.Unlock()
}

// getCurTieDir returns the directory the gallery last browsed ("" = none).
func getCurTieDir() (client.DirUID, string) {
	curTieDirMu.Lock()
	defer curTieDirMu.Unlock()
	return curTieUID, curTieLabel
}

// --- download / remove actions ------------------------------------------

// pinTarget is one download action: the subject to pin, whether it is a
// recursive directory pin, and its display label.
type pinTarget struct {
	uid   string
	isDir bool
	label string
}

// pinDownload asks before pinning — for directories the ask follows a size
// estimate walked off the UI goroutine, so downloading a whole subtree over
// a phone connection is not a one-tap accident — then runs the sync with a
// cancellable progress dialog. done runs on the UI goroutine afterwards.
func pinDownload(win fyne.Window, sync *offline.Sync, t pinTarget, done func()) {
	ask := func(note string) {
		dialog.ShowConfirm("Download for offline use",
			fmt.Sprintf("Download %s%s?", t.label, note),
			func(ok bool) {
				if ok {
					runPin(win, sync, t, done)
				}
			}, win)
	}
	if !t.isDir {
		ask("")
		return
	}
	go func() {
		est, err := sync.EstimateDir(context.Background(), t.uid)
		fyne.Do(func() {
			if err != nil {
				dialog.ShowError(fmt.Errorf("estimating download size: %w", err), win)
				return
			}
			note := fmt.Sprintf(" (%d %s, about %s)", est.Files,
				pluralN(est.Files, "file", "files"), formatBytes(est.Bytes))
			ask(note)
		})
	}()
}

// runPin pins the target and mirrors it. The pin row exists from the start
// (the sync records its outcome on it), so a cancelled or failed download
// stays visible as an incomplete pin that can be retried or removed.
func runPin(win fyne.Window, sync *offline.Sync, t pinTarget, done func()) {
	ctx, cancel := context.WithCancel(context.Background())
	status := widget.NewLabel("Preparing…")
	bar := widget.NewProgressBar() // indeterminate until the total is known
	content := container.NewBorder(nil, nil, nil,
		widget.NewButtonWithIcon("Cancel", theme.CancelIcon(), cancel),
		container.NewVBox(status, bar))
	dlg := dialog.NewCustom("Downloading "+t.label, "Close", content, win)
	dlg.Resize(fyne.NewSize(420, 160))
	dlg.Show()

	progress := func(ev offline.ProgressEvent) {
		fyne.Do(func() {
			if ev.Total > 0 {
				bar.Min, bar.Max = 0, float64(ev.Total)
				bar.SetValue(float64(ev.Done))
				status.SetText(fmt.Sprintf("%d/%d — %s", ev.Done, ev.Total, ev.Label))
			} else {
				status.SetText(fmt.Sprintf("%d — %s", ev.Done, ev.Label))
			}
		})
	}
	go func() {
		var err error
		if t.isDir {
			err = sync.PinDir(ctx, t.uid, offline.KindDir, t.label, progress)
		} else {
			err = sync.PinSubject(ctx, t.uid, offline.KindSubject, t.label, progress)
		}
		fyne.Do(func() {
			dlg.Hide()
			if err != nil && !errors.Is(err, context.Canceled) {
				dialog.ShowError(fmt.Errorf(
					"download failed (kept as an incomplete pin — retry or remove): %w", err), win)
			}
			if done != nil {
				done()
			}
		})
	}()
}

// removeDownload unpins the subject: the pin row goes, and blobs no other
// pin still needs are pruned from the local store.
func removeDownload(win fyne.Window, sync *offline.Sync, uid string, done func()) {
	go func() {
		err := sync.Unpin(context.Background(), uid)
		fyne.Do(func() {
			if err != nil {
				dialog.ShowError(fmt.Errorf("removing download: %w", err), win)
				return
			}
			if done != nil {
				done()
			}
		})
	}()
}

// showDownloaded replaces the gallery with everything pinned for offline
// use. Pin rows carry the mirrored attributes, so buildReaders classifies
// them like any query result; the query runs against the mirror in both
// modes (the pin manifest lives there).
func showDownloaded(viewer *gallery.Gallery, browseDir func(client.DirUID)) {
	s := offStore.Load()
	if s == nil {
		return
	}
	clearCurTieDir()
	fetchGallery(viewer, func() []gallery.CustomReader {
		rows, _, err := s.Client.Query(client.QuerySpec{
			HasRelation: offline.RelPin,
			Expand:      true,
			Limit:       -1,
		})
		if err != nil && !errors.Is(err, client.ErrNotFound) {
			fmt.Println("Error listing downloads:", err)
			return nil
		}
		return buildReaders(viewer, s.Client, rows, browseDir)
	})
}

// --- small shared formatting ---------------------------------------------

// formatBytes renders a byte count with one decimal (1.4 GB).
func formatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

// pluralN picks the singular/plural noun for a count.
func pluralN(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
