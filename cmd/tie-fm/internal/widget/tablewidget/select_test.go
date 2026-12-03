package tablewidget

import (
	"testing"

	"fyne.io/fyne/v2"
)

// TestSelectAllSelectsEveryRow checks Ctrl+A's table half: every row of the
// current page is marked selected.
func TestSelectAllSelectsEveryRow(t *testing.T) {
	h := newTableHarness(t, 2000, rowNames("a", 4))

	h.tw.SelectAll()
	rows := h.tw.SelectedRows()
	if len(rows) != 4 {
		t.Fatalf("selected rows = %v, want all 4", rows)
	}
	for i, r := range rows {
		if r != i {
			t.Fatalf("selected rows = %v, want 0..3", rows)
		}
	}
}

// TestSelectAllStopsAtPageBoundary checks that select-all covers the rows the
// pane can act on (the current page) rather than the whole backing listing.
func TestSelectAllStopsAtPageBoundary(t *testing.T) {
	h := newTableHarness(t, 2, rowNames("a", 5))

	h.tw.SelectAll()
	if got := h.tw.SelectedRows(); len(got) != 2 {
		t.Fatalf("selected rows = %v, want the 2 rows of the current page", got)
	}

	h.tw.nextPage()
	h.tw.SelectAll()
	if got := h.tw.SelectedRows(); len(got) != 2 {
		t.Fatalf("second page selected rows = %v, want 2", got)
	}
}

// TestSelectAllHonorsFilter checks that an in-page filter limits select-all to
// the visible (matching) rows, mapping them back to the unfiltered page.
func TestSelectAllHonorsFilter(t *testing.T) {
	h := newTableHarness(t, 2000, []string{"alpha", "beta", "alphabet"})

	h.tw.filterEntry.SetText("alpha")
	h.tw.SelectAll()
	rows := h.tw.SelectedRows()
	if len(rows) != 2 {
		t.Fatalf("selected rows = %v, want the two matching rows", rows)
	}
	if rows[0] != 0 || rows[1] != 2 {
		t.Fatalf("selected rows = %v, want [0 2] mapped back through the filter", rows)
	}
}

// TestTableKeyHookReachesFocus checks the focused table is the wrapper that
// offers OnKey (F4 routing relies on it: a plain function key never reaches the
// canvas shortcut handler while a widget has focus).
func TestTableKeyHookReachesFocus(t *testing.T) {
	h := newTableHarness(t, 2000, rowNames("a", 3))

	var got fyne.KeyName
	h.tw.OnKey = func(ev *fyne.KeyEvent) bool {
		got = ev.Name
		return true
	}
	h.tw.GetFlexTable().Focus()

	focused := h.win.Canvas().Focused()
	keyed, ok := focused.(interface{ TypedKey(*fyne.KeyEvent) })
	if !ok {
		t.Fatalf("focused table %T does not accept typed keys", focused)
	}
	keyed.TypedKey(&fyne.KeyEvent{Name: fyne.KeyF4})
	if got != fyne.KeyF4 {
		t.Fatalf("OnKey saw %q, want F4", got)
	}
}
