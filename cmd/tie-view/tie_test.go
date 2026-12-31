package main

import (
	"net/url"
	"testing"

	"github.com/uidbz/tie/client"

	"github.com/uidbz/tie-gui/gallery"
)

func tieRow(types []string, mediaType string) client.Row {
	attrs := map[string][]string{}
	if types != nil {
		attrs["tie-type"] = types
	}
	if mediaType != "" {
		attrs["media-type"] = []string{mediaType}
	}
	return client.Row{Attributes: attrs}
}

// TestClassifyTieRow: the gallery shows image files and browsable image
// directories only. Multi-valued tie-types and the media-type fallback must
// be handled (files imported by older tie versions carry tie-type
// unknown-file with a reliable media-type).
func TestClassifyTieRow(t *testing.T) {
	cases := []struct {
		name string
		row  client.Row
		want tieRowKind
	}{
		{"tagged image dir", tieRow([]string{"directory", "image-dir"}, ""), tieRowDir},
		{"image file", tieRow([]string{"file", "image-file"}, "image/jpeg"), tieRowFile},
		{"image by media type", tieRow([]string{"unknown-file"}, "image/jpeg"), tieRowFile},
		{"image by media type, no tie-type", tieRow(nil, "image/png"), tieRowFile},
		{"extensionless tiff raw", client.Row{Attributes: map[string][]string{
			"tie-type":   {"file", "image-file"},
			"media-type": {"image/tiff"},
			"filename":   {"DSC01281"},
		}}, tieRowSkip},
		{"audio file", tieRow([]string{"file", "audio-file"}, "audio/x-flac"), tieRowSkip},
		{"audio by media type", tieRow(nil, "audio/x-flac"), tieRowSkip},
		{"plain directory", tieRow([]string{"directory"}, ""), tieRowSkip},
		{"audio dir", tieRow([]string{"directory", "audio-dir"}, ""), tieRowSkip},
		{"empty", tieRow(nil, ""), tieRowSkip},
	}
	for _, c := range cases {
		if got := classifyTieRow(c.row); got != c.want {
			t.Errorf("%s: classifyTieRow = %v, want %v", c.name, got, c.want)
		}
	}
}

// TestFolderIcon: the icon must be a decodable PNG of the requested size.
func TestFolderIcon(t *testing.T) {
	img, format, err := gallery.Decode(folderIcon(128))
	if err != nil {
		t.Fatal("folder icon does not decode:", err)
	}
	if format != "png" {
		t.Errorf("format = %q, want png", format)
	}
	if b := img.Bounds(); b.Max.X != 128 || b.Max.Y != 128 {
		t.Errorf("bounds = %v, want 128x128", b)
	}
}

// A filehost that requires credentials must hand libmpv a URL it can
// authenticate with. openTieVideo only falls back to downloading the blob when
// StreamURL is empty, so a 401 URL is worse than no URL: the video window opens
// and never plays.
func TestTieReaderStreamURLCarriesCredentials(t *testing.T) {
	tests := []struct {
		name     string
		host     client.FileHost
		wantUser string
		wantPass string
	}{
		{
			"credentials folded into the userinfo",
			client.FileHost{URL: "http://fh:1162", Username: "tie", Password: "s3cret"},
			"tie", "s3cret",
		},
		{
			"an open host stays plain: no userinfo at all",
			client.FileHost{URL: "http://fh:1162"},
			"", "",
		},
		{
			"userinfo already in the URL is not doubled",
			client.FileHost{URL: "http://already@fh:1162", Username: "tie", Password: "s3cret"},
			"already", "",
		},
		{
			"a generated password with reserved characters survives the round trip",
			client.FileHost{URL: "http://fh:1162", Username: "tie", Password: "p@ss:w/rd#x"},
			"tie", "p@ss:w/rd#x",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := &tieReader{host: tt.host, hash: "abc123"}
			got := r.StreamURL()
			u, err := url.Parse(got)
			if err != nil {
				t.Fatalf("StreamURL = %q does not parse: %v", got, err)
			}
			if u.Host != "fh:1162" || u.Path != "/abc123" {
				t.Errorf("StreamURL = %q, want host fh:1162 and path /abc123", got)
			}
			if tt.wantUser == "" {
				if u.User != nil {
					t.Errorf("StreamURL = %q carries userinfo %q, want none", got, u.User)
				}
				return
			}
			if u.User == nil || u.User.Username() != tt.wantUser {
				t.Fatalf("StreamURL = %q, want user %q", got, tt.wantUser)
			}
			if pass, _ := u.User.Password(); pass != tt.wantPass {
				t.Errorf("StreamURL = %q, password = %q, want %q", got, pass, tt.wantPass)
			}
		})
	}
}
