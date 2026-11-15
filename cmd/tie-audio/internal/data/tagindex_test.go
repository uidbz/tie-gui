package data

import (
	"slices"
	"testing"
	"time"
)

func testTagAlbum(uid string, tags []string, added time.Time) Album {
	return Album{UID: uid, Title: uid, Tags: tags, AddedAt: added}
}

func TestBuildTagIndexCountsAndDeduplicates(t *testing.T) {
	day := func(n int) time.Time { return time.Date(2026, 1, n, 0, 0, 0, 0, time.UTC) }
	albums := []Album{
		testTagAlbum("a", []string{"rock", "live", "rock"}, day(1)),
		testTagAlbum("b", []string{"rock"}, day(2)),
		testTagAlbum("c", []string{"jazz"}, day(3)),
		testTagAlbum("d", nil, day(4)),
	}
	idx := BuildTagIndex(albums, []string{"rock", "live", "jazz", "unused"}, []string{"jazz"})

	if idx.Untagged != 1 {
		t.Errorf("Untagged = %d, want 1", idx.Untagged)
	}
	for name, want := range map[string]int{"rock": 2, "live": 1, "jazz": 1, "unused": 0} {
		st, ok := idx.Tag(name)
		if !ok {
			t.Fatalf("tag %q missing", name)
		}
		if st.Count != want {
			t.Errorf("%s count = %d, want %d", name, st.Count, want)
		}
	}
	if st, _ := idx.Tag("rock"); !st.LastAdded.Equal(day(2)) {
		t.Errorf("rock LastAdded = %v, want %v", st.LastAdded, day(2))
	}
	if !idx.Favorites["jazz"] {
		t.Error("jazz is not marked favorite")
	}
	// Tags are sorted case-insensitively and include registry-only names.
	got := make([]string, 0, len(idx.Tags))
	for _, st := range idx.Tags {
		got = append(got, st.Name)
	}
	want := []string{"jazz", "live", "rock", "unused"}
	if !slices.Equal(got, want) {
		t.Errorf("tag order = %v, want %v", got, want)
	}
}

func TestTagIndexFavoritesWithoutRegistryEntry(t *testing.T) {
	idx := BuildTagIndex(nil, []string{"rock"}, []string{"starred"})
	st, ok := idx.Tag("starred")
	if !ok {
		t.Fatal("favorite-only tag missing from the index")
	}
	if st.Count != 0 {
		t.Errorf("favorite-only tag count = %d, want 0", st.Count)
	}
	if !idx.Favorites["starred"] {
		t.Error("favorite flag lost")
	}
}

func TestTagIndexMatchingAlbums(t *testing.T) {
	albums := []Album{
		testTagAlbum("a", []string{"rock", "live"}, time.Time{}),
		testTagAlbum("b", []string{"rock"}, time.Time{}),
		testTagAlbum("c", []string{"jazz", "live"}, time.Time{}),
		testTagAlbum("d", nil, time.Time{}),
	}
	idx := BuildTagIndex(albums, nil, nil)

	uids := func(in, ex []string) []string {
		var out []string
		for _, a := range idx.MatchingAlbums(in, ex) {
			out = append(out, a.UID)
		}
		return out
	}
	if got := uids([]string{"rock"}, nil); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("rock = %v, want [a b]", got)
	}
	if got := uids([]string{"rock", "live"}, nil); !slices.Equal(got, []string{"a"}) {
		t.Errorf("rock+live = %v, want [a]", got)
	}
	if got := uids([]string{"rock"}, []string{"live"}); !slices.Equal(got, []string{"b"}) {
		t.Errorf("rock-live = %v, want [b]", got)
	}
	if got := uids(nil, []string{"live"}); !slices.Equal(got, []string{"b", "d"}) {
		t.Errorf("not-live = %v, want [b d]", got)
	}
	if got := idx.CountMatching([]string{"rock", "live"}, nil); got != 1 {
		t.Errorf("CountMatching = %d, want 1", got)
	}
}

func TestTagIndexRefinementsUseRemainingCounts(t *testing.T) {
	albums := []Album{
		testTagAlbum("a", []string{"rock", "live"}, time.Time{}),
		testTagAlbum("b", []string{"rock"}, time.Time{}),
		testTagAlbum("c", []string{"rock", "live", "vinyl"}, time.Time{}),
		testTagAlbum("d", []string{"jazz"}, time.Time{}),
	}
	idx := BuildTagIndex(albums, nil, nil)

	got := idx.Refinements([]string{"rock"}, nil, 10)
	want := []TagRefinement{
		{Name: "live", Albums: 2, Total: 2},
		{Name: "vinyl", Albums: 1, Total: 1},
	}
	if len(got) != len(want) {
		t.Fatalf("refinements = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("refinement %d = %+v, want %+v", i, got[i], want[i])
		}
	}

	// Two include tags narrow the candidates to their intersection.
	got = idx.Refinements([]string{"rock", "live"}, nil, 10)
	if len(got) != 1 || got[0].Name != "vinyl" || got[0].Albums != 1 {
		t.Fatalf("narrowed refinements = %+v, want vinyl/1", got)
	}

	// Excludes remove candidates and count against the current result.
	got = idx.Refinements([]string{"rock"}, []string{"vinyl"}, 10)
	if len(got) != 1 || got[0].Name != "live" || got[0].Albums != 1 {
		t.Fatalf("excluded refinements = %+v, want live/1", got)
	}
}

func TestTagIndexRefinementsEmptyIncludeTopTags(t *testing.T) {
	albums := []Album{
		testTagAlbum("a", []string{"rock", "live"}, time.Time{}),
		testTagAlbum("b", []string{"rock"}, time.Time{}),
		testTagAlbum("c", []string{"jazz"}, time.Time{}),
	}
	idx := BuildTagIndex(albums, []string{"unused"}, nil)
	got := idx.Refinements(nil, []string{"jazz"}, 10)
	if len(got) != 2 || got[0].Name != "rock" || got[0].Albums != 2 || got[1].Name != "live" {
		t.Fatalf("top tags = %+v, want rock/2 then live/1", got)
	}
}

func TestSummarizeTagAlbums(t *testing.T) {
	albums := []Album{
		{Title: "a", Artist: "Miles", Year: "1959", TrackCount: 5, Duration: 100},
		{Title: "b", Artist: "Miles", Year: "1969", TrackCount: 3, Duration: 50},
		{Title: "c", Artist: "Coltrane", Year: "1965", TrackCount: 2, Duration: 25},
	}
	s := Summarize(albums)
	if s.Albums != 3 || s.Tracks != 10 || s.Duration != 175 {
		t.Errorf("summary = %+v", s)
	}
	if s.Years != [2]int{1959, 1969} {
		t.Errorf("years = %v, want [1959 1969]", s.Years)
	}
	if len(s.Artists) != 2 || s.Artists[0] != "Miles" {
		t.Errorf("artists = %v, want Miles first", s.Artists)
	}
}
