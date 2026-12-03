package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

// TestSelectAllShortcutName checks Ctrl+A is registered under the driver's
// built-in SelectAll name: the GLFW driver translates Ctrl+A to
// *fyne.ShortcutSelectAll before looking up canvas shortcuts, so a custom
// shortcut value would never match.
func TestSelectAllShortcutName(t *testing.T) {
	if got := SelectAllShortcut.ShortcutName(); got != (&fyne.ShortcutSelectAll{}).ShortcutName() {
		t.Fatalf("select-all shortcut name = %q, want the built-in SelectAll", got)
	}
}

// Fyne delivers window shortcuts to a focused Entry rather than the canvas, so
// the path entry forwards the filter shortcut it does not handle.
func TestShortcutEntryForwardsFilterShortcut(t *testing.T) {
	test.NewApp()
	forwarded := false
	entry := newShortcutEntry(func(s fyne.Shortcut) {
		forwarded = s.ShortcutName() == FilterShortcut.ShortcutName()
	})

	entry.TypedShortcut(FilterShortcut)
	if !forwarded {
		t.Fatal("filter shortcut was not forwarded")
	}
}
