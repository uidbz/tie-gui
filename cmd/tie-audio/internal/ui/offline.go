package ui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/config"
	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/data"
	"github.com/uidbz/tie-gui/offline"
)

// Offline download controls ("Bandcamp mode"): pin an album — its whole
// directory subtree, or the archive/track blob — into the app's local mirror
// so it stays playable in offline mode. The heavy lifting is offline.Sync;
// this file is the button, the tile-menu items, and the progress dialog.

// offlineDir is the root holding this app's offline stores (the pinned
// mirror .tie files and blob caches). A package var so tests can point it at
// a scratch directory instead of the user's real state dir.
var offlineDir = func() string { return filepath.Join(config.StateDir(), "offline") }

// downloadAvailable reports whether an album can be (un)pinned from this
// session: online, with a working mirror. Playlists pin too: PinPlaylist
// mirrors the playlist row, its entry tracks (blobs included) and their
// album rows, so the queue plays end to end offline.
func (b *browsePage) downloadAvailable(a data.Album) bool {
	s := b.sess()
	return s != nil && s.Mirror != nil && !s.OfflineMode()
}

// downloadControl returns the album header's download button row, or nil when
// this session cannot download. The row re-labels itself from the pin
// manifest: "Download" while unpinned, a ✓ once synced (tapping re-downloads)
// plus a Remove button; a pin whose last sync failed offers a retry icon.
func (b *browsePage) downloadControl(a data.Album) fyne.CanvasObject {
	if !b.downloadAvailable(a) {
		return nil
	}
	c := &downloadControl{page: b, album: a}
	if _, _, err := b.sess().PinState(a.UID); err != nil {
		return nil
	}
	c.btn = widget.NewButtonWithIcon("", theme.DownloadIcon(), func() {
		c.confirm(c.pinned)
	})
	c.remove = widget.NewButtonWithIcon("", theme.DeleteIcon(), func() {
		dialog.ShowConfirm("Remove download",
			fmt.Sprintf("Remove “%s” from the downloaded albums?", downloadTitle(a)),
			func(ok bool) {
				if ok {
					c.removeDownload()
				}
			}, b.win)
	})
	c.refresh()
	return container.NewHBox(c.btn, c.remove)
}

// downloadControl is the header button pair for one album, kept in sync with
// the pin manifest (the sync goroutines report back through refresh).
type downloadControl struct {
	page   *browsePage
	album  data.Album
	btn    *widget.Button
	remove *widget.Button
	pinned bool
}

// refresh re-reads the pin state and re-labels the buttons. The menu variant
// has no buttons; it only tracks the pinned flag.
func (c *downloadControl) refresh() {
	pin, pinned, err := c.page.sess().PinState(c.album.UID)
	if err != nil {
		return
	}
	c.pinned = pinned
	if c.btn == nil {
		return
	}
	c.remove.Hidden = !pinned
	switch {
	case !pinned:
		c.btn.SetIcon(theme.DownloadIcon())
		c.btn.Importance = widget.HighImportance
	case pin.SyncError != "":
		c.btn.SetIcon(theme.ViewRefreshIcon())
		c.btn.Importance = widget.HighImportance
	default:
		c.btn.SetIcon(theme.ConfirmIcon())
		c.btn.Importance = widget.MediumImportance
	}
	c.btn.Refresh()
	c.remove.Refresh()
}

// downloadTitle labels an album in the download dialogs.
func downloadTitle(a data.Album) string {
	if a.Title != "" {
		return a.Title
	}
	return offline.Truncate(a.UID)
}

// confirm asks before pinning: for a directory album the ask follows a size
// estimate walked off the UI goroutine (downloading a whole library subtree
// over a phone connection should not be a one-tap accident).
func (c *downloadControl) confirm(resync bool) {
	s := c.page.sess()
	sync := s.OfflineSync()
	if sync == nil {
		return
	}
	a := c.album
	ask := func(note string) {
		verb := "Download"
		if resync {
			verb = "Re-download"
		}
		dialog.ShowConfirm(verb+" for offline use",
			fmt.Sprintf("%s “%s”%s?", verb, downloadTitle(a), note),
			func(ok bool) {
				if ok {
					c.run(sync)
				}
			}, c.page.win)
	}
	if a.Kind != data.AlbumDir && a.Kind != data.AlbumPlaylist {
		ask("")
		return
	}
	// The menu variant has no header button to park while the walk runs.
	if c.btn != nil {
		c.btn.Disable()
	}
	go func() {
		var est offline.Estimate
		var err error
		if a.Kind == data.AlbumPlaylist {
			est, err = sync.EstimatePlaylist(context.Background(), a.UID)
		} else {
			est, err = sync.EstimateDir(context.Background(), a.UID)
		}
		fyne.Do(func() {
			if c.btn != nil {
				c.btn.Enable()
			}
			if err != nil {
				dialog.ShowError(fmt.Errorf("estimating download size: %w", err), c.page.win)
				return
			}
			note := fmt.Sprintf(" (%d %s, about %s)", est.Files,
				plural(est.Files, "file", "files"), formatBytes(est.Bytes))
			ask(note)
		})
	}()
}

// run pins the album and mirrors it, showing a cancellable progress dialog.
// The pin row exists from the start (the sync records its outcome on it), so
// a cancelled or failed download stays visible as an incomplete pin that can
// be retried or removed.
func (c *downloadControl) run(sync *offline.Sync) {
	a := c.album
	ctx, cancel := context.WithCancel(context.Background())
	status := widget.NewLabel("Preparing…")
	bar := widget.NewProgressBar() // indeterminate until the total is known
	content := container.NewBorder(nil, nil, nil,
		widget.NewButtonWithIcon("Cancel", theme.CancelIcon(), cancel),
		container.NewVBox(status, bar))
	dlg := dialog.NewCustom("Downloading "+downloadTitle(a), "Close", content, c.page.win)
	dlg.Resize(fyne.NewSize(420, 160))
	dlg.Show()

	isDir := a.Kind == data.AlbumDir
	go func() {
		var err error
		if a.Kind == data.AlbumPlaylist {
			err = sync.PinPlaylist(ctx, a.UID, downloadTitle(a), func(ev offline.ProgressEvent) {
				fyne.Do(func() {
					if ev.Total > 0 {
						bar.Min, bar.Max = 0, float64(ev.Total)
						bar.SetValue(float64(ev.Done))
						status.SetText(fmt.Sprintf("%d/%d — %s", ev.Done, ev.Total, ev.Label))
					} else {
						status.SetText(fmt.Sprintf("%d — %s", ev.Done, ev.Label))
					}
				})
			})
		} else {
			err = sync.PinAlbum(ctx, a.UID, isDir, downloadTitle(a), func(ev offline.ProgressEvent) {
				fyne.Do(func() {
					if ev.Total > 0 {
						bar.Min, bar.Max = 0, float64(ev.Total)
						bar.SetValue(float64(ev.Done))
						status.SetText(fmt.Sprintf("%d/%d — %s", ev.Done, ev.Total, ev.Label))
					} else {
						status.SetText(fmt.Sprintf("%d — %s", ev.Done, ev.Label))
					}
				})
			})
		}
		fyne.Do(func() {
			dlg.Hide()
			if err != nil && !errors.Is(err, context.Canceled) {
				dialog.ShowError(fmt.Errorf(
					"download failed (kept as an incomplete pin — retry or remove): %w", err), c.page.win)
			}
			// New blobs can carry artwork the wall probed as missing.
			c.page.covers.Clear()
			if c.page.feed == feedPinned {
				c.page.refreshPinned()
			}
			c.refresh()
		})
	}()
}

// removeDownload unpins the album: the pin row goes, and blobs no other pin
// still needs are pruned from the local store.
func (c *downloadControl) removeDownload() {
	sync := c.page.sess().OfflineSync()
	if sync == nil {
		return
	}
	go func() {
		err := sync.Unpin(context.Background(), c.album.UID)
		fyne.Do(func() {
			if err != nil {
				dialog.ShowError(fmt.Errorf("removing download: %w", err), c.page.win)
				return
			}
			if c.page.feed == feedPinned {
				c.page.refreshPinned()
			} else {
				c.refresh()
			}
		})
	}()
}

// downloadMenuItems adds the pin actions to an album tile's popup menu.
func (b *browsePage) downloadMenuItems(a data.Album) []*fyne.MenuItem {
	if !b.downloadAvailable(a) {
		return nil
	}
	pin, pinned, err := b.sess().PinState(a.UID)
	if err != nil {
		return nil
	}
	start := func() {
		c := &downloadControl{page: b, album: a, pinned: pinned}
		c.confirm(pinned)
	}
	if !pinned {
		return []*fyne.MenuItem{fyne.NewMenuItem("Download for offline…", start)}
	}
	if pin.SyncError != "" {
		return []*fyne.MenuItem{fyne.NewMenuItem("Retry download", start)}
	}
	return []*fyne.MenuItem{
		fyne.NewMenuItem("Re-download", start),
		fyne.NewMenuItem("Remove download", func() {
			c := &downloadControl{page: b, album: a, pinned: true}
			c.removeDownload()
		}),
	}
}
