package admin

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/uidbz/tie/client"
)

// ConfigFile is the admin app's settings file, beside the tie config.
const ConfigFile = "admin.toml"

// Kinds of tie service the admin app knows.
const (
	KindFileHost    = "filehost"
	KindTripleStore = "triplestore"
	KindRunner      = "runner"
	KindSMB         = "smb"
)

// Target is one server to watch.
type Target struct {
	Name     string
	URL      string
	Username string
	Password string
	// Insecure skips TLS certificate verification.
	Insecure bool
	// Kind is set by the loader from the section the target came from.
	Kind string `toml:"-"`
}

// Config is admin.toml. Every section is optional: by default the targets are
// the triplestore and filehosts of the user's tie config. A section entry
// whose URL matches a target from the tie config replaces it — the way to
// give the admin app an account with the admin role for a server the tie
// config reaches with an ordinary one.
//
//	RefreshSeconds = 15
//
//	[[FileHosts]]
//	Name = "media"
//	URL = "https://<filehost>:1162"
//	Username = "ops"
//	Password = "..."
//
//	[[Runners]]
//	Name = "runner"
//	URL = "https://<runner>"
//
//	[[SMB]]
//	Name = "nas"
//	URL = "http://127.0.0.1:1163"   # tie-smb StatusListen
//	Username = "ops"
//	Password = "..."
type Config struct {
	// RefreshSeconds is the default auto-refresh interval (0 = 15s).
	RefreshSeconds int
	// IgnoreTieConfig stops deriving targets from the tie config.
	IgnoreTieConfig bool
	TripleStores    []Target
	FileHosts       []Target
	Runners         []Target
	SMB             []Target
}

// LoadConfig reads dir/admin.toml. A missing file is an empty config.
func LoadConfig(dir string) (Config, error) {
	var c Config
	data, err := os.ReadFile(filepath.Join(dir, ConfigFile))
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	return c, toml.Unmarshal(data, &c)
}

// Targets merges the tie config's servers with admin.toml's, ordered by kind
// then name. TIE_RUNNER names a runner when admin.toml lists none.
func Targets(tie client.Config, adm Config) []Target {
	var out []Target
	add := func(kind string, t Target) {
		t.Kind = kind
		t.URL = strings.TrimRight(strings.TrimSpace(t.URL), "/")
		if t.URL == "" {
			return
		}
		for i, o := range out {
			if o.Kind == kind && o.URL == t.URL {
				if t.Name == "" {
					t.Name = o.Name
				}
				out[i] = t // a later (admin.toml) entry wins
				return
			}
		}
		if t.Name == "" {
			t.Name = kind
		}
		out = append(out, t)
	}
	if !adm.IgnoreTieConfig {
		if tie.TripleStoreFile == "" {
			add(KindTripleStore, Target{Name: "triplestore", URL: tie.TripleStoreURL,
				Username: tie.Username, Password: tie.Password, Insecure: tie.WebserviceInsecure})
		}
		names := make([]string, 0, len(tie.Collections))
		for n := range tie.Collections {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			e := tie.Collections[n]
			if e.TripleStoreURL == "" {
				continue
			}
			user, pass := e.Username, e.Password
			if user == "" {
				user, pass = tie.Username, tie.Password
			}
			add(KindTripleStore, Target{Name: n, URL: e.TripleStoreURL, Username: user, Password: pass,
				Insecure: e.Insecure || tie.WebserviceInsecure})
		}
		hosts := make([]string, 0, len(tie.FileHosts))
		for n := range tie.FileHosts {
			hosts = append(hosts, n)
		}
		sort.Strings(hosts)
		for _, n := range hosts {
			h := tie.FileHosts[n]
			add(KindFileHost, Target{Name: n, URL: h.URL, Username: h.Username, Password: h.Password, Insecure: h.Insecure})
		}
	}
	for _, t := range adm.TripleStores {
		add(KindTripleStore, t)
	}
	for _, t := range adm.FileHosts {
		add(KindFileHost, t)
	}
	runners := adm.Runners
	if len(runners) == 0 {
		if r := strings.TrimSpace(os.Getenv("TIE_RUNNER")); r != "" {
			if !strings.Contains(r, "://") {
				r = "https://" + r
			}
			runners = []Target{{Name: "runner", URL: r}}
		}
	}
	for _, t := range runners {
		add(KindRunner, t)
	}
	for _, t := range adm.SMB {
		add(KindSMB, t)
	}
	order := map[string]int{KindTripleStore: 0, KindFileHost: 1, KindRunner: 2, KindSMB: 3}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return order[out[i].Kind] < order[out[j].Kind]
		}
		return out[i].Name < out[j].Name
	})
	return out
}
