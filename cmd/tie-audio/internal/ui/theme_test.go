package ui

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/config"
	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/data"
	"github.com/uidbz/tie-gui/tiestyle"
)

func TestSetThemePreference(t *testing.T) {
	newTestApp(t)
	t.Setenv("FILESDIR", t.TempDir())
	t.Setenv("TIE_THEME", "")
	tiestyle.Apply(fyne.CurrentApp())

	w := test.NewWindow(nil)
	a := &App{win: w}
	a.setSession(&data.Session{Cfg: config.Default()})

	a.SetThemePreference(config.ThemeLight)
	if got := a.session.Cfg.Theme; got != config.ThemeLight {
		t.Fatalf("config theme = %q, want light", got)
	}
	loaded, _ := config.Load()
	if loaded.Theme != config.ThemeLight {
		t.Fatalf("saved theme = %q, want light", loaded.Theme)
	}
	want := color.NRGBAModel.Convert(tiestyle.NewForMode(tiestyle.ModeLight).Color(theme.ColorNameBackground, theme.VariantDark))
	if got := color.NRGBAModel.Convert(theme.Color(theme.ColorNameBackground)); got != want {
		t.Errorf("background after light = %v, want %v", got, want)
	}

	a.SetThemePreference(config.ThemeDark)
	want = color.NRGBAModel.Convert(tiestyle.NewForMode(tiestyle.ModeDark).Color(theme.ColorNameBackground, theme.VariantLight))
	if got := color.NRGBAModel.Convert(theme.Color(theme.ColorNameBackground)); got != want {
		t.Errorf("background after dark = %v, want %v", got, want)
	}
}
