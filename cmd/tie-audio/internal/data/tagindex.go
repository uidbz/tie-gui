package data

// The tag explorer's data model: one album-level index of the collection's
// tags. Building it once from the album listing lets the explorer size its tag
// cloud, filter albums locally and rank refinements without a request per tag.
// The index is a view over the same tags the wall queries; "Show albums" hands
// a filter to the wall's normal tag query.

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// TagStat is one tag's album-level usage.
type TagStat struct {
	Name      string
	Count     int       // albums carrying the tag
	LastAdded time.Time // newest album carrying it, zero when unknown

	// albums indexes into TagIndex.Albums.
	albums []int
}

// TagRefinement is a tag the user can add to narrow the current filter.
// Albums is the number of albums that would remain after adding it; Total is
// the tag's own album count.
type TagRefinement struct {
	Name   string
	Albums int
	Total  int
}

// TagIndex is the tag explorer's snapshot of the collection, restricted to
// audio albums (the entries the browse wall shows).
type TagIndex struct {
	Albums    []Album
	Tags      []*TagStat
	Favorites map[string]bool
	Untagged  int // albums carrying no tag

	byName    map[string]*TagStat
	albumTags []map[string]bool // album index -> exact tag set
}

// BuildTagIndex builds the explorer index from albums and the tag registry's
// all/favorite sets. The album tags union the registry, so a tag stored on an
// album but missing from the registry still appears; registry tags with no
// album keep a zero count and remain selectable through "show unused".
func BuildTagIndex(albums []Album, allTags, favorites []string) *TagIndex {
	idx := &TagIndex{
		Albums:    append([]Album(nil), albums...),
		Favorites: make(map[string]bool, len(favorites)),
		byName:    make(map[string]*TagStat, len(allTags)),
		albumTags: make([]map[string]bool, len(albums)),
	}
	for _, tag := range favorites {
		if tag != "" {
			idx.Favorites[tag] = true
			idx.ensureTag(tag)
		}
	}
	for _, tag := range allTags {
		idx.ensureTag(tag)
	}
	for i, album := range idx.Albums {
		seen := make(map[string]bool, len(album.Tags))
		for _, tag := range album.Tags {
			if tag == "" || seen[tag] {
				continue
			}
			seen[tag] = true
			st := idx.ensureTag(tag)
			st.Count++
			st.albums = append(st.albums, i)
			if album.AddedAt.After(st.LastAdded) {
				st.LastAdded = album.AddedAt
			}
		}
		idx.albumTags[i] = seen
		if len(seen) == 0 {
			idx.Untagged++
			continue
		}
	}
	idx.Tags = make([]*TagStat, 0, len(idx.byName))
	for _, st := range idx.byName {
		idx.Tags = append(idx.Tags, st)
	}
	sort.Slice(idx.Tags, func(i, j int) bool {
		li, lj := strings.ToLower(idx.Tags[i].Name), strings.ToLower(idx.Tags[j].Name)
		if li != lj {
			return li < lj
		}
		return idx.Tags[i].Name < idx.Tags[j].Name
	})
	return idx
}

func (idx *TagIndex) ensureTag(name string) *TagStat {
	if st := idx.byName[name]; st != nil {
		return st
	}
	st := &TagStat{Name: name}
	idx.byName[name] = st
	return st
}

// Tag returns the stat for name.
func (idx *TagIndex) Tag(name string) (*TagStat, bool) {
	st, ok := idx.byName[name]
	return st, ok
}

// MatchingAlbums returns the albums carrying every include tag and none of the
// exclude tags, in the index's (newest first) order. Empty include and exclude
// return the full listing.
func (idx *TagIndex) MatchingAlbums(include, exclude []string) []Album {
	if len(include) == 0 && len(exclude) == 0 {
		return append([]Album(nil), idx.Albums...)
	}
	out := make([]Album, 0, len(idx.Albums))
	for i := range idx.Albums {
		if idx.albumMatches(i, include, exclude) {
			out = append(out, idx.Albums[i])
		}
	}
	return out
}

// CountMatching counts the albums MatchingAlbums would return, without
// allocating the slice.
func (idx *TagIndex) CountMatching(include, exclude []string) int {
	if len(include) == 0 && len(exclude) == 0 {
		return len(idx.Albums)
	}
	n := 0
	for i := range idx.Albums {
		if idx.albumMatches(i, include, exclude) {
			n++
		}
	}
	return n
}

func (idx *TagIndex) albumMatches(i int, include, exclude []string) bool {
	tags := idx.albumTags[i]
	for _, tag := range include {
		if !tags[tag] {
			return false
		}
	}
	for _, tag := range exclude {
		if tags[tag] {
			return false
		}
	}
	return true
}

// Refinements returns tags that would narrow the current filter, ranked by how
// many albums remain after adding each. With no include tags it returns the
// most-used tags (minus excludes), which doubles as the explorer's "top tags"
// suggestion list. Tags already in include/exclude are never suggestions.
func (idx *TagIndex) Refinements(include, exclude []string, limit int) []TagRefinement {
	excluded := make(map[string]bool, len(exclude))
	for _, tag := range exclude {
		excluded[tag] = true
	}
	included := make(map[string]bool, len(include))
	for _, tag := range include {
		included[tag] = true
		if _, ok := idx.byName[tag]; !ok {
			return nil // an include the index does not know cannot be narrowed
		}
	}

	candidates := idx.refinementCandidates(include, excluded)
	out := make([]TagRefinement, 0, len(candidates))
	for _, tag := range candidates {
		if included[tag] || excluded[tag] {
			continue
		}
		st := idx.byName[tag]
		if st == nil {
			continue
		}
		n := st.Count
		if len(include) > 0 || len(exclude) > 0 {
			extra := append(append([]string(nil), include...), tag)
			n = idx.CountMatching(extra, exclude)
		}
		if n == 0 {
			continue
		}
		out = append(out, TagRefinement{Name: tag, Albums: n, Total: st.Count})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Albums != out[j].Albums {
			return out[i].Albums > out[j].Albums
		}
		li, lj := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if li != lj {
			return li < lj
		}
		return out[i].Name < out[j].Name
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// refinementCandidates limits the search to tags that actually co-occur with
// the current include set. Starting from the include tag with the fewest
// albums keeps the candidate scan proportional to the narrowed result rather
// than the whole registry.
func (idx *TagIndex) refinementCandidates(include []string, excluded map[string]bool) []string {
	if len(include) == 0 {
		out := make([]string, 0, len(idx.Tags))
		for _, st := range idx.Tags {
			if st.Count > 0 && !excluded[st.Name] {
				out = append(out, st.Name)
			}
		}
		return out
	}

	base := idx.byName[include[0]]
	for _, tag := range include[1:] {
		if st := idx.byName[tag]; st != nil && len(st.albums) < len(base.albums) {
			base = st
		}
	}
	if base == nil {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	for _, album := range base.albums {
		for tag := range idx.albumTags[album] {
			if excluded[tag] || seen[tag] {
				continue
			}
			seen[tag] = true
			out = append(out, tag)
		}
	}
	return out
}

// Summary describes the albums matching a filter for the detail header:
// counts, playing time, year range and the top artists.
type TagSummary struct {
	Albums   int
	Tracks   int
	Duration float64 // seconds
	Years    [2]int  // min, max; both zero when unknown
	Artists  []string
}

// Summarize computes a display summary for albums without another query.
func Summarize(albums []Album) TagSummary {
	var s TagSummary
	s.Albums = len(albums)
	artistCounts := make(map[string]int)
	for _, a := range albums {
		s.Tracks += a.TrackCount
		s.Duration += a.Duration
		if year, err := parseYear(a.Year); err == nil {
			if s.Years[0] == 0 || year < s.Years[0] {
				s.Years[0] = year
			}
			if year > s.Years[1] {
				s.Years[1] = year
			}
		}
		if a.Artist != "" && !strings.EqualFold(a.Artist, "Various Artists") {
			artistCounts[a.Artist]++
		}
	}
	type artistCount struct {
		name  string
		count int
	}
	ranked := make([]artistCount, 0, len(artistCounts))
	for name, count := range artistCounts {
		ranked = append(ranked, artistCount{name, count})
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].count != ranked[j].count {
			return ranked[i].count > ranked[j].count
		}
		return ranked[i].name < ranked[j].name
	})
	for i, ac := range ranked {
		if i == 3 {
			break
		}
		s.Artists = append(s.Artists, ac.name)
	}
	return s
}

func parseYear(s string) (int, error) {
	if len(s) < 4 {
		return 0, fmt.Errorf("not a year: %q", s)
	}
	var year int
	_, err := fmt.Sscanf(s[:4], "%d", &year)
	if err != nil || year < 1000 || year > 3000 {
		return 0, fmt.Errorf("not a year: %q", s)
	}
	return year, nil
}

// LoadTagIndex fetches the collection's albums and tag registry and builds the
// explorer index. It is one listing plus the tag registry Get, not a query per
// tag; callers run it off the UI goroutine and guard the result by generation.
func (s *Session) LoadTagIndex() (*TagIndex, error) {
	albums, err := s.LatestAlbumsExcluding(nil)
	if err != nil {
		return nil, err
	}
	all, favorites, err := s.TagSets()
	if err != nil {
		return nil, err
	}
	return BuildTagIndex(albums, all, favorites), nil
}
