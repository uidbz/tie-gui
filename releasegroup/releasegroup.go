// Package releasegroup groups the several releases of one album (e.g. a FLAC
// rip and an MP3 rip, an original pressing and a remaster) under one stable
// subject, so players can offer a release picker instead of showing unrelated
// duplicate albums.
//
// The group is a first-class collection-like subject:
//
//	(G, tie-type,     release-group)
//	(G, album,        <title>)
//	(G, album-artist, <artist>)
//	(G, added-at,     <earliest release added-at>)
//	(G, member-count, <n>)
//	(G, thumbnail,    <cover hash>)      optional
//
// Each release points at it from both sides: a direct (R, release-group, G)
// relation for cheap reads, and a reverse-indexed (R, member-of, G) edge so
// listing the releases is one CollectionMembers query.
//
// The group key is the MusicBrainz release-group id when the library carries
// one, else a normalized (album-artist, album) pair. The group UID is derived
// deterministically from that key, so concurrent writers converge without a
// lookup index. The data is additive: existing releases without a group keep
// working and are grouped lazily the next time they are opened.
package releasegroup

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/uidbz/tie/client"
)

// Relations and the collection type this package writes. They are deliberately
// plain strings: tie's media vocabulary knows the generic collection contract
// (member-of, added-at, …), and these release-specific fields are additive.
const (
	TypeReleaseGroup = "release-group"

	RelReleaseGroup   = "release-group"
	RelReleaseFormat  = "release-format"
	RelReleaseType    = "release-type"
	RelReleaseDate    = "release-date"
	RelReleaseCountry = "release-country"
	RelReleaseStatus  = "release-status"
	RelReleaseEdition = "release-edition"

	RelMBReleaseID      = "musicbrainz-release-id"
	RelMBReleaseGroupID = "musicbrainz-release-group-id"
	RelMBArtistID       = "musicbrainz-artist-id"

	RelAudioFormat = "audio-format"
	RelBitrate     = "bitrate"
	RelBitrateMin  = "bitrate-min"
	RelBitrateMax  = "bitrate-max"
	RelTrackSize   = "track-size"
)

// Info describes a release's group and its MusicBrainz descriptors. Empty
// fields are simply not written (the album may not have been MB-matched).
type Info struct {
	GroupKey  string // stable key; derived from the MB release-group id or tags
	GroupName string // album title
	Artist    string

	MBReleaseID      string
	MBReleaseGroupID string
	MBArtistID       string

	Format  string // release medium, e.g. "CD", "2×Vinyl", "Digital Media"
	Type    string // "Album", "EP", "Compilation", ...
	Date    string // ISO release date
	Country string
	Status  string // "Official", ...
	Edition string // disambiguation, e.g. "2011 Remaster"
}

// Summary is the technical audio summary of one release.
type Summary struct {
	Format  string // "FLAC", "MP3", or "Mixed"
	AvgKbps int
	MinKbps int
	MaxKbps int
	Size    int64
}

// Normalize reduces a string to lowercase letters/digits with single spaces.
// It is deliberately small: enough to make "The Beatles" match "beatles" and
// "Abbey Road (Remastered)" stay distinct from "Abbey Road".
func Normalize(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	b.Grow(len(s))
	space := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
			continue
		}
		space = true
	}
	return b.String()
}

// Key builds the grouping key: the MusicBrainz release-group id when present,
// else normalized album artist + album title. Returns "" when there is nothing
// to group by.
func Key(mbReleaseGroupID, artist, album string) string {
	if id := strings.ToLower(strings.TrimSpace(mbReleaseGroupID)); id != "" {
		return "mb:" + id
	}
	album = Normalize(album)
	if album == "" {
		return ""
	}
	return "tag:" + Normalize(artist) + "\x00" + album
}

// UID returns the deterministic 64-hex subject key for a group key. Deriving
// it from the key is what makes Ensure idempotent without a reverse lookup.
func UID(key string) string {
	sum := sha256.Sum256([]byte("tie-release-group\x00" + key))
	return hex.EncodeToString(sum[:])
}

// Members returns the releases belonging to a group (one reverse member-of
// query). A missing group is not an error; the result is empty.
func Members(tc *client.TieClient, groupUID string) ([]client.Row, error) {
	if groupUID == "" {
		return nil, nil
	}
	return tc.CollectionMembers(groupUID)
}

// Ensure writes the group and the release's membership/descriptors. It is
// idempotent: when the release already points at this group and carries the
// same descriptors, it performs no write. A failed write is returned to the
// caller, which may safely fall back to in-memory grouping (a read-only
// collection still plays and lists).
func Ensure(tc *client.TieClient, releaseUID string, info Info) (string, error) {
	if releaseUID == "" || info.GroupKey == "" {
		return "", nil
	}
	groupUID := UID(info.GroupKey)

	row, err := tc.Get(releaseUID)
	if err != nil && !errors.Is(err, client.ErrNotFound) {
		return groupUID, err
	}

	// Nothing to do when the release is already grouped and has all the
	// descriptors we would write. This keeps album opens from causing a write
	// every time.
	if RowFirst(row, RelReleaseGroup) == groupUID &&
		client.RowHas(row, client.RelMemberOf, groupUID) &&
		descriptorsMatch(row, info) {
		return groupUID, nil
	}

	b := tc.NewBatch()
	b.Set(groupUID, string(client.RelType), []string{TypeReleaseGroup})
	if info.GroupName != "" {
		b.AddIfAbsent(groupUID, string(client.RelAlbum), []string{info.GroupName})
	}
	artist := info.Artist
	if artist != "" {
		b.AddIfAbsent(groupUID, string(client.RelAlbumArtist), []string{artist})
		b.AddIfAbsent(groupUID, string(client.RelArtist), []string{artist})
	}
	if added := RowFirst(row, string(client.RelAddedAt)); added != "" {
		b.AddIfAbsent(groupUID, string(client.RelAddedAt), []string{added})
	} else {
		b.AddIfAbsent(groupUID, string(client.RelAddedAt), []string{client.FormatMediaTime(time.Now())})
	}
	if thumb := RowFirst(row, string(client.RelThumbnail)); thumb != "" {
		b.AddIfAbsent(groupUID, string(client.RelThumbnail), []string{thumb})
	}

	b.Set(releaseUID, RelReleaseGroup, []string{groupUID})
	if !client.RowHas(row, client.RelMemberOf, groupUID) {
		b.Add(releaseUID, string(client.RelMemberOf), groupUID)
	}
	if old := RowFirst(row, RelReleaseGroup); old != "" && old != groupUID {
		b.Delete(releaseUID, string(client.RelMemberOf), old)
	}
	writeInfo(b, releaseUID, info)

	if _, err := tc.Batch(b); err != nil {
		return groupUID, err
	}
	if err := tc.Sync(); err != nil {
		return groupUID, err
	}

	// The count is display metadata; compute it once the membership edge is
	// visible. Failure here is harmless (the picker lists members anyway).
	if members, err := Members(tc, groupUID); err == nil {
		u := tc.NewBatch()
		u.Set(groupUID, string(client.RelMemberCount), []string{strconv.Itoa(len(members))})
		_, _ = tc.Batch(u)
	}
	return groupUID, nil
}

// descriptorsMatch reports whether the release row already holds every
// descriptor Ensure would write.
func descriptorsMatch(row client.Row, info Info) bool {
	checks := []struct {
		rel   string
		value string
	}{
		{RelMBReleaseID, info.MBReleaseID},
		{RelMBReleaseGroupID, info.MBReleaseGroupID},
		{RelMBArtistID, info.MBArtistID},
		{RelReleaseFormat, info.Format},
		{RelReleaseType, info.Type},
		{RelReleaseDate, info.Date},
		{RelReleaseCountry, info.Country},
		{RelReleaseStatus, info.Status},
		{RelReleaseEdition, info.Edition},
	}
	for _, c := range checks {
		if c.value != "" && RowFirst(row, c.rel) != c.value {
			return false
		}
	}
	return true
}

// writeInfo adds the non-empty descriptors to a batch.
func writeInfo(b interface {
	Set(string, string, []string)
}, releaseUID string, info Info) {
	set := func(rel, value string) {
		if value != "" {
			b.Set(releaseUID, rel, []string{value})
		}
	}
	set(RelMBReleaseID, info.MBReleaseID)
	set(RelMBReleaseGroupID, info.MBReleaseGroupID)
	set(RelMBArtistID, info.MBArtistID)
	set(RelReleaseFormat, info.Format)
	set(RelReleaseType, info.Type)
	set(RelReleaseDate, info.Date)
	set(RelReleaseCountry, info.Country)
	set(RelReleaseStatus, info.Status)
	set(RelReleaseEdition, info.Edition)
}

// RowFirst is a tiny local alias so this package does not need to repeat the
// client import qualifier in every helper.
func RowFirst(row client.Row, rel string) string {
	return client.RowFirst(row, client.Relation(rel))
}

// RecordSummary stores a release's technical summary on its subject when it
// carries none yet. It is best effort: a read-only store still plays.
func RecordSummary(tc *client.TieClient, releaseUID string, s Summary) error {
	if releaseUID == "" || s.Format == "" {
		return nil
	}
	row, err := tc.Get(releaseUID)
	if err != nil && !errors.Is(err, client.ErrNotFound) {
		return err
	}
	if RowFirst(row, RelAudioFormat) != "" {
		return nil // already summarized; do not churn the store
	}
	b := tc.NewBatch()
	b.Set(releaseUID, RelAudioFormat, []string{s.Format})
	if s.AvgKbps > 0 {
		b.Set(releaseUID, RelBitrate, []string{strconv.Itoa(s.AvgKbps)})
	}
	if s.MinKbps > 0 {
		b.Set(releaseUID, RelBitrateMin, []string{strconv.Itoa(s.MinKbps)})
	}
	if s.MaxKbps > 0 {
		b.Set(releaseUID, RelBitrateMax, []string{strconv.Itoa(s.MaxKbps)})
	}
	if s.Size > 0 {
		b.Set(releaseUID, RelTrackSize, []string{strconv.FormatInt(s.Size, 10)})
	}
	_, err = tc.Batch(b)
	return err
}
