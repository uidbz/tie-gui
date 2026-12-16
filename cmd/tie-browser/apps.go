package main

// Built-in scene apps (tieapps): app:<name> pages compiled into the binary.
// Unlike a scene from the collection they are code we ship, so an app may
// bring a Go host (host() in its script). They are read-only: the designer
// does not open them.

import (
	"context"
	"fmt"
	"log"
	"sync/atomic"
	"time"

	risor3 "github.com/deepnoodle-ai/risor/go/v3"
	"github.com/uidbz/fynerisor/browser"
	"github.com/uidbz/fynerisor/gui/scene3"
	"github.com/uidbz/tie-gui/tieapps"
	"github.com/uidbz/tie-gui/tieconfig"
)

func loadApp(ref string) (*browser.Page, error) {
	app, ok := tieapps.Get(ref)
	if !ok {
		return nil, fmt.Errorf("no built-in app %q", tieapps.Name(ref))
	}
	return &browser.Page{
		URL: tieapps.Scheme + app.Name, Kind: browser.KindScene, Body: app.Doc,
		Version: "builtin", Writable: false, Script: app.Script,
	}, nil
}

// appLimits is the per-event budget for built-in apps: they render whole
// tables per event, which a stored scene's default envelope would cut short.
func appLimits() risor3.Limits {
	return risor3.Limits{Steps: 5_000_000, Allocation: 5_000_000, Deadline: 2 * time.Second}
}

// appHost builds the host for an app: page, the Attach hook that connects its
// events to the page, and a close func (always non-nil, idempotent).
func (t *TieBrowser) appHost(url string) (tieapps.Host, func(*scene3.Page), func()) {
	noop := func() {}
	if !tieapps.IsApp(url) {
		return nil, nil, noop
	}
	app, ok := tieapps.Get(url)
	if !ok || app.NewHost == nil {
		return nil, nil, noop
	}
	ctx, cancel := context.WithCancel(context.Background())
	var page atomic.Pointer[scene3.Page]
	env := &tieapps.Env{
		Window:    t.fyneWin,
		Config:    t.tc.Config,
		ConfigDir: tieconfig.Dir(),
		Ctx:       ctx,
		Emit: func(handler string, ev map[string]any) {
			p := page.Load()
			if p == nil || ctx.Err() != nil {
				return
			}
			if err := p.Dispatch(ctx, handler, ev); err != nil && ctx.Err() == nil {
				log.Printf("tie-browser: %s: %s: %v", url, handler, err)
			}
		},
	}
	h := app.NewHost(env)
	var closed atomic.Bool
	return h, func(p *scene3.Page) { page.Store(p) }, func() {
		if closed.CompareAndSwap(false, true) {
			cancel()
			h.Close()
		}
	}
}
