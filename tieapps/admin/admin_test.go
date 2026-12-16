package admin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/uidbz/tie-gui/tieapps"
	"github.com/uidbz/tie/client"
)

func TestTargetsMergeTieConfigAndAdminToml(t *testing.T) {
	t.Setenv("TIE_RUNNER", "runner.example")
	tie := client.Config{
		TripleStoreURL: "http://ts:1161/", Username: "u", Password: "p",
		FileHosts: map[string]client.FileHost{
			"default": {URL: "http://fh:1162", Username: "writer"},
			"backup":  {URL: "http://bk:1162"},
		},
		Collections: map[string]client.CollectionEntry{
			"Remote": {TripleStoreURL: "http://other:1161"},
			"Local":  {}, // same triplestore: not a second target
		},
	}
	adm := Config{FileHosts: []Target{{URL: "http://fh:1162", Username: "ops", Password: "secret"}}}
	got := Targets(tie, adm)
	want := []struct{ kind, name, url, user string }{
		{KindTripleStore, "Remote", "http://other:1161", "u"},
		{KindTripleStore, "triplestore", "http://ts:1161", "u"},
		{KindFileHost, "backup", "http://bk:1162", ""},
		{KindFileHost, "default", "http://fh:1162", "ops"}, // admin.toml's account wins, the name is kept
		{KindRunner, "runner", "https://runner.example", ""},
	}
	if len(got) != len(want) {
		t.Fatalf("targets = %+v", got)
	}
	for i, w := range want {
		g := got[i]
		if g.Kind != w.kind || g.Name != w.name || g.URL != w.url || g.Username != w.user {
			t.Errorf("target %d = %+v, want %+v", i, g, w)
		}
	}
	if n := len(Targets(tie, Config{IgnoreTieConfig: true, Runners: []Target{{URL: "http://r"}}})); n != 1 {
		t.Errorf("IgnoreTieConfig kept tie-config targets: %d", n)
	}
}

func TestLoadConfig(t *testing.T) {
	dir := t.TempDir()
	if c, err := LoadConfig(dir); err != nil || c.RefreshSeconds != 0 {
		t.Fatalf("missing admin.toml = %+v, %v; want an empty config", c, err)
	}
	os.WriteFile(filepath.Join(dir, ConfigFile), []byte("RefreshSeconds = 5\n[[SMB]]\nURL = \"http://nas:1163\"\n"), 0o600)
	c, err := LoadConfig(dir)
	if err != nil || c.RefreshSeconds != 5 || len(c.SMB) != 1 {
		t.Fatalf("admin.toml = %+v, %v", c, err)
	}
	os.WriteFile(filepath.Join(dir, ConfigFile), []byte("RefreshSeconds = \n"), 0o600)
	if _, err := LoadConfig(dir); err == nil {
		t.Error("a broken admin.toml loaded without an error")
	}
}

func TestFormatters(t *testing.T) {
	for in, want := range map[int64]string{0: "0 B", 1023: "1023 B", 1536: "1.5 KiB", 5 << 30: "5.0 GiB", 300 << 20: "300 MiB"} {
		if got := fmtBytes(in); got != want {
			t.Errorf("fmtBytes(%d) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[int64]string{0: "-", 42: "42s", 125: "2m 5s", 7260: "2h 1m", 90000: "1d 1h"} {
		if got := fmtDur(in); got != want {
			t.Errorf("fmtDur(%d) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[int64]string{0: "0", 999: "999", 1000: "1,000", 1234567: "1,234,567", -4321: "-4,321"} {
		if got := fmtNum(in); got != want {
			t.Errorf("fmtNum(%d) = %q, want %q", in, got, want)
		}
	}
	if got := fmtAgo(time.Now().Add(-90*time.Second).Unix(), time.Now()); got != "1m 30s ago" {
		t.Errorf("fmtAgo = %q", got)
	}
	if got := shortErr(errors.New(`Get "http://x": dial tcp: connection refused`)); got != "connection refused" {
		t.Errorf("shortErr = %q", got)
	}
}

// TestUnreachableAndUnprivilegedTargets: a server that refuses the admin
// account still shows as up through /-/version, with a note; a dead one is
// down with a short reason.
func TestUnreachableAndUnprivilegedTargets(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/-/admin/stats":
			http.Error(w, "no", http.StatusForbidden)
		case "/-/version":
			w.Write([]byte(`{"build": {"version": "v1"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	ev := collect(context.Background(), []Target{
		{Name: "limited", Kind: KindFileHost, URL: srv.URL},
		{Name: "dead", Kind: KindTripleStore, URL: "http://127.0.0.1:1"},
	}, time.Now())
	byName := map[string]map[string]any{}
	for _, s := range ev["services"].([]any) {
		r := s.(map[string]any)
		byName[r["name"].(string)] = r
	}
	if l := byName["limited"]; l["ok"] != true || l["version"] != "v1" || l["note"] == "" {
		t.Errorf("limited = %v", l)
	}
	if d := byName["dead"]; d["ok"] != false || d["err"] != "connection refused" {
		t.Errorf("dead = %v", d)
	}
	o := ev["overview"].(map[string]any)
	if o["down"] != int64(1) || o["services"] != int64(2) {
		t.Errorf("overview = %v", o)
	}
}

func TestRegistered(t *testing.T) {
	app, ok := tieapps.Get("app:admin")
	if !ok || len(app.Doc) == 0 || len(app.Script) == 0 || app.NewHost == nil {
		t.Fatalf("admin app = %+v, %v", app.Name, ok)
	}
}
