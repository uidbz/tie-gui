package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	tieclient "github.com/uidbz/tie/client"
	pwclient "github.com/uidbz/tie/tieaudio/client"

	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/config"
	"github.com/uidbz/tie-gui/tieconfig"
)

// buildSettingsTab builds the Settings tab of the sidebar (the tie config
// connection editor plus the app-level form). The App shell uses the same tab
// item to open the settings view, so the sidebar shows Tags / Files /
// Settings like tie-view's.
func (a *App) buildSettingsTab() *container.TabItem {
	// Playback target: a pwplay-server over HTTP, or on-device playback via
	// pwplay's player engine (the default on Android). Applies on Save —
	// the transport and queue are re-wired live, no restart needed.
	backendOptions := []string{
		"this device (on-device playback)",
		"pwplay server (remote playback)",
	}
	backendValues := []string{config.BackendLocal, config.BackendPwplay}
	backend := widget.NewSelect(backendOptions, nil)
	backend.Selected = backendOptions[1]
	for i, v := range backendValues {
		if v == a.session.Cfg.Backend {
			backend.Selected = backendOptions[i]
		}
	}
	backendValue := func() string {
		for i, text := range backendOptions {
			if text == backend.Selected {
				return backendValues[i]
			}
		}
		return config.DefaultBackend()
	}

	server := widget.NewEntry()
	server.SetText(a.session.Cfg.PwplayServer)
	server.SetPlaceHolder("http://host:8080")

	tieCfgEntry := widget.NewEntry()
	tieCfgEntry.SetText(a.session.Cfg.TieConfig)
	tieCfgEntry.SetPlaceHolder("(blank = tie default config)")

	fileHost := widget.NewEntry()
	fileHost.SetText(a.session.Cfg.FileHost)
	fileHost.SetPlaceHolder("(blank = tie default filehost)")

	// Layout override. Width alone cannot classify a tablet (the same device is
	// ~800dp portrait and ~1280dp landscape, and whether a 10" screen *should*
	// show the split layout is taste), so the automatic choice is only the
	// default. a.layoutInfo reports what is in effect and the width it was
	// derived from — refreshed whenever the settings view is opened or the
	// layout changes, since neither is discoverable otherwise.
	layoutOptions := []string{
		"Automatic (by window width)",
		"Compact (drawer sidebar, grouped playlist, mini player)",
		"Regular (sidebar and playlist panes, wide player)",
	}
	layoutPrefs := []string{config.LayoutAuto, config.LayoutCompact, config.LayoutRegular}
	layout := widget.NewSelect(layoutOptions, func(label string) {
		for i, text := range layoutOptions {
			if text == label {
				a.SetLayoutPreference(layoutPrefs[i])
				return
			}
		}
	})
	// Set the field directly so OnChanged does not fire during construction
	// (which would re-apply the layout while the shell is still being built).
	layout.Selected = layoutOptions[0]
	for i, pref := range layoutPrefs {
		if pref == a.session.Cfg.Layout {
			layout.Selected = layoutOptions[i]
		}
	}
	a.layoutInfo = widget.NewLabel("")

	// Theme override. Empty follows the operating system; Light/Dark force
	// the tie palette and apply immediately (Fyne refreshes the window tree).
	themeOptions := []string{
		"System (follow OS)",
		"Light",
		"Dark",
	}
	themeValues := []string{config.ThemeSystem, config.ThemeLight, config.ThemeDark}
	themeSel := widget.NewSelect(themeOptions, func(label string) {
		for i, text := range themeOptions {
			if text == label {
				a.SetThemePreference(themeValues[i])
				return
			}
		}
	})
	themeSel.Selected = themeOptions[0]
	for i, mode := range themeValues {
		if mode == a.session.Cfg.Theme {
			themeSel.Selected = themeOptions[i]
		}
	}

	// Startup page: what the cover wall shows at launch (and after a
	// collection switch). Saved with the rest of the form; applies at the
	// next launch.
	startupOptions := []string{
		"Home (new, recent, related)",
		"Blank (pick tags or a folder)",
		"Latest albums",
		"Downloaded (pinned offline)",
		"Favorites (tag: favorite)",
		"Playlists",
		"A tag…",
	}
	startupPages := []string{
		config.StartupHome,
		config.StartupBlank,
		config.StartupLatest,
		config.StartupDownloaded,
		config.StartupFavorites,
		config.StartupPlaylists,
		config.StartupTag,
	}
	startupPageFor := func(label string) string {
		for i, text := range startupOptions {
			if text == label {
				return startupPages[i]
			}
		}
		return config.StartupHome
	}
	startup := widget.NewSelect(startupOptions, nil)
	startup.Selected = startupOptions[0]
	for i, page := range startupPages {
		if page == a.session.Cfg.StartupPage {
			startup.Selected = startupOptions[i]
		}
	}
	startupTag := widget.NewEntry()
	startupTag.SetText(a.session.Cfg.StartupTag)
	startupTag.SetPlaceHolder("(tag shown when startup page is “A tag…”)")

	current := func() config.AppConfig {
		return config.AppConfig{
			Backend:      backendValue(),
			PwplayServer: server.Text,
			TieConfig:    tieCfgEntry.Text,
			FileHost:     fileHost.Text,
			// Preserve the collection selection, column customization, wall view
			// choice, tag explorer preferences and layout override: the collection
			// is picked via the connection editor below, columns from the
			// album/queue/wall views, the wall view and tag explorer from their own
			// controls, and the layout from its own select (which applies
			// immediately); rebuilding from scratch would drop all of them.
			TieCollection:   a.session.Cfg.TieCollection,
			Offline:         a.session.Cfg.Offline,
			AlbumColumns:    a.session.Cfg.AlbumColumns,
			QueueColumns:    a.session.Cfg.QueueColumns,
			BrowseView:      a.session.Cfg.BrowseView,
			WallColumns:     a.session.Cfg.WallColumns,
			TagExplorerView: a.session.Cfg.TagExplorerView,
			TagExplorerSort: a.session.Cfg.TagExplorerSort,
			Layout:          a.session.Cfg.Layout,
			Theme:           a.session.Cfg.Theme,
			StartupPage:     startupPageFor(startup.Selected),
			StartupTag:      startupTag.Text,
		}
	}

	form := widget.NewForm(
		widget.NewFormItem("playback", backend),
		widget.NewFormItem("pwplay server", server),
		widget.NewFormItem("tie config", tieCfgEntry),
		widget.NewFormItem("filehost", fileHost),
		widget.NewFormItem("layout", layout),
		widget.NewFormItem("", a.layoutInfo),
		widget.NewFormItem("theme", themeSel),
		widget.NewFormItem("startup page", startup),
		widget.NewFormItem("startup tag", startupTag),
	)

	save := widget.NewButton("Save", func() {
		cfg := current()
		if cfg.TieConfig != a.session.Cfg.TieConfig {
			// A different tie config file was typed into the form: resolve its
			// collection and point the connection editor at the new file too,
			// so its next Apply does not write the previous config.
			tieCfg := config.LoadTieConfig(cfg.TieConfig)
			cfg.TieCollection = tieconfig.AppCollection(tieCfg, cfg.TieCollection, config.DefaultTieCollection)
			if a.refreshTieConfigUI != nil {
				a.refreshTieConfigUI(cfg.TieConfig, tieCfg, cfg.TieCollection)
			}
		}
		if err := config.Save(cfg); err != nil {
			dialog.ShowError(err, a.win)
			return
		}
		// Rebuild the data session from the new config off the UI goroutine
		// (config read, client construction, audio-device init) and adopt it
		// when ready; adoptSession rewires every holder.
		a.applySession(cfg)
		dialog.ShowInformation("Saved", "Settings saved.", a.win)
	})

	var test *widget.Button
	test = widget.NewButton("Test pwplay connection", func() {
		srv := current().PwplayServer
		test.Disable()
		// Ping off the UI goroutine: the pwplay client has no timeout, so a
		// black-holed host would otherwise freeze the window. Do NOT build a
		// full data.Session here — for backend=local that would spin up an
		// audio engine nobody ever closes.
		go func() {
			_, err := pwclient.New(srv).Status()
			fyne.Do(func() {
				test.Enable()
				if err != nil {
					dialog.ShowError(err, a.win)
					return
				}
				dialog.ShowInformation("Connected", "pwplay server reachable.", a.win)
			})
		}()
	})

	// No Back button: in the regular layout the page is a sidebar tab, and in
	// the compact layout the persistent nav bar (and the system Back key)
	// lead away from it.
	header := container.NewVBox(
		widget.NewLabelWithStyle("Settings", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		widget.NewSeparator(),
	)

	// Connection editor: edit the tie config's [Collections.*] entries as
	// TOML in-app (matching tie-view's Settings tab), so a connection or
	// collection can be set up comfortably on Android. Picking a collection in
	// the dropdown switches this app to it immediately and remembers the
	// choice in tie-audio's own config — the tie file's shared
	// DefaultCollection is only touched by Apply, so the apps don't fight
	// over it. Both paths rebuild the data session from the applied config
	// (the live client is never mutated in place, so background fetchers
	// keep a valid old session) and adoptSession clears everything cached
	// per connection: cover cache, tree listings, tags and the album wall.
	// currentTiePath is the tie config file the connection editor edits and
	// the path the next session rebuild will load. Importing a config from the
	// ☰ menu updates it in place (refreshTieConfigUI), so this page need not
	// be rebuilt.
	currentTiePath := a.session.Cfg.TieConfig
	switchCollection := func(name string) {
		cfg := a.session.Cfg
		cfg.TieConfig = currentTiePath
		cfg.TieCollection = name
		if err := config.Save(cfg); err != nil {
			dialog.ShowError(err, a.win)
			return
		}
		a.applySession(cfg)
	}
	connEditor, reloadConnEditor := tieconfig.EditorWithReload(
		a.session.Tie.Config,
		func() string { return tieconfig.ResolvePath(currentTiePath) },
		a.session.Collection,
		func(name string) {
			switchCollection(name)
		},
		func(saved tieclient.Config) {
			// The editor has written the tie config file; rebuilding the
			// session (which reads it back) applies the new connection.
			cfg := a.session.Cfg
			cfg.TieConfig = currentTiePath
			a.applySession(cfg)
		})
	// An imported tie config replaces the file this page edits: show the new
	// path in the app form and repopulate the connection editor from the
	// loaded config so its next Apply writes to the imported file.
	a.refreshTieConfigUI = func(path string, tieCfg tieclient.Config, collection string) {
		currentTiePath = path
		tieCfgEntry.SetText(path)
		reloadConnEditor(tieCfg, collection)
	}

	connLabel := widget.NewLabelWithStyle("Connection (tie config)", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	// Import is reachable from Settings as well as the ☰ menu: Settings is the
	// natural place to look for loading another tie config. It runs the same
	// picker/persist/rebuild flow and refreshes this page's editor in place.
	importBtn := widget.NewButton("Import tie config…", a.importTieConfig)
	connHeader := container.NewBorder(nil, nil, nil, importBtn, connLabel)

	// The page is a nested border: the app form sits in the top section, the
	// connection editor is the center and gets all remaining space. The
	// editor scrolls itself, so it must NOT live in a VBox (that would
	// collapse it to its small scroll minimum) — and the sections above it
	// (header, form, label) are border sections, which size to their own
	// MinSize even on narrow mobile windows, so nothing collapses.
	content := container.NewBorder(header, nil, nil, nil,
		container.NewBorder(
			container.NewVBox(form, container.NewHBox(save, test)),
			nil, nil, nil,
			container.NewBorder(connHeader, nil, nil, nil, connEditor),
		))
	a.refreshLayoutInfo()
	return container.NewTabItemWithIcon("Settings", theme.SettingsIcon(), content)
}
