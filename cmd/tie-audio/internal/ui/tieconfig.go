package ui

import (
	"fmt"

	"fyne.io/fyne/v2/dialog"

	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/config"
	"github.com/uidbz/tie-gui/tieconfig"
)

// importTieConfig switches the app to another tie config file picked from the
// ☰ menu ("Import tie config…"). The picked path is validated first so a
// broken file never replaces a working connection, persisted in
// AppConfig.TieConfig (so it survives restarts), and applied by rebuilding the
// session. The Settings page's connection editor is reloaded to edit the
// imported file instead of the previous one.
func (a *App) importTieConfig() {
	tieconfig.PickConfigFile(a.win, func(path string) {
		tieCfg, err := tieconfig.LoadFile(path)
		if err != nil {
			dialog.ShowError(fmt.Errorf("cannot load tie config %s: %w", path, err), a.win)
			return
		}
		cfg := a.session.Cfg
		cfg.TieConfig = path
		cfg.TieCollection = tieconfig.AppCollection(tieCfg, cfg.TieCollection, config.DefaultTieCollection)
		if err := config.Save(cfg); err != nil {
			dialog.ShowError(err, a.win)
			return
		}
		if a.refreshTieConfigUI != nil {
			a.refreshTieConfigUI(cfg.TieConfig, tieCfg, cfg.TieCollection)
		}
		a.applySession(cfg)
	})
}
