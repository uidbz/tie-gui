package data

import "testing"

func TestTrackFormatAndBitrate(t *testing.T) {
	cases := []struct {
		track   Track
		format  string
		bitrate int
	}{
		{Track{MediaType: "audio/flac", Size: 30_000_000, Duration: 300}, "FLAC", 800},
		{Track{MediaType: "audio/mpeg", Size: 7_200_000, Duration: 180}, "MP3", 320},
		{Track{MediaType: "audio/ogg", Filename: "x.opus"}, "Opus", 0},
		{Track{Filename: "x.m4a"}, "M4A", 0},
		{Track{MediaType: "audio/x-flac"}, "FLAC", 0},
		{Track{MediaType: "audio/mpeg", Size: 1_000, Duration: 0}, "MP3", 0},
	}
	for _, c := range cases {
		if got := c.track.Format(); got != c.format {
			t.Errorf("%+v: Format = %q, want %q", c.track, got, c.format)
		}
		if got := c.track.BitrateKbps(); got != c.bitrate {
			t.Errorf("%+v: BitrateKbps = %d, want %d", c.track, got, c.bitrate)
		}
	}
}

func TestAlbumTechMixedFormats(t *testing.T) {
	tracks := []Track{
		{Hash: "a", MediaType: "audio/flac", Size: 30_000_000, Duration: 300},
		{Hash: "b", MediaType: "audio/mpeg", Size: 7_200_000, Duration: 180},
		{Hash: "c", MediaType: "audio/mpeg", Size: 7_200_000, Duration: 180},
	}
	tech := AlbumTech(tracks)
	if tech.Format != "Mixed" {
		t.Errorf("Format = %q, want Mixed", tech.Format)
	}
	if tech.MinKbps != 320 || tech.MaxKbps != 800 {
		t.Errorf("bitrate range = %d–%d, want 320–800", tech.MinKbps, tech.MaxKbps)
	}
	if tech.Size != 44_400_000 {
		t.Errorf("Size = %d, want 44.4 MB", tech.Size)
	}
	if tech.AvgKbps == 0 {
		t.Error("AvgKbps = 0, want the weighted average")
	}
}

func TestAlbumTechCueSegmentsDoNotInflateSize(t *testing.T) {
	seg := &CueSegment{Start: 0, End: 60}
	tracks := []Track{
		{Hash: "image", MediaType: "audio/flac", Size: 10_000, Duration: 60, Cue: seg},
		{Hash: "image", MediaType: "audio/flac", Size: 10_000, Duration: 60, Cue: seg},
	}
	tech := AlbumTech(tracks)
	if tech.Size != 10_000 {
		t.Errorf("Size = %d, want one blob (10000)", tech.Size)
	}
	if tech.AvgKbps != 0 {
		t.Errorf("AvgKbps = %d, want 0 for cue segments", tech.AvgKbps)
	}
}

func TestApplyTechFillsOnlyMissing(t *testing.T) {
	a := Album{AudioFormat: "FLAC", BitrateKbps: 900}
	a.ApplyTech(TechSummary{Format: "Mixed", AvgKbps: 500, MinKbps: 320, MaxKbps: 900, Size: 42})
	if a.AudioFormat != "FLAC" || a.BitrateKbps != 900 {
		t.Errorf("stored values overwritten: %+v", a)
	}
	if a.BitrateMin != 320 || a.BitrateMax != 900 || a.TotalSize != 42 {
		t.Errorf("missing fields not filled: %+v", a)
	}
}
