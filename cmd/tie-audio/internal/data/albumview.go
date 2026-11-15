package data

import (
	"errors"
	"sort"
	"strconv"
	"strings"

	"github.com/uidbz/tie/client"

	"github.com/uidbz/tie-gui/releasegroup"
)

// AlbumView is everything the album page renders: the selected release's
// metadata and tracks, and the releases of its group (one entry when the album
// has no group, so the UI can always treat it as a list).
type AlbumView struct {
	Album     Album
	Tracks    []Track
	Releases  []Album
	GroupUID  string
	Synthetic bool
}

// LoadAlbum resolves an album (or a specific release of its group) for the
// album page. It reads the release row fresh — a tile constructed from a Files
// listing carries no tags — groups sibling releases, lazily records the group
// and technical summary when the store allows writes, and loads the selected
// release's tracks. A read-only store or a store without a release-group
// reverse index still works: grouping falls back to the session's album
// listing and the technical fields are computed from the tracks.
func (s *Session) LoadAlbum(a Album, releaseUID string) (AlbumView, error) {
	view := AlbumView{Album: a}
	if a.UID == "" || strings.HasPrefix(a.UID, "search:") {
		view.Synthetic = strings.HasPrefix(a.UID, "search:")
		view.Releases = []Album{a}
		return view, errors.New("no album to load")
	}
	if a.Kind == AlbumPlaylist || a.Kind == AlbumTrack {
		tracks, err := s.AlbumTracks(a)
		view.Tracks = tracks
		view.Album = a
		view.Releases = []Album{a}
		if err == nil {
			s.applySummary(&view)
		}
		return view, err
	}

	row, err := s.Tie.Get(a.UID)
	if err != nil && !errors.Is(err, client.ErrNotFound) {
		return view, err
	}
	resolved := mergeAlbum(a, row)

	key := releaseKey(row, resolved)
	groupUID := resolved.ReleaseGroupUID
	if groupUID == "" && key != "" {
		groupUID = releasegroup.UID(key)
	}

	if groupUID != "" {
		info := releaseInfo(resolved, row, key)
		// Best effort: a read-only collection must still open and list.
		_, _ = releasegroup.Ensure(s.Tie, resolved.UID, info)
		view.GroupUID = groupUID

		if rows, err := releasegroup.Members(s.Tie, groupUID); err == nil {
			for _, r := range rows {
				if rel, ok := classifyAlbum(r); ok && (rel.Kind == AlbumDir || rel.Kind == AlbumArchive) && rel.UID != "" {
					view.Releases = append(view.Releases, rel)
				}
			}
		}
	}

	// Groups written by an older client, or a triplestore without the
	// reverse member-of index, may list no members. Fall back to the album
	// listing so the picker still works.
	haveCurrent := false
	for _, rel := range view.Releases {
		if rel.UID == resolved.UID {
			haveCurrent = true
			break
		}
	}
	if !haveCurrent {
		view.Releases = append(view.Releases, resolved)
	}
	if len(view.Releases) == 1 && key != "" {
		if all, err := s.libraryAlbums(); err == nil {
			view.Releases = view.Releases[:0]
			for _, rel := range all {
				if rel.UID == resolved.UID || albumKey(rel) == key {
					view.Releases = append(view.Releases, rel)
				}
			}
			if !containsAlbum(view.Releases, resolved.UID) {
				view.Releases = append(view.Releases, resolved)
			}
		}
	}
	view.Releases = dedupeReleases(view.Releases)
	// Fill the picker labels of the other releases too, so FLAC/MP3 editions
	// are distinguishable before either has been opened. Directory releases
	// cost one member query each; archive releases are left as-is (probing
	// them would download the archive).
	for i := range view.Releases {
		s.fillReleaseTech(&view.Releases[i])
	}
	sortReleases(view.Releases)

	chosen := resolved
	if releaseUID != "" {
		if rel, ok := findRelease(view.Releases, releaseUID); ok {
			chosen = rel
		}
	} else if rel, ok := findRelease(view.Releases, resolved.UID); ok {
		chosen = rel
	} else if len(view.Releases) > 0 {
		chosen = view.Releases[0]
	}
	if chosen.ReleaseGroupUID == "" {
		chosen.ReleaseGroupUID = groupUID
	}
	view.Album = chosen
	if view.GroupUID == "" {
		view.GroupUID = chosen.ReleaseGroupUID
	}

	tracks, err := s.AlbumTracks(chosen)
	view.Tracks = tracks
	if err == nil {
		s.applySummary(&view)
	}
	return view, err
}

// fillReleaseTech derives a directory release's format/bitrate summary from
// its member rows (no blob downloads) when the store has not recorded one yet,
// then records it for future pickers.
func (s *Session) fillReleaseTech(a *Album) {
	if a == nil || a.Kind != AlbumDir || (a.AudioFormat != "" && a.BitrateKbps != 0) {
		return
	}
	rows, err := s.collectionAudioRows(a.UID)
	if err != nil || len(rows) == 0 {
		return
	}
	tracks := make([]Track, 0, len(rows))
	var total float64
	for _, r := range rows {
		t := trackFromRow(r.row, "")
		if t.Disc == 0 {
			t.Disc = r.disc
		}
		t.AlbumUID = a.UID
		tracks = append(tracks, t)
		total += t.Duration
		if a.Year == "" && t.Year != "" {
			a.Year = t.Year
		}
		if a.Artist == "" && t.Artist != "" {
			a.Artist = t.Artist
		}
	}
	tech := AlbumTech(tracks)
	a.ApplyTech(tech)
	if a.TrackCount == 0 {
		a.TrackCount = len(tracks)
	}
	if a.Duration == 0 {
		a.Duration = total
	}
	if a.AudioFormat == "" || a.BitrateKbps == 0 {
		_ = releasegroup.RecordSummary(s.Tie, a.UID, releasegroup.Summary{
			Format:  tech.Format,
			AvgKbps: tech.AvgKbps,
			MinKbps: tech.MinKbps,
			MaxKbps: tech.MaxKbps,
			Size:    tech.Size,
		})
	}
}

// applySummary fills empty technical fields from the tracks and records them
// on the release when the store has none yet.
func (s *Session) applySummary(view *AlbumView) {
	tech := AlbumTech(view.Tracks)
	view.Album.ApplyTech(tech)
	if view.Album.Kind != AlbumDir && view.Album.Kind != AlbumArchive {
		return
	}
	if view.Album.AudioFormat == "" || view.Album.BitrateKbps == 0 {
		_ = releasegroup.RecordSummary(s.Tie, view.Album.UID, releasegroup.Summary{
			Format:  tech.Format,
			AvgKbps: tech.AvgKbps,
			MinKbps: tech.MinKbps,
			MaxKbps: tech.MaxKbps,
			Size:    tech.Size,
		})
	}
}

// mergeAlbum overlays a freshly read row onto a tile's album. Files-tree tiles
// carry only a name and kind; the row supplies tags, year and release fields.
func mergeAlbum(a Album, row client.Row) Album {
	resolved, ok := classifyAlbum(row)
	if !ok || resolved.UID == "" {
		return a
	}
	if a.UID != "" {
		resolved.UID = a.UID
	}
	if resolved.Kind == AlbumDir && a.Kind == AlbumArchive {
		resolved.Kind = a.Kind
	}
	if resolved.Title == "" {
		resolved.Title = a.Title
	}
	if resolved.Artist == "" {
		resolved.Artist = a.Artist
	}
	if resolved.Year == "" {
		resolved.Year = a.Year
	}
	if resolved.ThumbHash == "" {
		resolved.ThumbHash = a.ThumbHash
	}
	if resolved.CoverUID == "" {
		resolved.CoverUID = a.CoverUID
	}
	return resolved
}

// releaseKey derives the grouping key for a release row.
func releaseKey(row client.Row, a Album) string {
	mb := client.RowFirst(row, releasegroup.RelMBReleaseGroupID)
	if mb == "" {
		mb = a.ReleaseGroupMBID
	}
	return releasegroup.Key(mb, a.Artist, a.Title)
}

// albumKey derives a release's grouping key from its already-classified form.
func albumKey(a Album) string {
	return releasegroup.Key(a.ReleaseGroupMBID, a.Artist, a.Title)
}

// releaseInfo builds the descriptor payload Ensure writes.
func releaseInfo(a Album, row client.Row, key string) releasegroup.Info {
	get := func(rel string) string { return client.RowFirst(row, client.Relation(rel)) }
	return releasegroup.Info{
		GroupKey:         key,
		GroupName:        a.Title,
		Artist:           a.Artist,
		MBReleaseID:      get(releasegroup.RelMBReleaseID),
		MBReleaseGroupID: firstNonEmpty(get(releasegroup.RelMBReleaseGroupID), a.ReleaseGroupMBID),
		MBArtistID:       get(releasegroup.RelMBArtistID),
		Format:           firstNonEmpty(a.ReleaseFormat, get(releasegroup.RelReleaseFormat)),
		Type:             firstNonEmpty(a.ReleaseType, get(releasegroup.RelReleaseType)),
		Date:             firstNonEmpty(a.ReleaseDate, get(releasegroup.RelReleaseDate)),
		Country:          firstNonEmpty(a.ReleaseCountry, get(releasegroup.RelReleaseCountry)),
		Status:           firstNonEmpty(a.ReleaseStatus, get(releasegroup.RelReleaseStatus)),
		Edition:          firstNonEmpty(a.ReleaseEdition, get(releasegroup.RelReleaseEdition)),
	}
}

// libraryAlbums returns every audio album, cached for the session. It is the
// fallback grouping source before release-group edges exist in the store.
func (s *Session) libraryAlbums() ([]Album, error) {
	s.libMu.Lock()
	if s.libLoaded {
		out := append([]Album(nil), s.libAlbums...)
		s.libMu.Unlock()
		return out, nil
	}
	s.libMu.Unlock()

	albums, err := s.LatestAlbums()
	if err != nil {
		return nil, err
	}
	s.libMu.Lock()
	s.libAlbums = append([]Album(nil), albums...)
	s.libLoaded = true
	s.libMu.Unlock()
	return albums, nil
}

// InvalidateLibrary drops the cached album listing (the browse page calls it
// on reload and after a collection switch).
func (s *Session) InvalidateLibrary() {
	s.libMu.Lock()
	s.libAlbums = nil
	s.libLoaded = false
	s.libMu.Unlock()
}

func findRelease(releases []Album, uid string) (Album, bool) {
	for _, r := range releases {
		if r.UID == uid {
			return r, true
		}
	}
	return Album{}, false
}

func containsAlbum(releases []Album, uid string) bool {
	_, ok := findRelease(releases, uid)
	return ok
}

func dedupeReleases(in []Album) []Album {
	seen := map[string]bool{}
	out := make([]Album, 0, len(in))
	for _, a := range in {
		if a.UID == "" || seen[a.UID] {
			continue
		}
		seen[a.UID] = true
		out = append(out, a)
	}
	return out
}

// sortReleases orders the picker: by year/date, then format, then title. The
// selected release is chosen separately, so this is presentation only.
func sortReleases(releases []Album) {
	sort.SliceStable(releases, func(i, j int) bool {
		yi, yj := releaseYear(releases[i]), releaseYear(releases[j])
		if yi != yj {
			return yi < yj
		}
		if releases[i].ReleaseFormat != releases[j].ReleaseFormat {
			return releases[i].ReleaseFormat < releases[j].ReleaseFormat
		}
		return strings.ToLower(releases[i].Title) < strings.ToLower(releases[j].Title)
	})
}

func releaseYear(a Album) int {
	if a.ReleaseDate != "" {
		if n, err := strconv.Atoi(a.ReleaseDate[:min(4, len(a.ReleaseDate))]); err == nil {
			return n
		}
	}
	n, _ := strconv.Atoi(a.Year)
	return n
}
