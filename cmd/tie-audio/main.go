package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/dialog"

	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/config"
	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/data"
	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/mpris"
	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/ui"
	"github.com/uidbz/tie-gui/tiestyle"
)

func main() {
	// -control drives an already running instance over MPRIS and exits,
	// without opening a window — for window-manager key bindings, e.g. sway:
	//   bindsym XF86AudioPlay exec tie-audio -control play-pause
	control := flag.String("control", "",
		"send an action to the running tie-audio and exit: "+strings.Join(mpris.Actions, ", "))
	flag.Parse()
	if *control != "" {
		if err := mpris.Control(*control); err != nil {
			fmt.Fprintln(os.Stderr, "tie-audio:", err)
			os.Exit(1)
		}
		return
	}

	// Grace must cover the full window-close cleanup budget (three
	// closeWithin steps of 2s each in ui.App) with margin: a 3s fuse used
	// to force-kill the process before the history recorder's final drain
	// even started.
	forceExitOnSignal(10 * time.Second)

	cfg, _ := config.Load()
	session := data.NewSession(cfg)

	a := app.New()
	tiestyle.ApplyMode(a, cfg.Theme)
	w := a.NewWindow("tie-audio")
	root := ui.NewApp(w, session)
	w.SetContent(root.Root())
	w.Resize(fyne.NewSize(1000, 700))
	if session.BackendErr != nil {
		dialog.ShowError(fmt.Errorf("local playback unavailable, using pwplay remote: %w", session.BackendErr), w)
	}
	// The offline store is attached inside NewApp; report a failed open only
	// after that (it clears the construction-time "no manager" note).
	if session.OfflineErr != nil && cfg.Offline {
		dialog.ShowError(fmt.Errorf("offline mode unavailable, staying online: %w", session.OfflineErr), w)
	}
	w.ShowAndRun()
}

// forceExitOnSignal makes SIGINT/SIGTERM (Ctrl+C, kill) always end the
// process. Fyne handles those signals by queueing a Quit onto the UI
// goroutine, so if that goroutine is ever blocked the signal does nothing and
// only SIGKILL helps (tie-audio once hung like this in the playback engine's
// Close). This handler runs alongside Fyne's: it gives the normal shutdown
// grace to finish, then exits; a second signal exits immediately.
func forceExitOnSignal(grace time.Duration) {
	ch := make(chan os.Signal, 2)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-ch
		select {
		case <-ch:
		case <-time.After(grace):
			fmt.Fprintln(os.Stderr, "tie-audio: shutdown did not finish, forcing exit")
		}
		os.Exit(130)
	}()
}
