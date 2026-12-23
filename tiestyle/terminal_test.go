package tiestyle

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
)

func TestTerminalPaletteShape(t *testing.T) {
	for _, v := range []fyne.ThemeVariant{theme.VariantDark, theme.VariantLight} {
		basic, bright := resolveTerminalPalette(v)
		if len(basic) != 8 || len(bright) != 8 {
			t.Fatalf("variant %v: palette lengths %d/%d, want 8/8", v, len(basic), len(bright))
		}
		for i, c := range append(append([]color.Color{}, basic...), bright...) {
			if c == nil {
				t.Errorf("variant %v: palette entry %d is nil", v, i)
			}
		}
	}

	darkBasic, _ := resolveTerminalPalette(theme.VariantDark)
	lightBasic, _ := resolveTerminalPalette(theme.VariantLight)
	for i := range darkBasic {
		if darkBasic[i] == lightBasic[i] {
			t.Errorf("entry %d: same color in both variants", i)
		}
	}
}

// TestTerminalPaletteContrast keeps every terminal color legible on the
// matching background - the point of the palette is that prompts and ls stay
// readable, unlike the terminal library's VGA blue on the dark background.
func TestTerminalPaletteContrast(t *testing.T) {
	th := &Theme{base: theme.DefaultTheme()}
	for _, v := range []fyne.ThemeVariant{theme.VariantDark, theme.VariantLight} {
		bg := th.Color(theme.ColorNameBackground, v)
		basic, bright := resolveTerminalPalette(v)
		// Entry 0 ("black") is deliberately near the background, as in every
		// dark scheme (and inverted on light); it is mostly used as a
		// background colour, not text.
		for i, c := range append(append([]color.Color{}, basic...), bright...) {
			if i == 0 {
				continue
			}
			if got := contrastRatio(c, bg); got < 3 {
				t.Errorf("variant %v: entry %d contrast %.2f < 3", v, i, got)
			}
		}
		// The specific regressions: ANSI blue (ls directories, prompt path)
		// and green (prompt user@host) must clear normal text contrast.
		if got := contrastRatio(basic[4], bg); got < 4.5 {
			t.Errorf("variant %v: blue contrast %.2f < 4.5", v, got)
		}
		if got := contrastRatio(basic[2], bg); got < 4.5 {
			t.Errorf("variant %v: green contrast %.2f < 4.5", v, got)
		}
	}
}

func TestTerminalColorsFollowsForcedMode(t *testing.T) {
	// An app-level forced mode (without TIE_THEME) follows the installed theme.
	t.Setenv("TIE_THEME", "")
	testApp := test.NewApp()
	ApplyMode(testApp, ModeLight)
	basic, _ := TerminalColors()
	accent := color.NRGBA{R: 0x0f, G: 0x76, B: 0x6e, A: 0xff} // lightPalette accent
	if basic[6] != color.Color(accent) {
		t.Errorf("forced light cyan = %v, want the light accent %v", basic[6], accent)
	}

	t.Setenv("TIE_THEME", "dark")
	basic, _ = TerminalColors()
	accent = color.NRGBA{R: 0x2d, G: 0xd4, B: 0xbf, A: 0xff} // darkPalette accent
	if basic[6] != color.Color(accent) {
		t.Errorf("forced dark cyan = %v, want the dark accent %v", basic[6], accent)
	}
}
