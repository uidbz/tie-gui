package main

import (
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync/atomic"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/uidbz/tie/client"

	"github.com/uidbz/tie-gui/gallery"
	"github.com/uidbz/tie-gui/mpvplayer"
	"github.com/uidbz/tie-gui/offline"
	"github.com/uidbz/tie-gui/tagselection"
	"github.com/uidbz/tie-gui/tieconfig"
	"github.com/uidbz/tie-gui/tiethumb"
	// "github.com/pkg/profile"
)

//go:embed Icon.png
var icon []byte

func main() {
	// defer profile.Start(profile.CPUProfile).Stop()
	// defer profile.Start().Stop()
	tieTag := flag.String("tag", "favorite", "Show images with tag")
	tieConfigName := gallery.ConfigFlag("Tie config file to load: a name searched in tie's config dirs (like `tie -c`), or a file path (default: config.toml from the user config dir)")
	flag.StringVar(&tieHostName, "host", "", "Fetch content from this filehost named in the tie config (default: \"fast\" when configured, else the first DefaultFileHosts entry)")
	flag.Parse()

	// The first positional argument opens content at startup: a tie: URL
	// (tie:<hash> for a single subject, tie:/path for a virtual-filesystem
	// location) — e.g. handed over by tie-fm's "tie URL" file association —
	// or a local filesystem path (directory, image, or archive), opened the
	// way imgview opens it.
	arg := ""
	if args := flag.Args(); len(args) > 0 {
		arg = args[0]
	}

	myApp, myWindow := gallery.NewApp("github.com.uidbz.tieview", "tieview", icon)

	config := gallery.LoadConfig(myWindow, "")

	// Adjust config for mobile if needed
	platform := gallery.NewPlatform()
	if platform.IsMobile() {
		config.AdjustForMobile()
	}

	tieConfigArg := *tieConfigName
	if tieConfigArg == "" {
		tieConfigArg = myApp.Preferences().String(prefTieConfig)
	}
	tieConfigPath = tieconfig.ResolvePath(tieConfigArg)
	tieConfig := tieconfig.Load(tieConfigArg)
	if tieHostName != "" {
		if _, ok := tieConfig.FileHosts[tieHostName]; !ok {
			fmt.Fprintf(os.Stderr, "No filehost %q in the tie config. Configured filehosts: %s\n", tieHostName, strings.Join(fileHostNames(tieConfig), ", "))
			os.Exit(2)
		}
	}
	// The collection (profile) this app binds is its own choice, not the tie
	// config's shared DefaultCollection: the stored Preferences selection
	// wins, then a collection named like the app ("images"), so images and
	// sound can live in different profiles without the apps fighting over the
	// shared default.
	activeName := tieconfig.AppCollection(tieConfig, myApp.Preferences().String(prefTieCollection), "images")
	tieClient := newTieRef(client.NewTieClientFor(tieConfig, activeName))

	// Offline mode: open the mirror store for the active collection. The
	// store is open in BOTH modes — online it answers the pin manifest (the
	// download/remove actions), offline it is the data source. A failed
	// open only disables offline mode; the app runs online as usual. When
	// the preference says offline and the store opened, start with the
	// mirror client bound (before any fetch uses tieClient).
	offMgr = offline.NewManager(offlineDir())
	if err := openOffline(activeName); err != nil {
		fmt.Println("offline store unavailable:", err)
	} else if myApp.Preferences().Bool(prefOffline) {
		offlineOn.Store(true)
		tieClient.swap(offStore.Load().Client)
	} else {
		// Edits made offline in an earlier run go up now.
		flushWriteback(tieClient.get())
	}
	// Reclaim blobs and mirror stores orphaned by removed/renamed
	// collections (background; aborts if a store is busy).
	colNames := make([]string, 0, len(tieConfig.Collections))
	for name := range tieConfig.Collections {
		colNames = append(colNames, name)
	}
	runOfflineGC(colNames)

	tagger := newImageTagger(myWindow, tieClient)
	// taggerOverlay is a persistent border container that anchors the tag
	// panel to the bottom of the image view. It is added to viewer.Content
	// whenever a single image is displayed, so the panel can be shown/hidden
	// by toggling tagger.Panel without rebuilding the content stack.
	taggerOverlay := container.NewBorder(nil, tagger.Panel, nil, nil)

	// Quick tagging mode: a strip of icon buttons over the image edge that
	// toggles configured tags with one tap or key. Its configuration lives in
	// quicktags.toml (edited by hand or via Settings → Quick tags) as a
	// default set plus per-collection overrides; whether the mode is on
	// persists in Preferences across sessions.
	quickCfgPath := quickTagConfigPath()
	quickCfg := loadQuickTagConfig(quickCfgPath)
	// activeCollection names the tie collection the live client is bound to
	// (the app's own profile selection, tracked in activeName).
	activeCollection := func() string { return activeName }
	quickBar := newQuickTagBar(tieClient, quickCfg.For(activeCollection()), filepath.Dir(quickCfgPath), platform.IsMobile())
	const quickPref = "quicktag.enabled"
	quickEnabled := myApp.Preferences().BoolWithFallback(quickPref, false)
	// The bar and the tag panel edit the same image; keep them in step.
	tagger.OnTagsChanged = quickBar.SetTags
	quickBar.OnTagsChanged = tagger.SetTags
	tagger.OnRatingChanged = quickBar.SetRating
	quickBar.OnRatingChanged = tagger.SetRating

	viewer := gallery.NewGallery(myApp, myWindow, config, func(t *gallery.Tile) {
		switch true {
		// Local archive and directory entries navigate like imgview. Tie
		// entries never carry these flags — their readers are Openable and
		// go through ChangeImage → OnOpen instead.
		case t.Info.ShowArchive:
			t.Viewer.ShowImageArchive(t.Info.FullPath)
		case t.Info.InputIsDir:
			t.Viewer.ShowImageDir(filepath.Dir(t.Info.Path))
		case t.Info.InputIsVideo:
			// Local videos play in place; tie videos stream/download.
			if t.Info.CustomReader == nil {
				go openLocalVideo(t.Viewer, t.Info)
			} else {
				go openTieVideo(t.Viewer, t.Info)
			}
		default:
			t.Viewer.ChangeImage(t.Info)
		}
	})
	tieThumb := tiethumb.New(
		func() *client.TieClient { return tieClient.get() },
		func() client.FileHost { return tieFileHost(tieClient.get()) },
		int(config.General.TileWidth),
		func(info *gallery.ImageInfo) (io.ReadSeeker, error) {
			// Fallback for collections without usable previews (empty
			// directory, fetch failure, ...): a plain folder icon marks the
			// tile as browsable. When the entry has preview images, the
			// gallery badges a content thumbnail via PreviewProvider and
			// never reaches this fallback.
			info.ThumbnailIsScaled = true
			return folderIcon(int(config.General.TileWidth) * 2), nil
		})
	// Offline mode: thumbnail lookups come from the mirror's blob store,
	// and generated thumbnails are cached there instead of uploaded (there
	// is no filehost to upload to). Online, the filehost cache is used.
	tieThumb.SetLocalBlobs(func() tiethumb.BlobSource {
		if !offlineOn.Load() {
			return nil
		}
		if s := offStore.Load(); s != nil {
			return s.Blobs
		}
		return nil
	})
	viewer.Thumbnailer = tieThumb
	toggleTagger := func() {
		if tagger.hash == "" {
			// Local image: it has no tie subject, so there is nothing to
			// tag (the panel's writes are keyed by content hash).
			return
		}
		tagger.Toggle(tagger.hash)
		viewer.Content.Refresh()
	}
	if viewer.Platform().ShouldUseTapForAction() {
		// On desktop a single tap on the image opens/closes the tag panel.
		viewer.OnTapped = toggleTagger
	} else {
		// On mobile a tap is used for other interactions (focus, navigation).
		// Use a swipe-up gesture instead to open/close the tag panel.
		viewer.OnSwipeUp = toggleTagger
	}
	// Restore keyboard focus to the image view when the panel is closed so
	// that hotkeys (next/prev, zoom, etc.) keep working on desktop.
	tagger.OnHide = func() {
		if viewer.Platform().ShouldFocusImageView() {
			myWindow.Canvas().Focus(viewer.CurrentImageView)
		}
	}
	fsTree := newTieFSTree(viewer, tieClient)

	// curReader is the tie entry behind the displayed image (nil for none or
	// non-tie content), tracked by OnImageChange for the quick tag bar.
	var curReader *tieReader
	// syncQuickOverlay adds or removes the bar on the live image view so
	// toggling the mode takes effect without navigating.
	syncQuickOverlay := func() {
		if !viewer.ImageViewActive() {
			return
		}
		objs := viewer.Content.Objects
		idx := slices.Index(objs, fyne.CanvasObject(quickBar.Overlay))
		switch {
		case quickEnabled && idx < 0:
			viewer.Content.Objects = append(objs, quickBar.Overlay)
		case !quickEnabled && idx >= 0:
			viewer.Content.Objects = slices.Delete(objs, idx, idx+1)
		default:
			return
		}
		viewer.Content.Refresh()
	}
	setQuickTagging := func(on bool) {
		quickEnabled = on
		myApp.Preferences().SetBool(quickPref, on)
		if on {
			quickBar.SetImage(curReader)
		}
		syncQuickOverlay()
	}
	// Bar shortcuts resolve through quickKeys at press time, so a settings
	// change only has to register key names not seen before (RegisterHotkey
	// bindings cannot be removed; duplicates would toggle twice).
	quickKeys := quickBar.Keys()
	quickKeysBound := map[fyne.KeyName]bool{}
	bindQuickKeys := func() {
		for name := range quickKeys {
			if quickKeysBound[name] {
				continue
			}
			quickKeysBound[name] = true
			name := name
			viewer.RegisterHotkey(name, func() {
				if fn := quickKeys[name]; fn != nil && quickEnabled && viewer.ImageViewActive() {
					fn()
				}
			})
		}
	}
	// applyQuickTagConfig installs cfg and shows the active collection's set;
	// also run when the active collection changes so the bar follows it.
	applyQuickTagConfig := func(cfg quickTagConfig) {
		quickCfg = cfg
		quickBar.Rebuild(quickCfg.For(activeCollection()))
		quickKeys = quickBar.Keys()
		bindQuickKeys()
		if quickEnabled && viewer.ImageViewActive() {
			viewer.Content.Refresh()
		}
	}

	// browseDir, setOffline and importTieConfig are declared here so the menu
	// closure below can reference them; each is assigned once its dependencies
	// exist.
	var browseDir func(client.DirUID)
	var setOffline func(bool)
	var importTieConfig func()

	viewer.MenuItems = func() []*fyne.MenuItem {
		label := "Show hidden directories"
		if fsTree.showHidden {
			label = "Hide hidden directories"
		}
		quickLabel := "Quick tagging mode"
		if quickEnabled {
			quickLabel = "Quick tagging mode ✓"
		}
		items := []*fyne.MenuItem{
			fyne.NewMenuItem(quickLabel, func() { setQuickTagging(!quickEnabled) }),
			fyne.NewMenuItem(label, func() {
				fsTree.SetShowHidden(!fsTree.showHidden)
			}),
		}
		// Offline mode: the whole-app toggle, the download actions for the
		// image/folder in view (online only — pinning needs the remote),
		// and the pinned-content gallery.
		offLabel := "Work offline"
		if offlineOn.Load() {
			offLabel = "Work offline ✓"
		}
		items = append(items, fyne.NewMenuItem(offLabel, func() {
			if setOffline != nil {
				setOffline(!offlineOn.Load())
			}
		}))
		if s := offStore.Load(); s != nil {
			if !offlineOn.Load() {
				if curReader != nil {
					if s.IsPinned(curReader.hash) {
						items = append(items, fyne.NewMenuItem("Remove image download", func() {
							if sync := newOfflineSync(tieClient); sync != nil {
								removeDownload(myWindow, sync, curReader.hash, nil)
							}
						}))
					} else {
						hash := curReader.hash
						name := curReader.DisplayName()
						items = append(items, fyne.NewMenuItem("Download image", func() {
							if sync := newOfflineSync(tieClient); sync != nil {
								pinDownload(myWindow, sync, pinTarget{uid: hash, label: name}, nil)
							}
						}))
					}
				}
				if uid, dirLabel := getCurTieDir(); uid != "" {
					uid := uid
					items = append(items, fyne.NewMenuItem("Download folder "+dirLabel, func() {
						if sync := newOfflineSync(tieClient); sync != nil {
							pinDownload(myWindow, sync, pinTarget{uid: string(uid), isDir: true, label: dirLabel}, nil)
						}
					}))
				}
			}
			items = append(items, fyne.NewMenuItem("Show downloaded", func() {
				showDownloaded(viewer, browseDir)
			}))
		}
		if importTieConfig != nil {
			items = append(items, fyne.NewMenuItem("Import tie config…", importTieConfig))
		}
		return items
	}
	browseDir = func(uid client.DirUID) { fsTree.showDirUID(uid, "") }
	quickEditor, refreshQuickEditor := makeQuickTagEditor(myWindow, quickCfgPath, quickCfg,
		func() ([]string, string) { return collectionNames(tieClient.get().Config), activeCollection() },
		applyQuickTagConfig)
	// After a connection change the bar switches to the new collection's set
	// and the editor follows.
	onCollectionChanged := func() {
		applyQuickTagConfig(quickCfg)
		refreshQuickEditor()
	}
	// onSwitchCollection rebinds the live client to the named collection of
	// cfg (picked in or applied from the settings editor) and remembers the
	// choice in Preferences so the app keeps its own profile across restarts.
	// The swap installs a NEW client pointer (tieRef): in-flight fetches keep
	// their (still valid) old client and their replies are dropped by the
	// generation bump below — the old in-place struct overwrite raced them.
	onSwitchCollection := func(cfg client.Config, name string) {
		tieConfig = cfg
		activeName = name
		myApp.Preferences().SetString(prefTieCollection, name)
		// Rebind the mirror for the new collection. If it cannot open,
		// offline mode drops: better online on the new collection than
		// stuck on the old mirror.
		if err := openOffline(name); err != nil {
			fmt.Println("offline store unavailable:", err)
			offlineOn.Store(false)
			myApp.Preferences().SetBool(prefOffline, false)
		}
		if offlineOn.Load() {
			tieClient.swap(offStore.Load().Client)
		} else {
			live := client.NewTieClientFor(cfg, name)
			tieClient.swap(live)
			flushWriteback(live)
		}
		galleryGen.Add(1) // supersede every in-flight gallery fetch
		fsTree.reset()    // drop cached listings/readers of the old collection
		clearCurTieDir()
	}
	sidebar, reloadTags, refreshGallery, reloadConnEditor := makeSidebar(myWindow, viewer, tieClient, fsTree, browseDir, tagger, quickEditor, activeCollection, onSwitchCollection, onCollectionChanged, func() {
		if importTieConfig != nil {
			importTieConfig()
		}
	})

	// importTieConfig switches the app to the tie config file picked from the
	// ☰ menu. The path is remembered in Preferences (so it survives restarts;
	// an explicit -c flag still overrides it for that launch), the connection
	// is rebound like a collection switch, and the Settings connection editor
	// is reloaded so its next Apply edits the imported file rather than the
	// previous one. A malformed file is reported and leaves the current
	// connection untouched.
	importTieConfig = func() {
		tieconfig.PickConfigFile(myWindow, func(path string) {
			cfg, err := tieconfig.LoadFile(path)
			if err != nil {
				dialog.ShowError(fmt.Errorf("cannot load tie config %s: %w", path, err), myWindow)
				return
			}
			tieConfigPath = tieconfig.ResolvePath(path)
			myApp.Preferences().SetString(prefTieConfig, path)
			name := tieconfig.AppCollection(cfg, myApp.Preferences().String(prefTieCollection), "images")
			onSwitchCollection(cfg, name)
			reloadConnEditor(cfg, name)
			reloadTags(true)
			onCollectionChanged()
		})
	}

	// setOffline flips the whole app between the live tie client and the
	// collection's local mirror: the swap point is the tieRef, so in-flight
	// fetches keep their (old) client and the generation bump drops their
	// replies — exactly the collection-switch pattern.
	setOffline = func(on bool) {
		if on == offlineOn.Load() {
			return
		}
		if on {
			s := offStore.Load()
			if s == nil {
				if err := openOffline(activeName); err != nil {
					dialog.ShowError(fmt.Errorf("offline store unavailable: %w", err), myWindow)
					return
				}
				s = offStore.Load()
			}
			tieClient.swap(s.Client)
		} else {
			live := client.NewTieClientFor(tieConfig, activeName)
			tieClient.swap(live)
			// Tags/ratings made against the mirror go up now.
			flushWriteback(live)
		}
		offlineOn.Store(on)
		myApp.Preferences().SetBool(prefOffline, on)
		galleryGen.Add(1)
		fsTree.reset()
		clearCurTieDir()
		reloadTags(true) // the tag registry now answers from the other store
		refreshGallery()
	}
	viewer.Sidebar = sidebar
	// On a phone-width window the sidebar is a slide-over drawer rather than a
	// split pane: a split leaves the tag list and the grid both too narrow to
	// use. The bottom bar's sidebar button opens it, and picking a tag or a
	// directory closes it again (see makeTagSidebar / tieFSTree). The choice is
	// made once here — tie-view has no shell that re-composes on resize, so a
	// rotation keeps the layout it started with.
	viewer.SidebarDrawer = platform.CompactLayout(myWindow.Canvas().Size().Width)
	// A right swipe from the grid pulls in the tags drawer (the same gesture
	// tie-audio uses), and a left swipe dismisses it. Select the Tags tab so
	// the gesture always lands on tags even after the user visited Files or
	// Settings. In the split layout OpenSidebar/CloseSidebar are no-ops.
	viewer.OnSwipeRight = func() {
		sidebar.SelectIndex(0)
		viewer.OpenSidebar()
	}
	viewer.OnSwipeLeft = viewer.CloseSidebar

	viewer.Init()
	myWindow.Canvas().SetOnTypedKey(viewer.KeyPress)
	// Hotkeys must be registered after Init, which resets the binding list.
	for _, k := range config.Image.ShowTagbar {
		viewer.RegisterHotkey(k, func() {
			if viewer.ImageViewActive() {
				setQuickTagging(!quickEnabled)
			}
		})
	}
	bindQuickKeys()

	// Right-click on a gallery tile shows a de-import confirmation dialog.
	viewer.OnTileSecondaryTapped = func(t *gallery.Tile) {
		if t.Info.CustomReader == nil {
			return
		}
		var kind, label string
		switch r := t.Info.CustomReader.(type) {
		case *tieReader:
			kind = "file"
			label = r.hash[:16] + "…"
		case *tieDirReader:
			kind = "directory"
			label = string(r.uid)[:16] + "…"
		default:
			return
		}
		msg := fmt.Sprintf("Remove all metadata and tags exclusively used by this %s?\n\n%s\n\nThis cannot be undone.", kind, label)
		dialog.ShowConfirm("De-import "+kind, msg, func(confirmed bool) {
			if !confirmed {
				return
			}
			go func() {
				var err error
				tc := tieClient.get()
				switch r := t.Info.CustomReader.(type) {
				case *tieReader:
					err = deimportFile(tc, r.hash)
				case *tieDirReader:
					err = deimportDir(tc, r.uid)
				}
				fyne.Do(func() {
					if err != nil {
						dialog.ShowError(fmt.Errorf("de-import failed: %w", err), myWindow)
						return
					}
					viewer.RemoveItem(t.Info)
					viewer.ChangeGallery()
				})
			}()
		}, myWindow)
	}

	// A local path argument (directory, image, or archive) loads like
	// imgview; a tie: URL (or bare hash/virtual path) loads its subject
	// instead of the default startup view. On mobile, load the default
	// image directory (DCIM/Camera). On desktop, load the configured
	// startup page (Settings → Startup, default favorites) to populate the
	// gallery with quick-access content.
	var selected *gallery.ImageInfo
	loadingImage := false
	abs, localKind := classifyLocalInput(arg)
	switch localKind {
	case localDir:
		viewer.ReadImageDir(abs, nil)
	case localImage:
		selected = gallery.NewImageInfo(-1, abs)
		viewer.ReadImageDir(filepath.Dir(abs), selected)
		loadingImage = true
	case localArchive:
		viewer.ReadImageArchive(abs)
	case localUnsupported:
		dialog.ShowError(fmt.Errorf("unsupported file type: %s", abs), myWindow)
	case localNone:
		if arg != "" {
			go loadTieURL(myWindow, viewer, tieClient.get(), fsTree, browseDir, arg)
			break
		}
		// Startup page (Settings → Startup): favorites (the default, images
		// tagged "favorite"), the latest imports, a chosen tag, or a blank
		// gallery. An explicit -tag flag overrides the configured page for this
		// launch.
		page := myApp.Preferences().StringWithFallback(prefStartupPage, startupFavorites)
		tagName := myApp.Preferences().String(prefStartupTag)
		flag.Visit(func(f *flag.Flag) {
			if f.Name == "tag" {
				page = startupTag
				tagName = *tieTag
			}
		})
		if viewer.Platform().IsMobile() {
			// A phone often starts in its camera import tree. Try
			// /DCIM/Camera and /DCIM first; when the collection has neither,
			// fall back to the configured startup page rather than showing the
			// virtual root (which usually holds only subdirectories). The
			// lookups and the page load are network calls, so they must not
			// run on the UI goroutine.
			go func() {
				tc := tieClient.get()
				dir := "/DCIM/Camera"
				uid, err := tc.DirUIDFromPath(dir)
				if err != nil || uid == "" {
					dir = "/DCIM"
					uid, err = tc.DirUIDFromPath(dir)
				}
				if err == nil && uid != "" {
					// showDir is fully asynchronous: it fetches the listing off
					// the UI goroutine and applies gallery + selection in one
					// fyne.Do pass, so no ChangeGallery here.
					fsTree.showDir(dir, "")
					return
				}
				applyStartupPage(viewer, tc, browseDir, page, tagName)
			}()
		} else {
			applyStartupPage(viewer, tieClient.get(), browseDir, page, tagName)
		}
	}

	viewer.OnImageChange = func(info *gallery.ImageInfo) {
		gallery.FocusImageViewOnDesktop(myWindow, viewer)
		curReader, _ = info.CustomReader.(*tieReader)
		// Overlay the tag panel on top of the image view. ChangeImage already
		// set Content.Objects to [CurrentImage]; append the taggerOverlay so
		// the panel can be toggled without rebuilding the content stack. The
		// quick tag bar goes underneath it so an open panel covers the bar.
		if quickEnabled {
			viewer.Content.Objects = append(viewer.Content.Objects, quickBar.Overlay)
			quickBar.SetImage(curReader)
		}
		viewer.Content.Objects = append(viewer.Content.Objects, taggerOverlay)
		viewer.Content.Refresh()
		// Track which image is displayed so Toggle opens the correct panel.
		if curReader != nil {
			tagger.SetCurrentHash(curReader.hash)
		} else {
			tagger.SetCurrentHash("")
		}
	}

	myWindow.SetContent(viewer.Content)
	if loadingImage {
		viewer.ChangeImage(selected)
	} else {
		viewer.LoadGallery()
		viewer.CreateView()
	}

	myWindow.Resize(fyne.NewSize(config.General.DefaultWidth, config.General.DefaultHeight))

	// Release the offline mirror stores (direct-mode file locks) on close.
	myWindow.SetOnClosed(func() {
		if offMgr != nil {
			offMgr.Close()
		}
	})

	myWindow.ShowAndRun()
}

// tieConfigPath is the resolved path the active tie config was loaded from
// and is saved back to by the settings tab. Set at startup and updated when a
// tie config is imported from the ☰ menu.
var tieConfigPath string

// prefTieCollection is the Preferences key holding tie-view's own tie
// collection (profile) selection, so it survives restarts without depending
// on the tie config's shared DefaultCollection.
const prefTieCollection = "tie.collection"

// prefTieConfig is the Preferences key remembering the tie config file
// imported from the ☰ menu, so the app reopens it on the next launch.
const prefTieConfig = "tie.config"

// fileHostNames returns the sorted names of the filehosts in a tie config,
// for error messages.
func fileHostNames(c client.Config) []string {
	names := make([]string, 0, len(c.FileHosts))
	for name := range c.FileHosts {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// tagLoadError turns a tags-registry read error into a user-facing message.
// ErrNotFound means the collection is reachable but has no tags yet, which is
// a normal empty state rather than a connection failure.
func tagLoadError(err error) string {
	if errors.Is(err, client.ErrNotFound) {
		return "No tags yet in this collection."
	}
	return "Tags unavailable: " + err.Error()
}

// applyStartupPage fills the gallery with the configured startup page. It is
// shared by desktop startup and the mobile fallback used when a collection has
// no /DCIM tree.
func applyStartupPage(viewer *gallery.Gallery, tc *client.TieClient, browseDir func(client.DirUID), page, tagName string) {
	switch page {
	case startupNone:
		// Leave the gallery empty until a tag is picked.
	case startupLatest:
		latestFromTie(viewer, tc, browseDir)
	case startupTag:
		if tagName != "" {
			readFromTie(viewer, tc, []string{tagName}, nil, "tag", browseDir)
		}
	default: // startupFavorites
		readFromTie(viewer, tc, []string{"favorite"}, nil, "tag", browseDir)
	}
}

// makeSidebar builds the navigation sidebar: the first tab browses images
// by tag, the second navigates the tie virtual filesystem, the third holds
// the connection and quick tag settings. onSwitchCollection rebinds the live
// client to a collection (and remembers it) when the user picks or applies
// one in the settings editor; onCollectionChanged runs after either, once
// the tag list reload has been kicked off. The extra returns let main re-run
// the tag lists and the current gallery query after an offline-mode flip
// (same need as a collection switch: every answer now comes from the other
// client).
func makeSidebar(window fyne.Window, viewer *gallery.Gallery, ref *tieRef, fsTree *tieFSTree, browseDir func(client.DirUID), tagger *imageTagger, quickEditor fyne.CanvasObject, activeCollection func() string, onSwitchCollection func(client.Config, string), onCollectionChanged func(), importTieConfig func()) (*container.AppTabs, func(bool), func(), func(client.Config, string)) {
	tagWidget, reloadTags, refreshGallery := makeTagSidebar(window, viewer, ref, browseDir, tagger, fsTree.refresh)
	// Pull-to-refresh on the grid retries both feeds: the tag registry and
	// the tree. This is the recovery path when the app started before the
	// network was ready and the first fetches failed. Keep the tag selection
	// so the current query is re-run against the recovered connection.
	viewer.OnPullRefresh = func() {
		reloadTags(false)
		refreshGallery()
		fsTree.refresh()
	}
	onApply := func() {
		reloadTags(true)
		if onCollectionChanged != nil {
			onCollectionChanged()
		}
	}
	settingsTab, reloadConnEditor := makeSettingsTab(ref, activeCollection, onSwitchCollection, onApply, quickEditor, importTieConfig)
	return container.NewAppTabs(
		container.NewTabItem("Tags", tagWidget),
		container.NewTabItem("Files", fsTree.tree),
		settingsTab,
	), reloadTags, refreshGallery, reloadConnEditor
}

// collectionNames returns the sorted collection names of a tie config.
func collectionNames(c client.Config) []string {
	names := make([]string, 0, len(c.Collections))
	for name := range c.Collections {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// ratingFilterOptions maps the rating Select's labels to filters. "Any" clears
// the constraint; "N" is exact; "N+" is at least N; "Unrated" uses the
// server-side MissingRelation predicate.
var ratingFilterOptions = []struct {
	label  string
	filter ratingFilter
}{
	{"Any", ratingFilter{mode: ratingAny}},
	{"Unrated", ratingFilter{mode: ratingUnrated}},
	{"5", ratingFilter{mode: ratingExact, n: 5}},
	{"4", ratingFilter{mode: ratingExact, n: 4}},
	{"3", ratingFilter{mode: ratingExact, n: 3}},
	{"2", ratingFilter{mode: ratingExact, n: 2}},
	{"1", ratingFilter{mode: ratingExact, n: 1}},
	{"4+", ratingFilter{mode: ratingMin, n: 4}},
	{"3+", ratingFilter{mode: ratingMin, n: 3}},
	{"2+", ratingFilter{mode: ratingMin, n: 2}},
	{"1+", ratingFilter{mode: ratingMin, n: 1}},
}

// sortModeOptions maps the sort Select's labels to sort modes.
var sortModeOptions = []struct {
	label string
	mode  sortMode
}{
	{"Default", sortDefault},
	{"Name ↑", sortNameAsc},
	{"Name ↓", sortNameDesc},
	{"Rating ↓", sortRatingDesc},
	{"Rating ↑", sortRatingAsc},
	{"Newest", sortNewest},
	{"Oldest", sortOldest},
}

// makeTagSidebar builds the tag sidebar: it lists the tags registered under
// the "tags" key and re-queries the gallery whenever the selection changes.
// When tags are selected the list is narrowed to tags that co-occur with the
// current selection (faceted refinement via CoTagsForQueryExcludingInput).
// Clearing the selection restores the original full list.
//
// It returns the widget, a reloadTags function and a refreshGallery function.
// reloadTags clears the current selection when clearSelection is true (a
// collection switch) or keeps it (pull-to-refresh) while re-fetching tags from
// the live client. refreshGallery re-runs the current tag/rating query.
//
// tagger, when non-nil, receives the full tag list via SetAllTags whenever
// the tag list is (re-)loaded. This keeps the image-tagger search trie in
// sync with the sidebar's tag list without a separate network request.
func makeTagSidebar(window fyne.Window, viewer *gallery.Gallery, ref *tieRef, browseDir func(client.DirUID), tagger *imageTagger, refreshTree func()) (fyne.CanvasObject, func(bool), func()) {
	ts := tagselection.NewTagSelection(window)
	// Sidebar uses include/exclude filtering, so show the checkbox.
	ts.ShowIncludeExclude = true
	// Quick-pick and search-result rows carry a ☆/★ button that toggles the
	// tag's membership in tie's ("tags","favorite") list — the same curation
	// the image tagger offers, reachable without opening an image.
	ts.ShowStars = true

	// Current filter/sort state, all read and written on the UI goroutine.
	curRating := ratingFilter{mode: ratingAny}
	curSort := sortDefault
	untaggedOnly := false

	// tagsGen numbers reloadTags fetches and coTagsGen numbers co-tag
	// refreshes: a reply from a superseded fetch — a collection switch or a
	// newer selection landed while it was in flight — is dropped instead of
	// refilling the sidebar with the previous collection's tags.
	var tagsGen, coTagsGen atomic.Uint64

	// refreshGallery re-queries the gallery from the live tag selection plus the
	// rating/sort/untagged controls. Used by every control's change handler.
	// queryGallery now applies asynchronously (fetch off the UI goroutine,
	// one fyne.Do to install), so no ChangeGallery here: on the UI goroutine
	// it used to wait out the whole query.
	refreshGallery := func() {
		in, ex := ts.SelectedTags()
		queryGallery(viewer, ref.get(), galleryFilter{
			include:      in,
			exclude:      ex,
			rating:       curRating,
			untaggedOnly: untaggedOnly,
			sort:         curSort,
		}, browseDir)
	}

	ratingSelect := widget.NewSelect(nil, func(label string) {
		for _, o := range ratingFilterOptions {
			if o.label == label {
				curRating = o.filter
				break
			}
		}
		refreshGallery()
	})
	for _, o := range ratingFilterOptions {
		ratingSelect.Options = append(ratingSelect.Options, o.label)
	}
	// Set the field directly (not SetSelectedIndex) so OnChanged does not fire
	// during construction — the sidebar is built before viewer.Init(), so an
	// early refreshGallery/ChangeGallery would run against an uninitialized view.
	ratingSelect.Selected = ratingFilterOptions[0].label // "Any"

	sortSelect := widget.NewSelect(nil, func(label string) {
		for _, o := range sortModeOptions {
			if o.label == label {
				curSort = o.mode
				break
			}
		}
		refreshGallery()
	})
	for _, o := range sortModeOptions {
		sortSelect.Options = append(sortSelect.Options, o.label)
	}
	sortSelect.Selected = sortModeOptions[0].label // "Default"

	// The Untagged toggle shows images that carry no tag at all (server-side
	// MissingRelation="tag"). Enabling it clears the tag selection; selecting a
	// tag later turns it back off (handled in OnSelectedChanged).
	var untaggedBtn *widget.Button
	untaggedBtn = widget.NewButton("Untagged", func() {
		untaggedOnly = !untaggedOnly
		if untaggedOnly {
			untaggedBtn.SetText("Untagged ✓")
			ts.ClearSelected() // fires OnSelectedChanged → would clear the flag
			untaggedOnly = true
		} else {
			untaggedBtn.SetText("Untagged")
		}
		refreshGallery()
	})

	// connStatus/retryBtn make a failed tag fetch actionable: the tag list
	// label stays short, while the actual error (DNS, auth, empty collection)
	// is shown here with a retry that re-reads the registry.
	connStatus := widget.NewLabel("")
	connStatus.Wrapping = fyne.TextWrapWord
	connStatus.Hide()
	var retryBtn *widget.Button
	retryBtn = widget.NewButton("Retry", nil)
	retryBtn.Hide()

	controls := container.NewVBox(
		container.NewGridWithColumns(2,
			container.NewBorder(nil, nil, widget.NewLabel("Rating"), nil, ratingSelect),
			container.NewBorder(nil, nil, widget.NewLabel("Sort"), nil, sortSelect),
		),
		untaggedBtn,
		connStatus,
		retryBtn,
	)

	// allTags is the full tag list and starred the tie favorites from the
	// most recent fetch, kept current by star toggles. allFavorites and
	// allFavoritesLabel are the quick-pick list shown while nothing is
	// selected: the favorites, or every tag when none are configured. All
	// reads and writes happen on the UI goroutine (inside fyne.Do), so no
	// mutex is needed.
	var allTags []string
	var starred []string
	var allFavorites []string
	var allFavoritesLabel string

	// applyFavoritesView recomputes the default quick-pick list from starred
	// and allTags, and shows it when no selection narrows the list.
	applyFavoritesView := func() {
		if len(starred) == 0 {
			allFavorites, allFavoritesLabel = allTags, "All tags"
		} else {
			allFavorites, allFavoritesLabel = starred, "Favorites"
		}
		if in, ex := ts.SelectedTags(); len(in) == 0 && len(ex) == 0 {
			ts.SetListLabel(allFavoritesLabel)
			ts.SetFavorites(allFavorites)
		}
	}

	// setStarred records a star toggle locally (no tie write): the sidebar's
	// ☆/★ state, the default quick-pick list, and the tagger's starred set.
	setStarred := func(tag string, isStarred bool) {
		idx := slices.Index(starred, tag)
		switch {
		case isStarred && idx < 0:
			starred = append(starred, tag)
			sort.Strings(starred)
		case !isStarred && idx >= 0:
			starred = slices.Delete(starred, idx, idx+1)
		default:
			return
		}
		ts.ToggleStar(tag, isStarred)
		applyFavoritesView()
		if tagger != nil {
			tagger.SetFavoriteTags(starred)
		}
	}

	// Starring here persists to tie like the tagger's star button does; the
	// optimistic update is rolled back if the write fails.
	ts.OnStar = func(tag string, isStarred bool) {
		window.Canvas().Unfocus() // the star button took keyboard focus
		setStarred(tag, isStarred)
		go func() {
			tc := ref.get()
			var err error
			if isStarred {
				err = tc.RegisterFavorite(tag)
			} else {
				err = tc.UnregisterFavorite(tag)
			}
			if err != nil {
				fmt.Printf("sidebar: failed to %s tag %q: %v\n",
					map[bool]string{true: "star", false: "unstar"}[isStarred], tag, err)
				fyne.Do(func() {
					// Roll back only if this attempt is still the current
					// state: a later successful toggle must not be undone
					// by an older attempt's failure landing late.
					if slices.Contains(starred, tag) == isStarred {
						setStarred(tag, !isStarred)
					}
				})
			}
		}()
	}

	if tagger != nil {
		// Tags added to images via the tagger are registered in tie's
		// "tags"/"all" index by syncTags, which then fires OnTagsAdded on the
		// UI goroutine. Add genuinely new tags to the sidebar's search trie
		// (and the full-list snapshot) without a reload — reloadTags would
		// clear the user's current search selection.
		tagger.OnTagsAdded = func(tags []string) {
			changed := false
			for _, tag := range tags {
				if !slices.Contains(allTags, tag) {
					allTags = append(allTags, tag)
					changed = true
				}
				ts.AddTag(tag)
			}
			// In the "no favorites configured" fallback the quick-pick list
			// shows every tag; refresh it to include the new arrivals.
			if changed && allFavoritesLabel == "All tags" {
				applyFavoritesView()
			}
		}
		// Stars toggled in the tagger (already written to tie there) update
		// the sidebar without a second write.
		tagger.OnStarChanged = setStarred
	}

	// reloadTags re-fetches tags from the live client. clearSelection drops the
	// current tag selection (a collection switch); pull-to-refresh keeps it so
	// refreshGallery can re-run the same query. Safe to call at any time; the
	// network fetch runs in a goroutine.
	reloadTags := func(clearSelection bool) {
		gen := tagsGen.Add(1)
		coTagsGen.Add(1) // also drop any in-flight co-tag reply
		fyne.Do(func() {
			if clearSelection {
				ts.ClearSelected()
			}
			ts.ClearAllTags()
			ts.ClearFavorites()
			ts.SetStarred(nil)
			allTags = nil
			starred = nil
			allFavoritesLabel = ""
			ts.SetListLabel("Loading…")
			connStatus.Hide()
			retryBtn.Hide()
		})
		go func() {
			tc := ref.get()
			row, err := tc.Get(string(client.RelTags))
			if err != nil {
				fmt.Println("Error getting tags:", err)
				msg := tagLoadError(err)
				label := "Error loading tags"
				if errors.Is(err, client.ErrNotFound) {
					label = "No tags yet"
				}
				fyne.Do(func() {
					if gen != tagsGen.Load() {
						return
					}
					ts.SetListLabel(label)
					connStatus.SetText(msg)
					connStatus.Show()
					retryBtn.Show()
				})
				return
			}
			fyne.Do(func() {
				if gen != tagsGen.Load() {
					return // superseded by a newer reload (collection switch)
				}
				connStatus.Hide()
				retryBtn.Hide()
				allTags = client.RowValues(row, client.RelAll)
				for _, tag := range allTags {
					ts.AddTag(tag)
				}
				// The ☆/★ state reflects the real ("tags","favorite")
				// relation; applyFavoritesView substitutes "every tag" for
				// the quick-pick list when no favorites are configured, so
				// the sidebar isn't empty until something is typed.
				starred = client.RowValues(row, client.RelFavorite)
				sort.Strings(starred)
				ts.SetStarred(starred)
				applyFavoritesView()
				if tagger != nil {
					tagger.SetAllTags(allTags)
					tagger.SetFavoriteTags(starred)
				}
			})
		}()
	}

	retryBtn.OnTapped = func() {
		reloadTags(true)
		if refreshTree != nil {
			refreshTree()
		}
	}

	reloadTags(true) // initial load

	ts.OnSelectedChanged = func() {
		in, ex := ts.SelectedTags()
		// Clicking a tag row or include/exclude checkbox moves keyboard
		// focus to that widget, and typed keys would no longer reach the
		// window-level gallery hotkeys. Release it.
		window.Canvas().Unfocus()
		// Selecting any tag exits untagged-only mode; an empty selection (e.g.
		// from ClearSelected when entering untagged mode) leaves it untouched.
		if (len(in) > 0 || len(ex) > 0) && untaggedOnly {
			untaggedOnly = false
			untaggedBtn.SetText("Untagged")
		}
		refreshGallery()
		// With the sidebar in a drawer it covers the grid it just changed, so
		// a pick returns the user to the results; the chip row summarises the
		// selection that is now off-screen and reopens the drawer. In the split
		// layout the sidebar itself shows the selection, so no chips.
		if viewer.SidebarDrawer {
			viewer.SetFilterChips(gallery.TagFilterChips(in, ex, func(tag string) {
				ts.RemoveSelected(tag)
			}), viewer.OpenSidebar)
			viewer.CloseSidebar()
		}

		// Refresh the tag list in the background. Copies of in/ex are
		// passed so the goroutine is safe from later UI changes.
		inSnap := append([]string(nil), in...)
		exSnap := append([]string(nil), ex...)
		cgen := coTagsGen.Add(1)
		go func() {
			if len(inSnap) == 0 && len(exSnap) == 0 {
				// Nothing selected: restore the original full list.
				fyne.Do(func() {
					if cgen != coTagsGen.Load() {
						return
					}
					ts.ClearAllTags()
					for _, tag := range allTags {
						ts.AddTag(tag)
					}
					ts.SetListLabel(allFavoritesLabel)
					ts.SetFavorites(allFavorites)
				})
				return
			}
			coTags, err := ref.get().CoTagsForQueryExcludingInput(inSnap, exSnap, "")
			if err != nil {
				fmt.Println("Error getting co-tags:", err)
				return
			}
			fyne.Do(func() {
				if cgen != coTagsGen.Load() {
					return // a newer selection's co-tags already landed
				}
				ts.ClearAllTags()
				for _, tag := range coTags {
					ts.AddTag(tag)
				}
				if len(coTags) > 0 {
					ts.SetListLabel("Related tags")
				} else {
					ts.SetListLabel("No related tags")
				}
				ts.SetFavorites(coTags)
			})
		}()
	}

	sidebar := container.NewBorder(controls, nil, nil, nil, ts)
	return sidebar, reloadTags, refreshGallery
}

// openTieVideo opens a libmpv video player window for a tie video entry.
// It streams directly from the filehost URL when available; otherwise it
// falls through to downloading the content to a temporary file.
func openTieVideo(viewer *gallery.Gallery, info *gallery.ImageInfo) {
	var src string
	var tmpFile string

	if vs, ok := info.CustomReader.(gallery.VideoStreamer); ok {
		src = vs.StreamURL()
	}
	if src == "" {
		// Fallback: download the blob to a temp file.
		r, err := info.CustomReader.GetReader()
		if err != nil {
			fmt.Println("Error reading video:", err)
			return
		}
		tmp, err := os.CreateTemp("", "imgview-tie-vid-*")
		if err != nil {
			return
		}
		if _, err2 := r.Seek(0, io.SeekStart); err2 == nil {
			if _, cerr := io.Copy(tmp, r); cerr != nil {
				// A truncated blob must not play: abort and clean up
				// instead of opening a partial temp file.
				fmt.Println("Error downloading video:", cerr)
				tmp.Close()
				os.Remove(tmp.Name())
				return
			}
		}
		tmp.Close()
		src = tmp.Name()
		tmpFile = tmp.Name()
	}

	player, err := mpvplayer.NewMPVPlayer(src)
	if err != nil {
		fmt.Println("Error starting video player:", err)
		if tmpFile != "" {
			os.Remove(tmpFile)
		}
		return
	}

	fyne.Do(func() {
		var onClose func()
		if tmpFile != "" {
			onClose = func() { os.Remove(tmpFile) }
		}
		viewer.ShowVideo(player, info.Path, onClose)
	})
}
