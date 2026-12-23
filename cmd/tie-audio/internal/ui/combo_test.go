package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"github.com/uidbz/tie-gui/tagselection"
	"github.com/uidbz/tie-gui/tiestyle"
)

func newComboTestPage(t *testing.T) (*browsePage, *comboSearch, *tagselection.TagSelection) {
	t.Helper()
	newTestApp(t)
	t.Setenv("FILESDIR", t.TempDir())
	t.Setenv("TIE_THEME", "")
	tiestyle.Apply(fyne.CurrentApp())
	w := test.NewWindow(nil)
	p := &browsePage{win: w}
	ts := tagselection.NewTagSelection(w)
	ts.AddTag("jazz")
	ts.AddTag("rock")
	ts.AddTag("rock and roll")
	p.ts = ts
	c := newComboSearch(p, false)
	w.SetContent(c)
	w.Resize(fyne.NewSize(360, 500))
	return p, c, ts
}

func TestComboSearchSuggestions(t *testing.T) {
	_, c, _ := newComboTestPage(t)

	c.entry.SetText("ro")
	if len(c.tags) != 2 {
		t.Fatalf("tags for ro = %v, want 2", c.tags)
	}
	if !c.hasAction || len(c.rows) != 3 {
		t.Fatalf("rows for ro = %d (action=%v), want 2 tags + action", len(c.rows), c.hasAction)
	}
	if !c.panel.Visible() {
		t.Error("dropdown hidden with matches")
	}

	// One-character query: tag suggestions only, no library action yet.
	c.entry.SetText("r")
	if c.hasAction || len(c.rows) != 2 {
		t.Fatalf("rows for r = %d (action=%v), want 2 tag rows only", len(c.rows), c.hasAction)
	}

	// No tag match and no complete query -> dropdown hides.
	c.entry.SetText("z")
	if c.panel.Visible() {
		t.Error("dropdown visible for a single non-matching letter")
	}

	// Clearing hides and clears the suggestion state.
	c.entry.SetText("rock")
	c.SetText("")
	if c.Text() != "" || c.panel.Visible() || len(c.rows) != 0 {
		t.Error("SetText(\"\") did not reset the combo")
	}
}

func TestComboSearchSelectTagAndSubmitLibrary(t *testing.T) {
	_, c, ts := newComboTestPage(t)

	var queries []string
	c.onSearch = func(q string) { queries = append(queries, q) }

	// Tapping the library action row submits the trimmed query.
	c.entry.SetText("  jazz  ")
	action := c.rows[len(c.rows)-1]
	if !c.hasAction {
		t.Fatal("library action row missing")
	}
	action.onTap()
	if len(queries) != 1 || queries[0] != "jazz" {
		t.Fatalf("library searches = %v, want [jazz]", queries)
	}
	if c.panel.Visible() {
		t.Error("library submit left the suggestion dropdown open")
	}

	// Tapping a tag suggestion applies the tag filter and clears the query.
	fired := 0
	ts.OnSelectedChanged = func() { fired++ }
	c.entry.SetText("jazz")
	c.rows[0].onTap()
	in, _ := ts.SelectedTags()
	if len(in) != 1 || in[0] != "jazz" || fired != 1 {
		t.Fatalf("tag selection = %v (fired %d), want [jazz] once", in, fired)
	}
	if c.Text() != "" || c.panel.Visible() {
		t.Error("selecting a tag did not clear the combo")
	}

	// Keyboard navigation selects a highlighted tag with Enter.
	c.entry.SetText("rock")
	c.moveFocus(1) // first highlight
	if c.focusIndex != 0 || !c.rows[0].highlighted {
		t.Fatalf("focus after down = %d, highlighted=%v", c.focusIndex, c.rows[0].highlighted)
	}
	c.enter()
	in, _ = ts.SelectedTags()
	if len(in) != 2 || in[1] != "rock" {
		t.Fatalf("keyboard selection = %v, want jazz + rock", in)
	}
	if len(queries) != 1 {
		t.Errorf("Enter on a tag row ran a library search: %v", queries)
	}
}
