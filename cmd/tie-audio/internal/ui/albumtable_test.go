package ui

import (
	"reflect"
	"testing"

	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/data"
)

func columnKeys(cols []albumColumn) []string {
	keys := make([]string, 0, len(cols))
	for _, c := range cols {
		keys = append(keys, c.key)
	}
	return keys
}

// The queue and the album view have different defaults — the queue groups
// tracks under album header rows that carry the artwork, so it has no
// per-track Art column — so the fallback set is per-view.
func TestResolveAlbumColumnsFallbackIsPerView(t *testing.T) {
	album := columnKeys(resolveAlbumColumns(nil, defaultAlbumColumns, allAlbumColumns))
	if want := []string{"trackno", "title", "artist", "album", "year", "duration"}; !reflect.DeepEqual(album, want) {
		t.Errorf("album default = %v, want %v", album, want)
	}

	queue := columnKeys(resolveAlbumColumns(nil, defaultQueueColumns, defaultQueueColumns))
	if want := []string{"trackno", "title", "artist", "album", "year", "duration"}; !reflect.DeepEqual(queue, want) {
		t.Errorf("queue default = %v, want %v (no cover column)", queue, want)
	}

	compact := columnKeys(resolveAlbumColumns(nil, compactAlbumColumns, allAlbumColumns))
	if want := []string{"trackno", "title", "duration"}; !reflect.DeepEqual(compact, want) {
		t.Errorf("compact default = %v, want %v", compact, want)
	}
}

func TestResolveAlbumColumnsKeepsOrderAndDropsJunk(t *testing.T) {
	got := columnKeys(resolveAlbumColumns([]string{"duration", "cover", "nope", "duration", "title"}, defaultAlbumColumns, allAlbumColumns))
	if want := []string{"duration", "cover", "title"}; !reflect.DeepEqual(got, want) {
		t.Errorf("resolved = %v, want %v (unknown and duplicate keys dropped, order kept)", got, want)
	}

	// A key outside the available set is dropped like an unknown one (a
	// persisted "cover" must not resurrect the queue's removed Art column).
	got = columnKeys(resolveAlbumColumns([]string{"cover", "title"}, defaultQueueColumns, defaultQueueColumns))
	if want := []string{"title"}; !reflect.DeepEqual(got, want) {
		t.Errorf("resolved against the queue set = %v, want %v (cover not available)", got, want)
	}

	// A config listing only stale keys must not produce an empty table.
	if got := resolveAlbumColumns([]string{"gone", "also-gone"}, compactAlbumColumns, allAlbumColumns); len(got) != len(compactAlbumColumns) {
		t.Errorf("stale-only config resolved to %v, want the fallback set", columnKeys(got))
	}
}

// The optional Format/Bitrate columns are available but not in the default
// album set, so existing configs are unaffected.
func TestTechColumnsAreOptional(t *testing.T) {
	for _, key := range []string{"format", "bitrate"} {
		if _, ok := lookupAlbumColumn(key, allAlbumColumns); !ok {
			t.Errorf("%s not available in the album column catalog", key)
		}
		if _, ok := lookupAlbumColumn(key, defaultAlbumColumns); ok {
			t.Errorf("%s unexpectedly in the default album columns", key)
		}
	}
	at := &trackTable{}
	tr := data.Track{MediaType: "audio/flac", Size: 30_000_000, Duration: 300}
	if got := at.cellValue("format", tr); got != "FLAC" {
		t.Errorf("format cell = %q, want FLAC", got)
	}
	if got := at.cellValue("bitrate", tr); got != "~800 kbps" {
		t.Errorf("bitrate cell = %q, want ~800 kbps", got)
	}
}

// The artwork column must be narrow and fixed: it is an image, and giving it
// the default text-column width would push the title off a narrow pane.
func TestCoverColumnWidth(t *testing.T) {
	if w := columnFixedWidth("cover"); w >= columnFixedWidth("title") || w <= 0 {
		t.Errorf("cover column width = %v, want a small positive value", w)
	}
}
