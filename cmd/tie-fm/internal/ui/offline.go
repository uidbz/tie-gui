package ui

import (
	"context"
	"errors"
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/uidbz/tie/client"

	"github.com/uidbz/tie-gui/cmd/tie-fm/internal/fs"
	"github.com/uidbz/tie-gui/offline"
)

// Offline pin actions: the context-menu entries that download tie entries
// (and whole directory subtrees) into the app's local mirror so they stay
// readable in "Work offline" mode. The mirror itself is owned by main (see
// main.go bindTie); this file is just the menu plumbing and the progress
// dialog — the heavy lifting is offline.Sync. User docs: docs/OFFLINE.md.

var (
	// offlineSyncFn returns a sync engine (live client + filehost + current
	// store) when online with a working mirror; nil otherwise.
	offlineSyncFn func() *offline.Sync
	// offlineStoreFn returns the mirror store of the current collection —
	// open in both modes, it answers the pin manifest.
	offlineStoreFn func() *offline.Store
)

// SetOfflineHooks wires the offline store and sync engine into the file
// manager's context menus. main() calls it once at startup.
func SetOfflineHooks(sync func() *offline.Sync, store func() *offline.Store) {
	offlineSyncFn = sync
	offlineStoreFn = store
}

// downloadMenuItems returns the pin actions for a tie row: "Download for
// offline…" pins the entry — a directory recursively, a file or archive as a
// single subject — and once pinned, "Re-download" / "Remove download". It
// covers the whole multi-selection when the clicked row is part of it.
func (fm *FileManager) downloadMenuItems(e fs.Entry) []*fyne.MenuItem {
	if !fs.IsTie(e.Path) || e.Hash == "" || fm.queryActive() {
		return nil
	}
	if offlineSyncFn == nil || offlineStoreFn == nil {
		return nil
	}
	sync := offlineSyncFn()
	store := offlineStoreFn()
	if sync == nil || store == nil {
		return nil
	}
	_, pinned, err := store.PinFor(e.Hash)
	if err != nil {
		return nil
	}
	set := fm.menuSet(e)
	label := ""
	if len(set) > 1 {
		label = fmt.Sprintf(" (%d items)", len(set))
	}
	if !pinned {
		return []*fyne.MenuItem{fyne.NewMenuItem("Download for offline…"+label,
			func() { fm.confirmDownload(sync, set) })}
	}
	return []*fyne.MenuItem{
		fyne.NewMenuItem("Re-download"+label, func() { fm.confirmDownload(sync, set) }),
		fyne.NewMenuItem("Remove download"+label, func() { fm.removeDownloads(sync, set) }),
	}
}

// confirmDownload asks before pinning. For directories the ask follows a
// size estimate walked off the UI goroutine, so pulling a whole subtree over
// a phone connection is not a one-tap accident.
func (fm *FileManager) confirmDownload(sync *offline.Sync, set []fs.Entry) {
	go func() {
		ctx := context.Background()
		var files int
		var bytes int64
		for _, e := range set {
			if e.IsDir {
				est, err := sync.EstimateDir(ctx, e.Hash)
				if err != nil {
					fyne.Do(func() {
						dialog.ShowError(fmt.Errorf("estimating download size: %w", err), fm.win)
					})
					return
				}
				files += est.Files
				bytes += est.Bytes
				continue
			}
			files++
			if row, err := sync.Remote.GetContext(ctx, e.Hash); err == nil {
				if sz := client.RowFirst(row, "filesize"); sz != "" {
					var n int64
					fmt.Sscanf(sz, "%d", &n)
					bytes += n
				}
			}
		}
		fyne.Do(func() {
			note := fmt.Sprintf(" (%d %s, about %s)", files,
				pluralN(files, "file", "files"), humanizeBytes(bytes))
			dialog.ShowConfirm("Download for offline use",
				fmt.Sprintf("Download %s%s?", downloadLabel(set), note),
				func(ok bool) {
					if ok {
						fm.runDownloads(sync, set)
					}
				}, fm.win)
		})
	}()
}

// runDownloads pins every entry in order under one cancellable progress
// dialog. The pin row exists from the start (the sync records its outcome on
// it), so a cancelled or failed download stays visible as an incomplete pin
// that can be retried or removed.
func (fm *FileManager) runDownloads(sync *offline.Sync, set []fs.Entry) {
	ctx, cancel := context.WithCancel(context.Background())
	status := widget.NewLabel("Preparing…")
	bar := widget.NewProgressBar() // indeterminate until the total is known
	content := container.NewBorder(nil, nil, nil,
		widget.NewButtonWithIcon("Cancel", theme.CancelIcon(), cancel),
		container.NewVBox(status, bar))
	dlg := dialog.NewCustom("Downloading for offline use", "Close", content, fm.win)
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
		var failed []string
		for _, e := range set {
			var err error
			if e.IsDir {
				err = sync.PinDir(ctx, e.Hash, offline.KindDir, e.Name, progress)
			} else {
				err = sync.PinSubject(ctx, e.Hash, offline.KindSubject, e.Name, progress)
			}
			if err != nil && !errors.Is(err, context.Canceled) {
				failed = append(failed, e.Name)
			}
		}
		fyne.Do(func() {
			dlg.Hide()
			if len(failed) > 0 {
				dialog.ShowError(fmt.Errorf(
					"download failed for %s (kept as incomplete pins — retry or remove)",
					failed), fm.win)
			}
		})
	}()
}

// removeDownloads unpins every entry of the set: the pin rows go, and blobs
// no other pin still needs are pruned from the local store.
func (fm *FileManager) removeDownloads(sync *offline.Sync, set []fs.Entry) {
	go func() {
		var failed []string
		for _, e := range set {
			if err := sync.Unpin(context.Background(), e.Hash); err != nil {
				failed = append(failed, e.Name)
			}
		}
		fyne.Do(func() {
			if len(failed) > 0 {
				dialog.ShowError(fmt.Errorf("removing downloads failed for %s", failed), fm.win)
			}
		})
	}()
}

// downloadLabel names the download target(s) in the confirm dialog.
func downloadLabel(set []fs.Entry) string {
	if len(set) == 1 {
		return fmt.Sprintf("%q", set[0].Name)
	}
	return fmt.Sprintf("%d items", len(set))
}

func pluralN(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
