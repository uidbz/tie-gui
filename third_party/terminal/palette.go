package terminal

import (
	"image/color"

	"fyne.io/fyne/v2"
)

// SetPalette overrides the ANSI basic (entries 0-7) and bright (entries 8-15)
// colors used when rendering colored text. A nil slice leaves that set at the
// upstream VGA defaults. Slices shorter than eight entries are ignored and
// logged. The 256-colour map reuses these entries for IDs 0-15, so truecolour
// and 256-colour applications follow the same palette.
//
// This is a tie-gui fork addition (see FORK.md): applications that ship a
// custom theme use it to keep terminal colors consistent with their widget
// theme. New colors apply from the next repaint; already-printed cells keep
// their resolved colors until they are re-rendered.
func SetPalette(basic, bright []color.Color) {
	if basic != nil {
		if len(basic) != len(basicColors) {
			fyne.LogError("terminal: basic palette must have 8 colors", nil)
		} else {
			basicColors = basic
		}
	}
	if bright != nil {
		if len(bright) != len(brightColors) {
			fyne.LogError("terminal: bright palette must have 8 colors", nil)
		} else {
			brightColors = bright
		}
	}
}
