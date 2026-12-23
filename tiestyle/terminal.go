package tiestyle

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

// TerminalColors returns the ANSI palette for embedded terminal emulators:
// the eight basic colors (entries 0-7) and eight bright colors (entries 8-15)
// for the current tie theme variant. The variant follows the same TIE_THEME
// override as the rest of the UI.
//
// The status colors reuse the palette's ok/warn/err/accent/idle tokens so
// prompts, ls and grep land on the tie house colors. Blue and magenta have no
// tie counterpart; they are tuned per variant to stay readable on the palette
// background rather than the terminal library's VGA defaults (its basic blue
// on the dark background is near-invisible).
func TerminalColors() (basic, bright []color.Color) {
	mode := envMode()
	if mode == "" {
		if app := fyne.CurrentApp(); app != nil {
			if th, ok := app.Settings().Theme().(*Theme); ok {
				mode = normMode(th.mode)
			}
		}
	}
	return resolveTerminalPalette(resolveVariant(mode))
}

// resolveVariant picks the theme variant for non-widget callers: the forced
// mode when set, else the app's system setting. It matches Theme.variant.
func resolveVariant(mode string) fyne.ThemeVariant {
	switch mode {
	case "light":
		return theme.VariantLight
	case "dark":
		return theme.VariantDark
	}
	if app := fyne.CurrentApp(); app != nil {
		return app.Settings().ThemeVariant()
	}
	return theme.VariantDark
}

func resolveTerminalPalette(variant fyne.ThemeVariant) (basic, bright []color.Color) {
	p := paletteFor(variant)
	if variant == theme.VariantLight {
		// On a light background "black" text is the foreground and
		// "white" reads as a light grey.
		return terminalPalette(p, p.foreground, p.muted, p.idle, termSetLight)
	}
	// "black" is a grey lifted off the dark background, "white" the foreground.
	return terminalPalette(p, p.border, p.placeholder, p.foreground, termSetDark)
}

// termSet carries the variant-specific colors that tie has no token for:
// blue, magenta and the bright-step colors.
type termSet struct {
	blue, magenta     color.Color
	hiRed, hiGreen    color.Color
	hiYellow, hiBlue  color.Color
	hiMagenta, hiCyan color.Color
	hiWhite           color.Color
}

var (
	termSetDark = termSet{
		blue:      rgba(0x60, 0xa5, 0xfa, 0xff),
		magenta:   rgba(0xc0, 0x84, 0xfc, 0xff),
		hiRed:     rgba(0xf8, 0x71, 0x71, 0xff),
		hiGreen:   rgba(0x86, 0xef, 0xac, 0xff),
		hiYellow:  rgba(0xfb, 0xbf, 0x24, 0xff),
		hiBlue:    rgba(0x93, 0xc5, 0xfd, 0xff),
		hiMagenta: rgba(0xd8, 0xb4, 0xfe, 0xff),
		hiCyan:    rgba(0x5e, 0xea, 0xd4, 0xff),
		hiWhite:   rgba(0xff, 0xff, 0xff, 0xff),
	}
	termSetLight = termSet{
		blue:      rgba(0x1d, 0x4e, 0xd8, 0xff),
		magenta:   rgba(0xa2, 0x1c, 0xaf, 0xff),
		hiRed:     rgba(0xdc, 0x26, 0x26, 0xff),
		hiGreen:   rgba(0x16, 0xa3, 0x4a, 0xff),
		hiYellow:  rgba(0xd9, 0x77, 0x06, 0xff),
		hiBlue:    rgba(0x25, 0x63, 0xeb, 0xff),
		hiMagenta: rgba(0xc0, 0x26, 0xd3, 0xff),
		hiCyan:    rgba(0x0d, 0x94, 0x88, 0xff),
		hiWhite:   rgba(0x11, 0x13, 0x16, 0xff),
	}
)

func terminalPalette(p *palette, black, brightBlack, white color.Color, set termSet) (basic, bright []color.Color) {
	basic = []color.Color{
		black,       // 0 black
		p.err,       // 1 red
		p.ok,        // 2 green
		p.warn,      // 3 yellow
		set.blue,    // 4 blue
		set.magenta, // 5 magenta
		p.accent,    // 6 cyan: the tie accent
		white,       // 7 white
	}
	bright = []color.Color{
		brightBlack,   // 8 bright black: grey comments
		set.hiRed,     // 9
		set.hiGreen,   // 10
		set.hiYellow,  // 11
		set.hiBlue,    // 12
		set.hiMagenta, // 13
		set.hiCyan,    // 14
		set.hiWhite,   // 15
	}
	return basic, bright
}
