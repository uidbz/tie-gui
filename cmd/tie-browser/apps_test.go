package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"image/png"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	tiestore "github.com/uidbz/fynerisor/scene/store/tie"
	"github.com/uidbz/tie-gui/tiestyle"
	"github.com/uidbz/tie/client"
)

// fakeTie serves canned answers for every kind of tie server the admin app
// reads, behind Basic auth (user ops/pw) like the real admin endpoints.
func fakeTie(t *testing.T) *httptest.Server {
	t.Helper()
	process := `"process": {"build": {"version": "v9.9.9"}, "uptime_seconds": 7200, "heap_alloc_bytes": 50000000}`
	routes := map[string]string{
		"/fh/-/admin/stats": `{` + process + `, "stores": [{"name": "default", "branches": [
			{"id": "a", "path": "/disk1", "mode": "rw", "online": true, "space_known": true, "total_bytes": 1000000000, "free_bytes": 250000000, "free_fraction": 0.25, "blobs": 1200, "blob_bytes": 700000000, "scrub": {"checked": 1200, "last_complete": "2026-12-01T00:00:00Z"}},
			{"id": "b", "path": "/disk2", "mode": "nc", "online": false, "offline_reason": "identity file missing (is the disk mounted?)"}]}],
			"reaper": {"enabled": true, "passes": 3, "skipped_for": ["default:/disk2"]},
			"cache": {"max_bytes": 1000, "bytes": 500, "hits": 90, "misses": 10}}`,
		"/ts/-/admin/stats": `{` + process + `, "requests": {"max_concurrent": 64, "in_flight": 1}, "collections": [
			{"namespace": "Collections", "collection": "Main", "on_disk": true, "entries": 54321, "file_bytes": 9000000, "records": 80000, "free_slots": 12}]}`,
		"/smb/-/admin/stats": `{` + process + `, "share": {"name": "tie", "listen_on": ":445", "users": [{"name": "ops", "role": "admin"}]},
			"triplestore": "http://ts", "filehost": "http://fh", "cache": {"max_bytes": 1073741824, "bytes": 100, "entries": 1}, "pending_writes": 2, "spooled": 0}`,
		"/run/api/fleet":        `{"Servers": ["SELF/run"]}`,
		"/run/api/capabilities": `{"IsAvailable": true, "FreeCPU": 6, "TotalCPU": 8, "FreeRAMMB": 8192, "TotalRAMMB": 16384, "Version": "v1.2.3", "Capabilities": ["docker"]}`,
		"/run/api/running":      `[{"JobID": "j1", "Handler": "render", "Status": "running", "User": "bob", "Percent": 40, "StartedUnix": 1}]`,
		"/run/api/queue":        `[]`,
		"/run/api/stats":        `{"Total": 10, "Succeeded": 9, "Failed": 1, "MonthlyUsage": [{"Month": "2026-12", "Count": 10}]}`,
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if strings.Contains(r.URL.Path, "/-/admin/") {
			if u, p, _ := r.BasicAuth(); u != "ops" || p != "pw" {
				http.Error(w, "no", http.StatusUnauthorized)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, strings.ReplaceAll(body, "SELF", srv.URL))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestAdminAppEndToEnd opens app:admin the way a user does and checks that
// the page compiles, the host polls every configured server, and the
// snapshot reaches the page.
func TestAdminAppEndToEnd(t *testing.T) {
	srv := fakeTie(t)
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	t.Setenv("HOME", cfgHome)
	dir := filepath.Join(cfgHome, "tie")
	os.MkdirAll(dir, 0o755)
	adminToml := fmt.Sprintf(`RefreshSeconds = 60
IgnoreTieConfig = true
[[TripleStores]]
Name = "main"
URL = "%[1]s/ts"
Username = "ops"
Password = "pw"
[[FileHosts]]
Name = "media"
URL = "%[1]s/fh"
Username = "ops"
Password = "pw"
[[Runners]]
Name = "fleet"
URL = "%[1]s/run"
[[SMB]]
Name = "nas"
URL = "%[1]s/smb"
Username = "ops"
Password = "pw"
`, srv.URL)
	if err := os.WriteFile(filepath.Join(dir, "admin.toml"), []byte(adminToml), 0o600); err != nil {
		t.Fatal(err)
	}

	a := test.NewApp()
	defer a.Quit()
	w := test.NewWindow(nil)
	w.Resize(fyne.NewSize(1400, 860))
	tc := client.NewTieClient(client.TestingConfig())
	tb := newTieBrowser(a, w, tc, tiestore.New(tc))

	p, err := tb.loadPage(context.Background(), "app:admin", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if p.Writable {
		t.Error("a built-in app page is writable")
	}
	if err := tb.renderScene(tb.browser, p); err != nil {
		t.Fatal(err)
	}
	page := waitSceneInit(t, tb)
	tb.sceneMu.Lock()
	live := tb.sceneLive
	tb.sceneMu.Unlock()
	if live.Diagnostic != nil {
		t.Fatalf("the admin page did not compile: %v", live.Diagnostic)
	}

	deadline := time.Now().Add(10 * time.Second)
	var state map[string]any
	for time.Now().Before(deadline) {
		page.Flush()
		state, _ = page.State().(map[string]any)
		if state["loaded"] == true {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if state["loaded"] != true {
		t.Fatalf("no snapshot arrived; state = %v", state)
	}
	snap := state["snap"].(map[string]any)
	if svcs := snap["services"].([]any); len(svcs) != 4 {
		t.Fatalf("services = %v, want 4", svcs)
	}
	for _, s := range snap["services"].([]any) {
		if r := s.(map[string]any); r["ok"] != true {
			t.Errorf("service %v not ok: %v", r["name"], r["err"])
		}
	}
	label := func(id string) string {
		obj, ok := page.View().LiveObject(id)
		if !ok {
			t.Fatalf("no live %s", id)
		}
		if l, ok := obj.(*widget.Label); ok {
			return l.Text
		}
		return fmt.Sprintf("%v", obj)
	}
	if got := label("bar-status"); !strings.Contains(got, "updated") || !strings.Contains(got, "4 servers") {
		t.Errorf("bar status = %q", got)
	}
	if got := label("ov-fh-sub2"); !strings.Contains(got, "1 disk offline") {
		t.Errorf("filehost overview detail = %q, want the offline disk called out", got)
	}
	if got := label("smb-pend-sub"); !strings.Contains(got, "staged") {
		t.Errorf("smb pending card = %q", got)
	}

	// Closing the page stops the host's timer and background work.
	p.Dispose()
}

func TestLoadUnknownAppFails(t *testing.T) {
	if _, err := loadApp("app:nope"); err == nil {
		t.Error("an unknown app loaded")
	}
}

// TestAdminAppScreenshots renders every tab of app:admin against the fake
// servers into $TIE_ADMIN_SHOT/<tab>.png, for looking at the design. Skipped
// unless TIE_ADMIN_SHOT names a directory.
func TestAdminAppScreenshots(t *testing.T) {
	out := os.Getenv("TIE_ADMIN_SHOT")
	if out == "" {
		t.Skip("set TIE_ADMIN_SHOT=<dir> to render the admin app")
	}
	srv := fakeTie(t)
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	dir := filepath.Join(cfgHome, "tie")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "admin.toml"), []byte(fmt.Sprintf(`IgnoreTieConfig = true
[[TripleStores]]
Name = "main"
URL = "%[1]s/ts"
Username = "ops"
Password = "pw"
[[FileHosts]]
Name = "media"
URL = "%[1]s/fh"
Username = "ops"
Password = "pw"
[[FileHosts]]
Name = "offsite"
URL = "http://127.0.0.1:1"
[[Runners]]
Name = "fleet"
URL = "%[1]s/run"
[[SMB]]
Name = "nas"
URL = "%[1]s/smb"
Username = "ops"
Password = "pw"
`, srv.URL)), 0o600)

	a := test.NewApp()
	defer a.Quit()
	tiestyle.Apply(a)
	w := test.NewWindow(nil)
	w.Resize(fyne.NewSize(1400, 860))
	tc := client.NewTieClient(client.TestingConfig())
	tb := newTieBrowser(a, w, tc, tiestore.New(tc))
	w.SetContent(tb.window.GetContentContainer())
	p, err := tb.loadPage(context.Background(), "app:admin", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := tb.renderScene(tb.browser, p); err != nil {
		t.Fatal(err)
	}
	page := waitSceneInit(t, tb)
	for i := 0; i < 500; i++ {
		page.Flush()
		if st, _ := page.State().(map[string]any); st["loaded"] == true {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	page.Flush()
	obj, _ := page.View().LiveObject("tabs")
	tabs, _ := obj.(*container.AppTabs)
	names := []string{"overview", "filehosts", "triplestores", "runners", "smb"}
	for i, name := range names {
		if tabs != nil {
			tabs.SelectIndex(i)
		}
		w.Resize(fyne.NewSize(1400, 860))
		img := w.Canvas().Capture()
		f, err := os.Create(filepath.Join(out, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		png.Encode(f, img)
		f.Close()
	}
	p.Dispose()
}
