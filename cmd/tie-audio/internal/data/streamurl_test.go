package data

import (
	"net/url"
	"testing"

	"github.com/uidbz/tie/client"
)

// A filehost that requires credentials must hand pwplay a URL it can
// authenticate with. pwplay fetches with a bare http.Get, and Go's http client
// applies URL userinfo as HTTP Basic Auth, so the userinfo is the only channel
// a plain fetch has. Without it a filehost running AnonymousAccess = "none"
// answers 401 to every play — the library browses and the queue fills, and
// nothing sounds.
func TestStreamURLCarriesFilehostCredentials(t *testing.T) {
	tests := []struct {
		name     string
		host     client.FileHost
		wantUser string
		wantPass string
		wantPath string
	}{
		{
			"credentials folded into the userinfo",
			client.FileHost{URL: "http://storage:1162", Username: "tie", Password: "s3cret"},
			"tie", "s3cret", "/abc123",
		},
		{
			"an open host stays plain: no userinfo at all",
			client.FileHost{URL: "http://storage:1162"},
			"", "", "/abc123",
		},
		{
			"userinfo already in the URL is not doubled",
			client.FileHost{URL: "http://already@storage:1162", Username: "tie", Password: "s3cret"},
			"already", "", "/abc123",
		},
		{
			"a generated password with reserved characters survives the round trip",
			client.FileHost{URL: "http://storage:1162", Username: "tie", Password: "p@ss:w/rd#x"},
			"tie", "p@ss:w/rd#x", "/abc123",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := client.DefaultConfig()
			cfg.DefaultFileHosts = []string{"default"}
			cfg.FileHosts = map[string]client.FileHost{"default": tt.host}
			s := &Session{Tie: client.NewTieClient(cfg)}

			got := s.StreamURL("abc123")
			u, err := url.Parse(got)
			if err != nil {
				t.Fatalf("StreamURL = %q does not parse: %v", got, err)
			}
			if u.Host != "storage:1162" {
				t.Errorf("StreamURL = %q, host = %q, want storage:1162", got, u.Host)
			}
			if u.Path != tt.wantPath {
				t.Errorf("StreamURL = %q, path = %q, want %q", got, u.Path, tt.wantPath)
			}
			if tt.wantUser == "" {
				if u.User != nil {
					t.Errorf("StreamURL = %q carries userinfo %q, want none", got, u.User)
				}
				return
			}
			if u.User == nil {
				t.Fatalf("StreamURL = %q carries no userinfo, want %q", got, tt.wantUser)
			}
			if u.User.Username() != tt.wantUser {
				t.Errorf("StreamURL = %q, user = %q, want %q", got, u.User.Username(), tt.wantUser)
			}
			// Password() reports (password, hasPassword); a URL with a bare
			// username has no password at all, so only the value is asserted.
			pass, _ := u.User.Password()
			if pass != tt.wantPass {
				t.Errorf("StreamURL = %q, password = %q, want %q", got, pass, tt.wantPass)
			}
		})
	}
}

// TrackKeyFromURL maps a recorded play back to a queue key. It parses the URL
// and takes path.Base(u.Path), so userinfo must not leak into the key — this
// pins that, because the play log now records URLs that carry credentials.
func TestTrackKeyFromURLIgnoresUserinfo(t *testing.T) {
	raw := "http://tie:s3cret@storage:1162/abc123"
	if got := TrackKeyFromURL(raw); got != "abc123" {
		t.Errorf("TrackKeyFromURL(%q) = %q, want abc123", raw, got)
	}
}

func TestStreamURLWithoutAHost(t *testing.T) {
	cfg := client.DefaultConfig()
	cfg.DefaultFileHosts = nil
	cfg.FileHosts = map[string]client.FileHost{}
	s := &Session{Tie: client.NewTieClient(cfg)}
	if got := s.StreamURL("abc123"); got != "" {
		t.Errorf("StreamURL = %q, want an empty string when no host is configured", got)
	}
}
