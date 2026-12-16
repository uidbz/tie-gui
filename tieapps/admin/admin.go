// Package admin is tie's administration app: one page showing every tie
// server the user's config reaches — triplestores, filehosts (stores, disks,
// scrub, reaper, read cache), runner fleets (hosts, resources, running and
// queued jobs, usage) and tie-smb shares — refreshed on a timer.
//
// The page (scene.json + page.risor) only presents. The Go host collects: it
// fetches each server's read-only admin endpoint with the credentials from the
// tie config and admin.toml, normalizes the answers into flat records and
// hands them to the page as an onSnapshot event. Credentials never reach the
// script, and the host offers the script no file, exec or network access of
// its own.
package admin

import (
	_ "embed"

	"github.com/uidbz/tie-gui/tieapps"
)

//go:embed scene.json
var doc []byte

//go:embed page.risor
var script []byte

func init() {
	tieapps.Register(tieapps.App{
		Name:        "admin",
		Title:       "tie admin",
		Description: "Status and statistics of the tie servers in your config",
		Doc:         doc,
		Script:      script,
		NewHost:     newHost,
	})
}
