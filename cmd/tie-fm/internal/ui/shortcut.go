package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
)

// FilterShortcut reveals the active pane's in-page filter.
var FilterShortcut fyne.Shortcut = &desktop.CustomShortcut{
	KeyName:  fyne.KeyI,
	Modifier: fyne.KeyModifierShortcutDefault,
}

// SelectAllShortcut selects every row of the active pane's current listing.
// Fyne's driver reports Ctrl+A as the built-in ShortcutSelectAll (not a custom
// shortcut), so the registered value must use that name; a focused Entry or
// terminal handles it first, keeping the usual text/shell meaning.
var SelectAllShortcut fyne.Shortcut = &fyne.ShortcutSelectAll{}

// SwitchPaneShortcut moves keyboard focus to the other twin-panel pane.
// Control is used explicitly (rather than the platform shortcut modifier)
// because Cmd+Tab is reserved by macOS.
var SwitchPaneShortcut fyne.Shortcut = &desktop.CustomShortcut{
	KeyName:  fyne.KeyTab,
	Modifier: fyne.KeyModifierControl,
}

// NewTabShortcut opens a tab in the active pane.
var NewTabShortcut fyne.Shortcut = &desktop.CustomShortcut{
	KeyName:  fyne.KeyT,
	Modifier: fyne.KeyModifierShortcutDefault,
}

// CloseTabShortcut closes the active pane's current tab.
var CloseTabShortcut fyne.Shortcut = &desktop.CustomShortcut{
	KeyName:  fyne.KeyW,
	Modifier: fyne.KeyModifierShortcutDefault,
}

// shortcutEntry forwards shortcuts that Entry does not consume to a callback.
// Fyne sends a window shortcut to the focused Shortcutable widget instead of
// the canvas, so without this a shortcut such as Ctrl+I is lost while the path
// entry has focus. Optional hooks handle Escape and focus loss for the
// transient path editor.
type shortcutEntry struct {
	widget.Entry
	onShortcut  func(fyne.Shortcut)
	onKey       func(*fyne.KeyEvent) bool
	onEscape    func()
	onFocusLost func()
}

func newShortcutEntry(onShortcut func(fyne.Shortcut)) *shortcutEntry {
	e := &shortcutEntry{onShortcut: onShortcut}
	e.Wrapping = fyne.TextWrap(fyne.TextTruncateClip)
	e.ExtendBaseWidget(e)
	return e
}

func (e *shortcutEntry) TypedShortcut(s fyne.Shortcut) {
	e.Entry.TypedShortcut(s)
	if e.onShortcut != nil {
		e.onShortcut(s)
	}
}

func (e *shortcutEntry) TypedKey(ev *fyne.KeyEvent) {
	if e.onKey != nil && e.onKey(ev) {
		return
	}
	e.Entry.TypedKey(ev)
	if ev.Name == fyne.KeyEscape && e.onEscape != nil {
		e.onEscape()
	}
}

func (e *shortcutEntry) FocusLost() {
	e.Entry.FocusLost()
	if e.onFocusLost != nil {
		e.onFocusLost()
	}
}
