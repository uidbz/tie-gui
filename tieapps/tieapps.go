// Package tieapps holds tie's built-in scene apps: fynerisor scene3 pages
// (scene.json + a page.risor sidecar) compiled into the binary, plus the
// trusted Go host each one needs. tie-browser opens them as app:<name>.
//
// A scene stored in a tie collection is data anyone with write access can
// change, so tie-browser gives such pages no host capabilities. A built-in app
// is code shipped with the binary, so it may have a host: the admin app's,
// for example, talks to tie servers with the credentials from the user's tie
// config, without those credentials ever reaching the script.
//
// An app registers itself from its package's init (Register); a host binary
// links the apps it wants with a blank import:
//
//	import _ "github.com/uidbz/tie-gui/tieapps/admin"
package tieapps

import (
	"context"
	"sort"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	risor3 "github.com/deepnoodle-ai/risor/go/v3"
	"github.com/uidbz/tie/client"
)

// Scheme prefixes a built-in app's URL: app:admin.
const Scheme = "app:"

// Env is what a host binary hands an app's host for one open page.
type Env struct {
	// Window hosts dialogs.
	Window fyne.Window
	// Config is the user's tie client config; ConfigDir the directory it was
	// loaded from, where an app keeps its own settings file.
	Config    client.Config
	ConfigDir string
	// Ctx is cancelled when the page closes: background work must stop.
	Ctx context.Context
	// Emit dispatches a synthetic event to the page's named handler. It is
	// safe from any goroutine and drops events after the page closed.
	Emit func(handler string, ev map[string]any)
}

// Host is an app's per-page host object.
type Host interface {
	// Decls are the script declarations it adds (normally one HostDecl).
	Decls() []risor3.Decl
	// Close stops background work; called when the page goes away.
	Close()
}

// App is one built-in scene app.
type App struct {
	// Name is the URL name: app:<Name>. Lower case, [a-z0-9-].
	Name string
	// Title and Description are for menus and listings.
	Title, Description string
	// Doc is the fynerisor.scene/1 document; Script its v3 sidecar.
	Doc, Script []byte
	// NewHost builds the host for one page, or is nil for a page without
	// host capabilities.
	NewHost func(env *Env) Host
}

var (
	mu   sync.RWMutex
	apps = map[string]App{}
)

// Register adds an app. A duplicate name panics: it is a programming error.
func Register(a App) {
	mu.Lock()
	defer mu.Unlock()
	if _, dup := apps[a.Name]; dup {
		panic("tieapps: duplicate app " + a.Name)
	}
	apps[a.Name] = a
}

// Get returns the app an app: URL (or bare name) names.
func Get(ref string) (App, bool) {
	mu.RLock()
	defer mu.RUnlock()
	a, ok := apps[Name(ref)]
	return a, ok
}

// Name extracts the app name from app:<name>, app:/<name> or a bare name.
func Name(ref string) string {
	ref = strings.TrimPrefix(ref, Scheme)
	return strings.Trim(ref, "/")
}

// IsApp reports whether ref is an app: URL.
func IsApp(ref string) bool { return strings.HasPrefix(ref, Scheme) }

// List returns the registered apps, ordered by name.
func List() []App {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]App, 0, len(apps))
	for _, a := range apps {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
