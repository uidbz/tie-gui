// Command tie-fm is a twin-panel file manager for local files and the tie
// tagging filesystem.
package main

import (
	"context"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/uidbz/tie/client"

	"github.com/uidbz/tie-gui/cmd/tie-fm/internal/config"
	"github.com/uidbz/tie-gui/cmd/tie-fm/internal/devices"
	"github.com/uidbz/tie-gui/cmd/tie-fm/internal/fs"
	"github.com/uidbz/tie-gui/cmd/tie-fm/internal/ui"
	"github.com/uidbz/tie-gui/gallery"
	"github.com/uidbz/tie-gui/offline"
	"github.com/uidbz/tie-gui/tieconfig"
	"github.com/uidbz/tie-gui/tiestyle"
	"github.com/uidbz/tie-gui/tiethumb"
)

func main() {
	application := app.NewWithID("github.com.uidbz.tiefm")
	tiestyle.Apply(application)
	mainWin := application.NewWindow("tie-fm")

	appCfg, cfgErr := config.Load()

	// The tie client is built from the configured tie config (a local server by
	// default) but only connects when a tie: path is visited; connection errors
	// surface as dialogs at that point. The bound collection is tie-fm's own
	// profile selection (TieCollection, preferring the "files" entry when
	// unset), not the tie config's shared DefaultCollection.
	tieCfg, tieCfgErr := config.LoadTieConfig(appCfg.TieConfig)
	tc := client.NewTieClientFor(tieCfg, tieconfig.AppCollection(tieCfg, appCfg.TieCollection, config.DefaultTieCollection))

	registry := fs.NewRegistry(fs.NewLocalFS(), fs.NewTieFS(tc))

	// Offline mode: the tie panes can browse a local mirror of the current
	// collection instead of the tie server (offline package: a direct-mode
	// .tie holding the pinned closure plus a content-addressed blob store,
	// see docs/OFFLINE.md). The store is open in BOTH modes — online it
	// answers the pin manifest for the context-menu download actions,
	// offline it IS the tie backend (reads then come from the blob store).
	offMgr := offline.NewManager(offlineDir())
	var curStore atomic.Pointer[offline.Store]
	// offlineOn mirrors the mode actually in effect (the thumbnailer's
	// loader goroutines read it; appCfg is only touched on the UI
	// goroutine).
	var offlineOn atomic.Bool
	currentCollection := func() string {
		return tieconfig.AppCollection(tieCfg, appCfg.TieCollection, config.DefaultTieCollection)
	}
	// bindTie rebinds the registry's tie backend to the current collection:
	// the mirror when offline mode is on (and opened), the live server
	// otherwise. Going back online replays the edits made against the
	// mirror (tags/ratings, favorites) to the server.
	bindTie := func() {
		name := currentCollection()
		st, err := offMgr.Store(name)
		if err != nil {
			fmt.Println("tie-fm: offline store:", err)
			st = nil
		}
		curStore.Store(st)
		offlineOn.Store(appCfg.Offline && st != nil)
		if appCfg.Offline && st != nil {
			tfs := fs.NewTieFS(st.Client)
			tfs.SetBlobs(st.Blobs)
			registry.SetTie(tfs)
			return
		}
		appCfg.Offline = false
		live := client.NewTieClientFor(tieCfg, name)
		registry.SetTie(fs.NewTieFS(live))
		if st != nil && st.HasWriteback() {
			go func() {
				sum, err := st.ApplyWriteback(context.Background(), live)
				if sum.Applied > 0 || err != nil {
					fmt.Println("tie-fm: offline writeback:", sum, err)
				}
			}()
		}
	}
	bindTie()
	// Reclaim mirror stores of collections that left the tie config, and the
	// blobs nothing pinned anymore (background; aborts if a store is busy).
	go func() {
		names := make([]string, 0, len(tieCfg.Collections))
		for n := range tieCfg.Collections {
			names = append(names, n)
		}
		removed, err := offline.GarbageCollect(offlineDir(), names)
		if err != nil {
			fmt.Println("tie-fm: offline gc:", err)
		} else if removed > 0 {
			fmt.Printf("tie-fm: offline gc: removed %d unreferenced blob(s)\n", removed)
		}
	}()
	// The context-menu pin actions need the current store and, when online,
	// a sync engine bound to the live client + filehost.
	ui.SetOfflineHooks(
		func() *offline.Sync {
			st := curStore.Load()
			if appCfg.Offline || st == nil {
				return nil
			}
			t, ok := registry.For("tie:/").(*fs.TieFS)
			if !ok {
				return nil
			}
			return offline.NewSync(t.Client(), tiethumb.FileHost(t.Client()), st)
		},
		func() *offline.Store { return curStore.Load() },
	)

	// The MTP manager is shared: it serves the mtp: scheme (browsing/transfer)
	// and feeds the device sidebar (detection/eject).
	mtpMgr := fs.NewMTPManager()
	registry.SetMTP(fs.NewMTPFS(mtpMgr))
	devMgr := devices.NewManager(mtpMgr)

	ops := fs.NewOperations(registry)
	// Copy/move destination conflicts prompt with a Dolphin-style dialog; the
	// resolver blocks the ops goroutine until the user answers.
	ops.ConflictResolver = ui.NewConflictResolver(mainWin)

	// The file-operations list lives at the bottom of the main window. A
	// transparent spacer fixes its height (a bare List reports a tiny MinSize),
	// and the whole panel is hidden while no operation is active so it collapses
	// when idle instead of leaving an empty strip.
	opsView, stopOpsView := ui.NewFileOpView(ops)
	opsSpacer := canvas.NewRectangle(color.Transparent)
	opsSpacer.SetMinSize(fyne.NewSize(0, 120))
	opsPanel := container.NewBorder(
		widget.NewSeparator(), nil, nil, nil,
		container.NewStack(opsSpacer, opsView),
	)
	opsPanel.Hide()
	// content is assigned below; captured here so ActiveChanged can relayout it.
	var content *fyne.Container
	ops.ActiveChanged = func() {
		fyne.Do(func() {
			opsView.Refresh()
			if len(ops.Active()) > 0 {
				opsPanel.Show()
			} else {
				opsPanel.Hide()
			}
			// Container.Show() only clears the Hidden flag; it does not relayout
			// the parent, so the border never reclaims the bottom strip. Refresh
			// the content border to re-run its layout.
			if content != nil {
				content.Refresh()
			}
		})
	}

	leftStart, rightStart := startPaths(appCfg)
	left := ui.NewTabbedPane(leftStart, registry, ops, &appCfg, mainWin)
	right := ui.NewTabbedPane(rightStart, registry, ops, &appCfg, mainWin)
	left.SetSibling(right)
	right.SetSibling(left)

	// Preview mode: each pane's toolbar gains a button that swaps the table
	// for a gallery grid of folder/image/video thumbnails. Both panes share
	// one gallery config and one tie thumbnailer; each builds its own
	// embedded gallery on first use. The thumbnailer resolves the tie client
	// and filehost lazily, so tie config/collection switches (which replace
	// the registry's TieFS) are picked up without rewiring.
	galCfg := gallery.LoadConfig(mainWin, "")
	if gallery.NewPlatform().IsMobile() {
		galCfg.AdjustForMobile()
	}
	galCfg.General.TileWidth = 150 // pane-width rows (panes are ~half a window)
	previewThumb := tiethumb.New(
		func() *client.TieClient {
			if t, ok := registry.For("tie:/").(*fs.TieFS); ok {
				return t.Client()
			}
			return nil
		},
		func() client.FileHost {
			if t, ok := registry.For("tie:/").(*fs.TieFS); ok {
				return tiethumb.FileHost(t.Client())
			}
			return client.FileHost{}
		},
		int(galCfg.General.TileWidth),
		nil,
	)
	// Offline: preview-grid thumbnails come from the local mirror + blob
	// store (generated from the pinned originals, never uploaded).
	previewThumb.SetLocalBlobs(func() tiethumb.BlobSource {
		if !offlineOn.Load() {
			return nil
		}
		if st := curStore.Load(); st != nil {
			return st.Blobs
		}
		return nil
	})
	left.InitPreview(galCfg, previewThumb)
	right.InitPreview(galCfg, previewThumb)

	// The Dolphin-style bottom terminal drawer. It starts hidden; F4 toggles
	// it and the shell follows whichever pane is active (local directories
	// only — tie:/mtp: locations leave the shell where it is).
	terminalPanel := ui.NewTerminalPanel(mainWin, left.CurrentPath())

	// One panel is "active" at a time (highlighted); interacting with a panel
	// makes it active. Shared actions (bookmark navigation, add-bookmark) target
	// the active panel.
	active := left
	setActive := func(pane *ui.TabbedPane) {
		active = pane
		left.SetActive(pane == left)
		right.SetActive(pane == right)
		terminalPanel.Follow(pane.CurrentPath())
	}
	left.SetOnActive(setActive)
	right.SetOnActive(setActive)
	setActive(left)

	// Navigation and tab switches in the active pane keep the terminal's
	// working directory in sync. The other pane's path is irrelevant.
	onPanePathChanged := func(pane *ui.TabbedPane, path string) {
		if pane == active {
			terminalPanel.Follow(path)
		}
	}
	left.SetOnPathChanged(onPanePathChanged)
	right.SetOnPathChanged(onPanePathChanged)

	// toggleTerminal is shared by F4, the app menu and the terminal's close
	// button. content is assigned below; refreshing it makes the bottom border
	// reclaim or release the drawer's height (Show/Hide only toggle a flag).
	toggleTerminal := func() {
		terminalPanel.Toggle(active.CurrentPath())
		if content != nil {
			content.Refresh()
		}
	}
	terminalPanel.SetOnHidden(func() {
		if content != nil {
			content.Refresh()
		}
		active.FocusPane()
	})

	// F4 is a plain function key, so Fyne delivers it to the focused widget
	// rather than as a window shortcut. The canvas handler covers the no-focus
	// case; panes forward it from their table/entries, and the terminal wrapper
	// intercepts it before the shell sees it.
	globalKey := func(ev *fyne.KeyEvent) bool {
		if ev.Name == fyne.KeyF4 {
			toggleTerminal()
			return true
		}
		return false
	}
	left.SetKeyHandler(globalKey)
	right.SetKeyHandler(globalKey)

	// While a pane is in preview mode it owns the keyboard: route window
	// key events to the active pane's gallery (scroll, image nav); Escape
	// backs out of an image/video or leaves preview mode.
	mainWin.Canvas().SetOnTypedKey(func(key *fyne.KeyEvent) {
		if globalKey(key) {
			return
		}
		active.PreviewHandlesKey(key)
	})

	// Ctrl+I (Cmd+I on macOS) reveals the active pane's in-page filter (and
	// the page bar that shares its footer), which is otherwise hidden for
	// single-page listings.
	mainWin.Canvas().AddShortcut(ui.FilterShortcut, func(fyne.Shortcut) { active.ShowFilter() })

	// Ctrl+A selects every row of the active pane's current listing. Focused
	// text fields and the terminal consume it first, where it keeps its
	// usual meaning.
	mainWin.Canvas().AddShortcut(ui.SelectAllShortcut, func(fyne.Shortcut) { active.SelectAll() })

	// Ctrl+Tab switches keyboard focus between the panes.
	mainWin.Canvas().AddShortcut(ui.SwitchPaneShortcut, func(fyne.Shortcut) {
		if active == left {
			right.FocusPane()
		} else {
			left.FocusPane()
		}
	})

	// Ctrl+T opens a tab in the active pane; Ctrl+W closes its current tab.
	mainWin.Canvas().AddShortcut(ui.NewTabShortcut, func(fyne.Shortcut) { active.NewTab() })
	mainWin.Canvas().AddShortcut(ui.CloseTabShortcut, func(fyne.Shortcut) { active.CloseTab() })

	twin := container.NewHSplit(left.View(), right.View())

	// applyTieConfig rebuilds the tie client from path, persists the choice, and
	// reloads both panels so any open tie: view refreshes. The app's own
	// collection selection is kept; AppCollection falls back to the "files"
	// entry or the new file's DefaultCollection when it doesn't exist there.
	applyTieConfig := func(path string) {
		cfg, err := config.LoadTieConfig(path)
		if err != nil {
			dialog.ShowError(err, mainWin)
			return
		}
		tieCfg = cfg
		appCfg.TieConfig = path
		if err := appCfg.Save(); err != nil {
			dialog.ShowError(err, mainWin)
		}
		bindTie()
		left.Reload()
		right.Reload()
	}

	// applyTieCollection binds the named collection of the loaded tie config,
	// persists it as tie-fm's own profile selection, and reloads both panels.
	applyTieCollection := func(name string) {
		appCfg.TieCollection = name
		if err := appCfg.Save(); err != nil {
			dialog.ShowError(err, mainWin)
		}
		bindTie()
		left.Reload()
		right.Reload()
	}

	sidebar := widget.NewList(
		func() int { return len(appCfg.Bookmarks) },
		func() fyne.CanvasObject {
			return container.NewHBox(widget.NewIcon(theme.FolderIcon()), widget.NewLabel("template"))
		},
		func(i widget.ListItemID, o fyne.CanvasObject) {
			objs := o.(*fyne.Container).Objects
			bm := appCfg.Bookmarks[i]
			objs[0].(*widget.Icon).SetResource(bookmarkIcon(bm.Path))
			objs[1].(*widget.Label).SetText(bm.Label)
		})
	sidebar.OnSelected = func(id int) {
		if id >= 0 && id < len(appCfg.Bookmarks) {
			bm := appCfg.Bookmarks[id]
			// A bookmark that remembers its collection switches to it first —
			// a tie: path only resolves under the collection it was created in
			// (under any other the listing comes back silently empty).
			if bm.Collection != "" && bm.Collection != currentCollection() {
				if _, ok := tieCfg.Collections[bm.Collection]; !ok {
					dialog.ShowInformation("Tie collection",
						fmt.Sprintf("The bookmark's collection %q is not in the loaded tie config.", bm.Collection), mainWin)
					sidebar.UnselectAll()
					return
				}
				applyTieCollection(bm.Collection)
			}
			active.NavigateTo(bm.Path)
		}
		sidebar.UnselectAll()
	}

	// Each panel's toolbar bookmark button targets that panel's current path
	// (rather than only the active panel, which the shared menu entry uses).
	addBookmarkPath := func(path string) { addBookmark(mainWin, &appCfg, path, currentCollection(), sidebar) }
	left.SetBookmarkHandler(addBookmarkPath)
	right.SetBookmarkHandler(addBookmarkPath)

	// The Devices section lists connected removable storage (USB block devices
	// and MTP phones/cameras). It updates live as devices come and go; clicking a
	// row mounts (if needed) and navigates the active panel; the eject button
	// unmounts.
	var devSnap []devices.Device
	devicesList := widget.NewList(
		func() int { return len(devSnap) },
		func() fyne.CanvasObject {
			return container.NewBorder(nil, nil,
				widget.NewIcon(theme.StorageIcon()),
				widget.NewButtonWithIcon("", theme.LogoutIcon(), nil),
				widget.NewLabel("template"))
		},
		func(i widget.ListItemID, o fyne.CanvasObject) {
			if i < 0 || i >= len(devSnap) {
				return
			}
			d := devSnap[i]
			objs := o.(*fyne.Container).Objects // border order: center, then left, right
			objs[0].(*widget.Label).SetText(d.Label)
			objs[1].(*widget.Icon).SetResource(deviceIcon(d.Kind))
			eject := objs[2].(*widget.Button)
			eject.OnTapped = func() {
				go func() {
					if err := devMgr.Eject(d); err != nil {
						fyne.Do(func() { dialog.ShowError(err, mainWin) })
					}
				}()
			}
		})
	devicesList.OnSelected = func(id int) {
		devicesList.UnselectAll()
		if id < 0 || id >= len(devSnap) {
			return
		}
		d := devSnap[id]
		go func() {
			p, err := devMgr.Mount(d)
			fyne.Do(func() {
				if err != nil {
					dialog.ShowError(err, mainWin)
					return
				}
				active.NavigateTo(p)
			})
		}()
	}

	devicesHeader := widget.NewLabelWithStyle("Devices", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	devSpacer := canvas.NewRectangle(color.Transparent)
	devSpacer.SetMinSize(fyne.NewSize(0, 150))
	devicesBox := container.NewBorder(devicesHeader, nil, nil, nil,
		container.NewStack(devSpacer, devicesList))
	devicesBox.Hide()

	// "Show hidden files" is a checkable menu item: dot-files (a leading ".")
	// are hidden by default; the toggle persists to the config and reloads
	// both panels.
	var hiddenItem *fyne.MenuItem
	hiddenItem = fyne.NewMenuItem("Show hidden files", func() {
		appCfg.ShowHidden = !appCfg.ShowHidden
		hiddenItem.Checked = appCfg.ShowHidden
		if err := appCfg.Save(); err != nil {
			dialog.ShowError(err, mainWin)
		}
		left.Reload()
		right.Reload()
	})
	hiddenItem.Checked = appCfg.ShowHidden

	// A native main menu is intentionally avoided: on Linux Fyne draws it as an
	// overlay that the desktop's Alt+RightMouse resize gesture pops open (the Alt
	// release toggles the menu). The same actions are exposed via an in-app menu
	// button instead.
	// "Work offline" swaps the tie panes to the pinned local mirror
	// (bindTie); the check reflects the mode actually in effect.
	var offlineItem *fyne.MenuItem
	offlineItem = fyne.NewMenuItem("Work offline", func() {
		on := !appCfg.Offline
		if on {
			if _, err := offMgr.Store(currentCollection()); err != nil {
				dialog.ShowError(fmt.Errorf("offline store unavailable: %w", err), mainWin)
				return
			}
		}
		appCfg.Offline = on
		if err := appCfg.Save(); err != nil {
			dialog.ShowError(err, mainWin)
		}
		bindTie()
		offlineItem.Checked = appCfg.Offline
		left.Reload()
		right.Reload()
	})
	appMenu := fyne.NewMenu("tie-fm",
		fyne.NewMenuItem("Select tie config…", func() {
			d := dialog.NewFileOpen(func(rc fyne.URIReadCloser, err error) {
				if err != nil || rc == nil {
					return
				}
				defer rc.Close()
				applyTieConfig(rc.URI().Path())
			}, mainWin)
			d.SetFilter(storage.NewExtensionFileFilter([]string{".toml"}))
			d.Show()
		}),
		fyne.NewMenuItem("Use default tie config (local server)", func() {
			applyTieConfig("")
		}),
		fyne.NewMenuItem("Select tie collection…", func() {
			names := make([]string, 0, len(tieCfg.Collections))
			for name := range tieCfg.Collections {
				names = append(names, name)
			}
			sort.Strings(names)
			if len(names) == 0 {
				dialog.ShowInformation("Tie collection", "The loaded tie config has no collections.", mainWin)
				return
			}
			sel := widget.NewSelect(names, nil)
			sel.SetSelected(tieconfig.AppCollection(tieCfg, appCfg.TieCollection, config.DefaultTieCollection))
			dialog.NewCustomConfirm("Tie collection", "Apply", "Cancel", sel, func(ok bool) {
				if ok && sel.Selected != "" {
					applyTieCollection(sel.Selected)
				}
			}, mainWin).Show()
		}),
		offlineItem,
		fyne.NewMenuItemSeparator(),
		fyne.NewMenuItem("Add current location to bookmarks", func() {
			addBookmark(mainWin, &appCfg, active.CurrentPath(), currentCollection(), sidebar)
		}),
		fyne.NewMenuItem("Manage bookmarks…", func() {
			manageBookmarks(mainWin, &appCfg, sidebar)
		}),
		fyne.NewMenuItemSeparator(),
		hiddenItem,
		fyne.NewMenuItem("File associations…", func() {
			ui.ShowFileAssociations(mainWin, &appCfg)
		}),
		fyne.NewMenuItem("MusicBrainz…", func() {
			ui.ShowMusicBrainzSettings(mainWin, &appCfg)
		}),
		fyne.NewMenuItem("Terminal panel (F4)", toggleTerminal),
		fyne.NewMenuItem("Terminal command…", func() {
			ui.ShowTerminalSettings(mainWin, &appCfg)
		}),
	)
	offlineItem.Checked = appCfg.Offline

	menuBtn := widget.NewButtonWithIcon("Menu", theme.MenuIcon(), nil)
	menuBtn.Alignment = widget.ButtonAlignLeading
	menuBtn.OnTapped = func() {
		pop := widget.NewPopUpMenu(appMenu, mainWin.Canvas())
		pos := fyne.CurrentApp().Driver().AbsolutePositionForObject(menuBtn)
		pop.ShowAtPosition(pos.Add(fyne.NewPos(0, menuBtn.Size().Height)))
	}
	// The menu is the sidebar's header, level with the panes' tab strips: a
	// full-width top row above the whole window only pushed the tabs down.
	leftPane := container.NewBorder(menuBtn, devicesBox, nil, nil, sidebar)

	// The bottom border stacks the running transfer list above the terminal
	// drawer. Hidden children are skipped by the VBox (and the border), so the
	// window shrinks back when either is closed.
	bottom := container.NewVBox(opsPanel, terminalPanel.View())
	content = container.NewBorder(nil, bottom, leftPane, nil, twin)

	// Rebuild the devices list on hot-plug; hide the whole section when empty so
	// it does not reserve space. Show()/Hide() only toggles the flag, so refresh
	// the content border to re-run its layout (mirrors the ops panel).
	devMgr.OnChange = func() {
		fyne.Do(func() {
			devSnap = devMgr.Devices()
			devicesList.Refresh()
			if len(devSnap) > 0 {
				devicesBox.Show()
			} else {
				devicesBox.Hide()
			}
			content.Refresh()
		})
	}
	// Start in a goroutine: the initial scan fires OnChange, whose fyne.Do must
	// queue onto the main loop rather than run before ShowAndRun starts it.
	go devMgr.Start()

	mainWin.SetContent(content)
	mainWin.Resize(fyne.NewSize(1100, 700))

	// Surface startup config problems instead of silently running on defaults
	// that a later save would persist over the user's (broken) files.
	if cfgErr != nil {
		dialog.ShowError(fmt.Errorf("reading tie-fm config (%s): %w", appCfg.Path(), cfgErr), mainWin)
	}
	if tieCfgErr != nil {
		dialog.ShowError(fmt.Errorf("reading tie config: %w", tieCfgErr), mainWin)
	}

	// Quit cleanly: persist the panel paths, cancel running transfers, and
	// stop the ops-view ticker before the window closes. Without this,
	// closing with an active transfer deadlocks: the ops goroutine can be
	// blocked on a conflict dialog whose window is gone, so shutdown waits
	// forever on a goroutine that can never finish.
	quitApp := func() {
		appCfg.LeftPath = left.CurrentPath()
		appCfg.RightPath = right.CurrentPath()
		_ = appCfg.Save()
		stopOpsView()
		terminalPanel.Close()
		devMgr.Close()
		mainWin.Close()
	}
	mainWin.SetCloseIntercept(func() {
		running := ops.Active()
		if len(running) == 0 {
			quitApp()
			return
		}
		dialog.ShowConfirm("Transfers running",
			fmt.Sprintf("%d file operation(s) are still running. Quit and cancel them?", len(running)),
			func(ok bool) {
				if !ok {
					return
				}
				for _, op := range running {
					op.Cancel()
				}
				quitApp()
			}, mainWin)
	})

	mainWin.SetMaster()
	// Release the mirror stores (the direct-mode file lock) on the way out.
	mainWin.SetOnClosed(func() { _ = offMgr.Close() })
	mainWin.ShowAndRun()
}

// offlineDir is tie-fm's offline root: one mirror .tie per collection plus
// the shared blob store, under the app's config directory.
func offlineDir() string {
	base, err := os.UserConfigDir()
	if err != nil {
		base = "."
	}
	return filepath.Join(base, "tie-fm", "offline")
}

// startPaths resolves the paths the two panels open on: the ones saved at the
// last quit, else the same default homeStart picks for both.
func startPaths(cfg config.Config) (string, string) {
	def := homeStart(cfg)
	l, r := cfg.LeftPath, cfg.RightPath
	if l == "" {
		l = def
	}
	if r == "" {
		r = def
	}
	return l, r
}

// homeStart returns the path the panels should open on: the first non-tie
// bookmark, else the user's home directory, else "/".
func homeStart(cfg config.Config) string {
	for _, bm := range cfg.Bookmarks {
		if !fs.IsTie(bm.Path) {
			return bm.Path
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return home
	}
	return "/"
}

func bookmarkIcon(path string) fyne.Resource {
	if fs.IsTie(path) {
		return theme.StorageIcon()
	}
	return theme.FolderIcon()
}

func deviceIcon(k devices.Kind) fyne.Resource {
	if k == devices.MTP {
		return theme.ComputerIcon()
	}
	return theme.StorageIcon()
}

// addBookmark appends a bookmark for path (prompting for a label) and
// persists. collection is the currently bound tie collection; it is remembered
// for tie: paths so activation can switch back to it.
func addBookmark(win fyne.Window, cfg *config.Config, path, collection string, sidebar *widget.List) {
	entry := widget.NewEntry()
	entry.SetText(defaultLabel(path))
	items := []*widget.FormItem{
		widget.NewFormItem("Label", entry),
		widget.NewFormItem("Path", widget.NewLabel(path)),
	}
	bm := config.Bookmark{Path: path}
	if fs.IsTie(path) {
		bm.Collection = collection
		items = append(items, widget.NewFormItem("Collection", widget.NewLabel(collection)))
	}
	dialog.ShowForm("Add bookmark", "Add", "Cancel",
		items,
		func(ok bool) {
			if !ok {
				return
			}
			bm.Label = entry.Text
			cfg.Bookmarks = append(cfg.Bookmarks, bm)
			if err := cfg.Save(); err != nil {
				dialog.ShowError(err, win)
			}
			sidebar.Refresh()
		}, win)
}

// manageBookmarks shows an editable list of bookmarks. Each row can be
// reordered with the up/down buttons or by dragging the grip on its left edge,
// and removed with the delete button.
func manageBookmarks(win fyne.Window, cfg *config.Config, sidebar *widget.List) {
	list := container.NewVBox()

	// dragFrom is the index of the row being dragged (-1 when idle); dragY is
	// the pointer's latest absolute Y during the drag, used to pick the drop
	// index on release.
	dragFrom := -1
	var dragY float32

	// The row-building helpers are mutually recursive, so declare them before
	// assigning so each can reference the others regardless of order.
	var persist func()
	var moveTo func(from, to int)
	var remove func(i int)
	var dropIndex func(y float32) int
	var makeRow func(i int) fyne.CanvasObject
	var rebuild func()

	persist = func() {
		if err := cfg.Save(); err != nil {
			dialog.ShowError(err, win)
		}
		sidebar.Refresh()
	}

	moveTo = func(from, to int) {
		n := len(cfg.Bookmarks)
		if from < 0 || from >= n || to < 0 || to >= n || from == to {
			return
		}
		cfg.Bookmarks = moveBookmark(cfg.Bookmarks, from, to)
		persist()
		rebuild()
	}

	remove = func(i int) {
		if i < 0 || i >= len(cfg.Bookmarks) {
			return
		}
		cfg.Bookmarks = append(cfg.Bookmarks[:i], cfg.Bookmarks[i+1:]...)
		persist()
		rebuild()
	}

	// dropIndex maps a pointer Y to the row whose vertical slot it is over,
	// i.e. the final index a dragged bookmark would occupy when dropped there.
	dropIndex = func(y float32) int {
		rows := list.Objects
		if len(rows) == 0 {
			return 0
		}
		for i, row := range rows {
			pos := fyne.CurrentApp().Driver().AbsolutePositionForObject(row)
			if y < pos.Y+row.Size().Height/2 {
				return i
			}
		}
		return len(rows) - 1
	}

	makeRow = func(i int) fyne.CanvasObject {
		bm := cfg.Bookmarks[i]
		label := widget.NewLabel(bm.Label + "  (" + bm.Path + ")")
		label.Truncation = fyne.TextTruncateEllipsis

		up := widget.NewButtonWithIcon("", theme.MoveUpIcon(), func() { moveTo(i, i-1) })
		down := widget.NewButtonWithIcon("", theme.MoveDownIcon(), func() { moveTo(i, i+1) })
		del := widget.NewButtonWithIcon("", theme.DeleteIcon(), func() { remove(i) })
		if i == 0 {
			up.Disable()
		}
		if i == len(cfg.Bookmarks)-1 {
			down.Disable()
		}

		handle := newDragHandle(
			func(e *fyne.DragEvent) {
				dragFrom = i
				dragY = e.AbsolutePosition.Y
			},
			func() {
				from := dragFrom
				dragFrom = -1
				if from < 0 {
					return
				}
				moveTo(from, dropIndex(dragY))
			},
		)

		return container.NewBorder(nil, nil, handle,
			container.NewHBox(up, down, del), label)
	}

	rebuild = func() {
		objs := make([]fyne.CanvasObject, 0, len(cfg.Bookmarks))
		for i := range cfg.Bookmarks {
			objs = append(objs, makeRow(i))
		}
		list.Objects = objs
		list.Refresh()
	}

	rebuild()

	d := dialog.NewCustom("Bookmarks", "Close", container.NewVScroll(list), win)
	d.Resize(fyne.NewSize(460, 320))
	d.Show()
}

// moveBookmark returns b with the element at `from` relocated to final index
// `to`. Both indices are bounds-checked; a no-op returns b unchanged.
func moveBookmark(b []config.Bookmark, from, to int) []config.Bookmark {
	if from == to || from < 0 || from >= len(b) || to < 0 || to >= len(b) {
		return b
	}
	item := b[from]
	out := make([]config.Bookmark, 0, len(b))
	for i, x := range b {
		if i == from {
			continue
		}
		out = append(out, x)
	}
	out = append(out, item)
	copy(out[to+1:], out[to:])
	out[to] = item
	return out
}

// dragHandle is a small grip that starts a drag gesture for its row. It
// implements fyne.Draggable; onDragged receives the live drag events and
// onDropped fires once when the gesture ends.
type dragHandle struct {
	widget.BaseWidget
	onDragged func(*fyne.DragEvent)
	onDropped func()
}

func newDragHandle(onDragged func(*fyne.DragEvent), onDropped func()) *dragHandle {
	h := &dragHandle{onDragged: onDragged, onDropped: onDropped}
	h.ExtendBaseWidget(h)
	return h
}

func (h *dragHandle) Dragged(e *fyne.DragEvent) {
	if h.onDragged != nil {
		h.onDragged(e)
	}
}

func (h *dragHandle) DragEnd() {
	if h.onDropped != nil {
		h.onDropped()
	}
}

func (h *dragHandle) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(widget.NewIcon(theme.MenuIcon()))
}

// defaultLabel derives a bookmark label from the path's base name, e.g.
// "rock" for both "/music/rock" and "tie:/music/rock". Roots fall back to
// "tie" (tie:/ root) and "/" (filesystem root).
func defaultLabel(path string) string {
	root := "/"
	if fs.IsTie(path) {
		root = "tie"
		path = strings.TrimPrefix(path, "tie:")
	}
	if path == "" || path == "/" {
		return root
	}
	path = strings.TrimRight(path, "/")
	name := path
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' {
			name = path[i+1:]
			break
		}
	}
	if name == "" {
		return root
	}
	return name
}
