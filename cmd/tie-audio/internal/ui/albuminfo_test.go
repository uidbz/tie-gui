package ui

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/data"
)

func TestAlbumTechLine(t *testing.T) {
	tracks := []data.Track{
		{Hash: "a", MediaType: "audio/flac", Size: 30_000_000, Duration: 300},
		{Hash: "b", MediaType: "audio/flac", Size: 30_000_000, Duration: 300},
	}
	line := albumTechLine(data.Album{}, tracks)
	for _, want := range []string{"FLAC", "~800 kbps", "2 tracks", "10:00"} {
		if !strings.Contains(line, want) {
			t.Errorf("tech line %q missing %q", line, want)
		}
	}
}

func TestAlbumTechLinePrefersStoredSummary(t *testing.T) {
	a := data.Album{
		AudioFormat: "MP3",
		BitrateKbps: 320,
		TrackCount:  12,
		Duration:    2400,
		TotalSize:   96_000_000,
	}
	line := albumTechLine(a, []data.Track{{Hash: "x", MediaType: "audio/flac", Duration: 60}})
	for _, want := range []string{"MP3", "~320 kbps", "12 tracks", "40:00"} {
		if !strings.Contains(line, want) {
			t.Errorf("tech line %q missing %q", line, want)
		}
	}
}

func TestReleaseOptionLabel(t *testing.T) {
	got := releaseOptionLabel(data.Album{
		UID: "u", Title: "Album", Year: "1997", ReleaseFormat: "CD",
		AudioFormat: "FLAC", BitrateKbps: 900, TrackCount: 14,
	})
	for _, want := range []string{"1997", "CD", "FLAC", "~900 kbps", "14 tracks"} {
		if !strings.Contains(got, want) {
			t.Errorf("release label %q missing %q", got, want)
		}
	}
}

func TestBuildAlbumHeaderShowsInfoAndTags(t *testing.T) {
	newTestApp(t)
	page := &browsePage{}
	a := data.Album{
		UID: "rel-a", Kind: data.AlbumDir, Title: "Bridges", Artist: "Cult", Year: "2001",
		AudioFormat: "FLAC", BitrateKbps: 912, TrackCount: 2, Duration: 600,
		Tags: []string{"favorite", "jazz"}, Genres: []string{"Jazz"},
	}
	view := data.AlbumView{
		Album: a,
		Tracks: []data.Track{
			{Hash: "a", Title: "One", MediaType: "audio/flac", Size: 30_000_000, Duration: 300},
			{Hash: "b", Title: "Two", MediaType: "audio/flac", Size: 30_000_000, Duration: 300},
		},
		Releases: []data.Album{a},
	}
	obj := page.buildAlbumHeader(view, nil)
	if obj == nil {
		t.Fatal("no header built")
	}
	w := test.NewWindow(obj)
	w.Resize(fyne.NewSize(900, 600))
	w.Canvas().Refresh(obj)
	w.Close()
	if page.albumPlaying == nil {
		t.Error("now-playing chip not registered")
	}
	if page.releaseSelect != nil {
		t.Error("single-release album got a release picker")
	}
}

func TestBuildReleasePickerSelectsCurrentRelease(t *testing.T) {
	newTestApp(t)
	a := data.Album{UID: "rel-a", Title: "Album", Year: "1997", AudioFormat: "FLAC", BitrateKbps: 900, TrackCount: 14}
	b := data.Album{UID: "rel-b", Title: "Album", Year: "2011", AudioFormat: "MP3", BitrateKbps: 320, TrackCount: 14}
	page := &browsePage{}
	obj := page.buildReleasePicker(data.AlbumView{Album: a, Releases: []data.Album{a, b}})
	if obj == nil || page.releaseSelect == nil {
		t.Fatal("no release picker built for a two-release album")
	}
	if got := len(page.releaseSelect.Options); got != 2 {
		t.Errorf("options = %d, want 2", got)
	}
	if page.releaseSelect.Selected == "" || page.releaseByLabel[page.releaseSelect.Selected].UID != "rel-a" {
		t.Errorf("selected = %q, want the opened release", page.releaseSelect.Selected)
	}
}

func TestReleaseDescriptor(t *testing.T) {
	got := releaseDescriptor(data.Album{
		ReleaseFormat: "2×CD", ReleaseType: "Album", ReleaseDate: "1997-05-21",
		ReleaseCountry: "GB", ReleaseStatus: "Official",
	})
	want := "2×CD · Album · 1997-05-21 · GB · Official"
	if got != want {
		t.Errorf("releaseDescriptor = %q, want %q", got, want)
	}
}
