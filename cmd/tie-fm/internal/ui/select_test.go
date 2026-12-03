package ui

import (
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"github.com/uidbz/tie-gui/cmd/tie-fm/internal/fs"
)

// TestSelectAll checks Ctrl+A's pane half: every row of the listing lands in
// selectedEntries, so context-menu and toolbar actions cover all of them.
func TestSelectAll(t *testing.T) {
	test.NewApp()
	dir := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	reg := fs.NewRegistry(fs.NewLocalFS(), fs.NewTieFS(nil))
	fm := NewFileManager(dir, reg, fs.NewOperations(reg), nil, nil)
	fm.waitReload()

	if len(fm.entries) != 3 {
		t.Fatalf("listing = %v, want 3 files", fm.entries)
	}
	fm.selectAll()
	if len(fm.selectedEntries) != 3 {
		t.Fatalf("selectedEntries = %v, want all 3 files", fm.selectedEntries)
	}
	if got := fm.table.SelectedRows(); len(got) != 3 {
		t.Fatalf("table selected rows = %v, want 3", got)
	}

	fm.clearSelection()
	if len(fm.selectedEntries) != 0 || len(fm.table.SelectedRows()) != 0 {
		t.Fatal("clearSelection left rows selected")
	}
}

// TestPaneKeyHandler checks focused pane widgets can forward a plain function
// key (F4) to the window-level handler.
func TestPaneKeyHandler(t *testing.T) {
	test.NewApp()
	dir := t.TempDir()
	reg := fs.NewRegistry(fs.NewLocalFS(), fs.NewTieFS(nil))
	fm := NewFileManager(dir, reg, fs.NewOperations(reg), nil, nil)
	fm.waitReload()

	calls := 0
	fm.SetKeyHandler(func(ev *fyne.KeyEvent) bool {
		if ev.Name != fyne.KeyF4 {
			return false
		}
		calls++
		return true
	})

	if !fm.keyPress(&fyne.KeyEvent{Name: fyne.KeyF4}) {
		t.Fatal("F4 was not consumed by the pane key handler")
	}
	if fm.keyPress(&fyne.KeyEvent{Name: fyne.KeyJ}) {
		t.Fatal("unrelated key unexpectedly consumed")
	}
	if calls != 1 {
		t.Fatalf("handler calls = %d, want 1", calls)
	}
	// The table installs the pane's forwarder as its typed-key hook.
	if fm.table.OnKey == nil {
		t.Fatal("table has no key hook")
	}
	if !fm.table.OnKey(&fyne.KeyEvent{Name: fyne.KeyF4}) || calls != 2 {
		t.Fatal("table key hook did not forward F4")
	}
	// The path and search entries forward keys too.
	for name, key := range map[string]func(*fyne.KeyEvent) bool{
		"path entry":   fm.addr.onKey,
		"search entry": fm.searchEntry.onKey,
	} {
		if key == nil {
			t.Errorf("%s has no key hook", name)
		}
	}
}
