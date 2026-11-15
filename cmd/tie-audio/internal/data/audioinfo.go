package data

import (
	"math"
	"path"
	"sort"
	"strings"
)

// Format returns the display name of a track's audio format (FLAC, MP3, …),
// derived from tie's media-type and falling back to the filename extension.
func (t Track) Format() string {
	mt := strings.ToLower(strings.TrimSpace(t.MediaType))
	switch mt {
	case "audio/flac", "audio/x-flac":
		return "FLAC"
	case "audio/mpeg", "audio/mp3":
		return "MP3"
	case "audio/opus":
		return "Opus"
	case "audio/ogg":
		if strings.EqualFold(path.Ext(t.Filename), ".opus") {
			return "Opus"
		}
		return "OGG"
	case "audio/wav", "audio/x-wav", "audio/wave":
		return "WAV"
	case "audio/mp4", "audio/x-m4a", "audio/aac":
		if strings.EqualFold(path.Ext(t.Filename), ".m4a") || strings.EqualFold(path.Ext(t.Filename), ".alac") {
			return "M4A"
		}
		return "AAC"
	case "audio/x-ape", "audio/ape":
		return "APE"
	case "audio/webm":
		return "WebM"
	}
	switch strings.ToLower(path.Ext(t.Filename)) {
	case ".flac":
		return "FLAC"
	case ".mp3":
		return "MP3"
	case ".opus":
		return "Opus"
	case ".ogg", ".oga":
		return "OGG"
	case ".wav":
		return "WAV"
	case ".m4a", ".alac":
		return "M4A"
	case ".aac":
		return "AAC"
	case ".ape":
		return "APE"
	case ".wv":
		return "WavPack"
	case ".dsf":
		return "DSF"
	case ".aif", ".aiff":
		return "AIFF"
	}
	if rest, ok := strings.CutPrefix(mt, "audio/"); ok && rest != "" {
		return strings.ToUpper(rest)
	}
	return ""
}

// BitrateKbps returns the average bitrate in kbit/s, derived from the blob
// size and the playing time. It is an average (VBR and FLAC show their mean
// data rate), and returns 0 when either value is unknown. Cue segments share
// one image blob and report 0 rather than a misleading per-segment value.
func (t Track) BitrateKbps() int {
	if t.Cue != nil || t.Size <= 0 || t.Duration <= 0 {
		return 0
	}
	return int(math.Round(float64(t.Size) * 8 / t.Duration / 1000))
}

// TechSummary is one album's technical summary.
type TechSummary struct {
	Format  string // single format, "Mixed", or "" when unknown
	Formats []string
	AvgKbps int
	MinKbps int
	MaxKbps int
	Size    int64
}

// AlbumTech summarizes a release's tracks. Bitrate statistics ignore cue
// segments (their duration is a slice of a shared image) and tracks whose
// duration is unknown; the size counts each content blob once.
func AlbumTech(tracks []Track) TechSummary {
	var s TechSummary
	counts := map[string]int{}
	seen := map[string]bool{}
	var totalBytes int64
	var totalSeconds float64
	for _, t := range tracks {
		if f := t.Format(); f != "" {
			counts[f]++
		}
		if t.Hash != "" && !seen[t.Hash] {
			seen[t.Hash] = true
			s.Size += t.Size
		}
		if t.Cue != nil || t.Size <= 0 || t.Duration <= 0 {
			continue
		}
		br := t.BitrateKbps()
		if br <= 0 {
			continue
		}
		if s.MinKbps == 0 || br < s.MinKbps {
			s.MinKbps = br
		}
		if br > s.MaxKbps {
			s.MaxKbps = br
		}
		totalBytes += t.Size
		totalSeconds += t.Duration
	}
	for f := range counts {
		s.Formats = append(s.Formats, f)
	}
	sort.Strings(s.Formats)
	switch len(s.Formats) {
	case 0:
	case 1:
		s.Format = s.Formats[0]
	default:
		s.Format = "Mixed"
	}
	if totalBytes > 0 && totalSeconds > 0 {
		s.AvgKbps = int(math.Round(float64(totalBytes) * 8 / totalSeconds / 1000))
	}
	return s
}

// Apply fills the album's empty technical fields from the summary, leaving
// stored values (which may be more precise) untouched.
func (a *Album) ApplyTech(s TechSummary) {
	if a.AudioFormat == "" {
		a.AudioFormat = s.Format
	}
	if a.BitrateKbps == 0 {
		a.BitrateKbps = s.AvgKbps
	}
	if a.BitrateMin == 0 {
		a.BitrateMin = s.MinKbps
	}
	if a.BitrateMax == 0 {
		a.BitrateMax = s.MaxKbps
	}
	if a.TotalSize == 0 {
		a.TotalSize = s.Size
	}
}
