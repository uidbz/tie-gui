package tieconfig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/uidbz/conf"
	"github.com/uidbz/tie/client"
)

func walk(o fyne.CanvasObject, fn func(fyne.CanvasObject)) {
	fn(o)
	if c, ok := o.(*fyne.Container); ok {
		for _, ch := range c.Objects {
			walk(ch, fn)
		}
	}
	if s, ok := o.(*container.Scroll); ok {
		walk(s.Content, fn)
	}
}

// twoCollectionConfig returns a config with "images" and "audio" collections
// on distinct triplestores, defaulting to "images".
func twoCollectionConfig() client.Config {
	return client.Config{
		Namespace:        "Collections",
		TripleStoreURL:   "http://images:1161",
		DefaultFileHosts: []string{"default"},
		FileHosts: map[string]client.FileHost{
			"default": {URL: "http://images:1162"},
		},
		DefaultCollection: "images",
		Collections: map[string]client.CollectionEntry{
			"images": {Namespace: "Collections", Collection: "images", FileHosts: []string{"default"}},
			"audio":  {Namespace: "Collections", Collection: "audio", TripleStoreURL: "http://audio:1161", FileHosts: []string{"default"}},
		},
	}
}

func TestAppCollection(t *testing.T) {
	cfg := twoCollectionConfig()
	for _, tc := range []struct {
		name       string
		stored     string
		appDefault string
		want       string
	}{
		{"stored entry wins", "audio", "images", "audio"},
		{"stale stored falls back to app default", "gone", "audio", "audio"},
		{"no stored binds the app's own profile", "", "audio", "audio"},
		{"no app default entry falls back to file default", "", "videos", "images"},
		{"nothing resolves to file default", "", "", "images"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := AppCollection(cfg, tc.stored, tc.appDefault); got != tc.want {
				t.Fatalf("AppCollection(%q, %q) = %q, want %q", tc.stored, tc.appDefault, got, tc.want)
			}
		})
	}
}

// TestEditorSelectFiresOnSelect verifies that picking a collection in the
// dropdown fires onSelect (so the app can switch its client immediately)
// without writing the tie file.
func TestEditorSelectFiresOnSelect(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := conf.WriteConfig(path, twoCollectionConfig()); err != nil {
		t.Fatal(err)
	}
	loaded, err := client.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}

	var selected []string
	editor := Editor(loaded, path, "images", func(name string) { selected = append(selected, name) }, nil)

	test.NewApp()
	w := test.NewWindow(editor)
	defer w.Close()

	var dropdown *widget.Select
	walk(editor, func(o fyne.CanvasObject) {
		if s, ok := o.(*widget.Select); ok {
			dropdown = s
		}
	})
	if dropdown == nil {
		t.Fatal("dropdown not found")
	}
	if dropdown.Selected != "images" {
		t.Fatalf("preselected = %q, want images (the active collection)", dropdown.Selected)
	}

	dropdown.SetSelected("audio") // a user pick fires OnChanged
	if len(selected) != 1 || selected[0] != "audio" {
		t.Fatalf("onSelect calls = %v, want [audio]", selected)
	}

	// No file write on select: the disk config still defaults to images.
	reloaded, err := client.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.DefaultCollection != "images" {
		t.Fatalf("file DefaultCollection = %q after select, want images (no write)", reloaded.DefaultCollection)
	}
}

// TestEditorApplySwitchesCollection verifies Apply writes the applied
// collection to the tie file (as DefaultCollection) without double-firing
// onSelect, and that a client built from the saved config binds it.
func TestEditorApplySwitchesCollection(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := conf.WriteConfig(path, twoCollectionConfig()); err != nil {
		t.Fatal(err)
	}
	loaded, err := client.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}

	var selected []string
	var saved client.Config
	applied := false
	editor := Editor(loaded, path, "images",
		func(name string) { selected = append(selected, name) },
		func(c client.Config) { saved = c; applied = true })

	test.NewApp()
	w := test.NewWindow(editor)
	defer w.Close()

	var dropdown *widget.Select
	var applyBtn *widget.Button
	walk(editor, func(o fyne.CanvasObject) {
		switch w := o.(type) {
		case *widget.Select:
			dropdown = w
		case *widget.Button:
			if w.Text == "Apply connection" {
				applyBtn = w
			}
		}
	})
	if dropdown == nil || applyBtn == nil {
		t.Fatalf("widgets not found: dropdown=%v apply=%v", dropdown, applyBtn)
	}

	dropdown.SetSelected("audio")
	applyBtn.OnTapped()
	if !applied {
		t.Fatal("onApply never fired")
	}
	if len(selected) != 1 {
		t.Fatalf("onSelect fired %v; Apply's internal SetSelected must not re-fire", selected)
	}
	if saved.DefaultCollection != "audio" {
		t.Fatalf("saved.DefaultCollection = %q, want audio", saved.DefaultCollection)
	}

	// The written file must carry the switch so a restart keeps it.
	reloaded, err := client.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.DefaultCollection != "audio" {
		t.Fatalf("reloaded DefaultCollection = %q, want audio", reloaded.DefaultCollection)
	}
	if _, ok := reloaded.Collections["images"]; !ok {
		t.Fatal("reloaded config lost the images collection")
	}

	// The live client must bind the audio collection's triplestore.
	tc := client.NewTieClientFor(saved, saved.DefaultCollection)
	if info := tc.CollectionInfo(); info.CollectionId != "audio" {
		t.Fatalf("client bound collection = %q, want audio", info.CollectionId)
	}
}

// TestEditorWithReloadSwitchesConfigAndSavePath verifies that importing
// another tie config repopulates the form and makes the next Apply write to
// the new file path instead of the one the editor was built with.
func TestEditorWithReloadSwitchesConfigAndSavePath(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.toml")
	second := filepath.Join(dir, "second.toml")

	cfg1 := twoCollectionConfig()
	cfg2 := client.Config{
		Namespace:         "Collections",
		TripleStoreURL:    "http://music:1161",
		DefaultFileHosts:  []string{"default"},
		FileHosts:         map[string]client.FileHost{"default": {URL: "http://music:1162"}},
		DefaultCollection: "music",
		Collections: map[string]client.CollectionEntry{
			"music": {Namespace: "Collections", Collection: "music", TripleStoreURL: "http://music:1161", FileHosts: []string{"default"}},
		},
	}

	savePath := first
	editor, reload := EditorWithReload(cfg1, func() string { return savePath }, "images", nil, nil)
	test.NewApp()
	w := test.NewWindow(editor)
	defer w.Close()

	savePath = second
	reload(cfg2, "music")

	var dropdown *widget.Select
	walk(editor, func(o fyne.CanvasObject) {
		if s, ok := o.(*widget.Select); ok {
			dropdown = s
		}
	})
	if dropdown == nil {
		t.Fatal("dropdown not found")
	}
	if len(dropdown.Options) != 1 || dropdown.Options[0] != "music" {
		t.Fatalf("dropdown options after reload = %v, want [music]", dropdown.Options)
	}

	var applyBtn *widget.Button
	walk(editor, func(o fyne.CanvasObject) {
		if b, ok := o.(*widget.Button); ok && b.Text == "Apply connection" {
			applyBtn = b
		}
	})
	if applyBtn == nil {
		t.Fatal("Apply button not found")
	}
	applyBtn.OnTapped()

	reloaded, err := client.LoadConfig(second)
	if err != nil {
		t.Fatalf("second config was not written: %v", err)
	}
	if reloaded.DefaultCollection != "music" {
		t.Fatalf("saved DefaultCollection = %q, want music", reloaded.DefaultCollection)
	}
	if _, ok := reloaded.Collections["music"]; !ok {
		t.Fatal("saved second config lost the music collection")
	}
	if got := reloaded.Collections["music"].TripleStoreURL; got != "http://music:1161" {
		t.Fatalf("saved music triplestore URL = %q, want http://music:1161", got)
	}
}

// TestLoadFileReportsErrors verifies the strict loader used by config import:
// a good file loads, while a missing or malformed path is an error instead of
// a silent fallback to the built-in default.
func TestLoadFileReportsErrors(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.toml")
	if err := conf.WriteConfig(good, twoCollectionConfig()); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadFile(good)
	if err != nil {
		t.Fatalf("LoadFile(good): %v", err)
	}
	if cfg.DefaultCollection != "images" {
		t.Fatalf("LoadFile(good).DefaultCollection = %q, want images", cfg.DefaultCollection)
	}

	if _, err := LoadFile(filepath.Join(dir, "missing.toml")); err == nil {
		t.Fatal("LoadFile(missing) succeeded, want an error")
	}
	if _, err := LoadFile(""); err == nil {
		t.Fatal("LoadFile(empty) succeeded, want an error")
	}
	bad := filepath.Join(dir, "bad.toml")
	if err := os.WriteFile(bad, []byte("not = [valid toml"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFile(bad); err == nil {
		t.Fatal("LoadFile(broken TOML) succeeded, want an error")
	}
}

func TestEnsureCollectionsCopiesTopLevel(t *testing.T) {
	cfg := client.Config{
		TripleStoreURL:     "http://ts:1161",
		Namespace:          "NS",
		Collection:         "Main",
		Username:           "user",
		Password:           "pass",
		WebserviceInsecure: true,
		DefaultFileHosts:   []string{"host"},
		FileHosts:          map[string]client.FileHost{"host": {URL: "http://host:1162"}},
	}
	ensureCollections(&cfg)

	e, ok := cfg.Collections["Main"]
	if !ok {
		t.Fatalf("synthesized collections = %+v, want Main", cfg.Collections)
	}
	if e.TripleStoreURL != "http://ts:1161" || e.Namespace != "NS" || e.Username != "user" ||
		e.Password != "pass" || !e.Insecure || len(e.FileHosts) != 1 {
		t.Fatalf("synthesized entry lost top-level fallbacks: %+v", e)
	}
}

func TestEditorShowsEffectiveTarget(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	cfg := twoCollectionConfig()
	// Leave the audio entry's URL and namespace empty so they inherit the
	// top-level values; the form's raw fields would look blank.
	cfg.Collections["audio"] = client.CollectionEntry{
		Collection: "audio",
		FileHosts:  []string{"default"},
	}
	if err := conf.WriteConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := client.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}

	editor := Editor(loaded, path, "audio", nil, nil)
	test.NewApp()
	w := test.NewWindow(editor)
	defer w.Close()

	var target *widget.Label
	walk(editor, func(o fyne.CanvasObject) {
		if label, ok := o.(*widget.Label); ok && strings.HasPrefix(label.Text, "Effective:") {
			target = label
		}
	})
	if target == nil {
		t.Fatal("effective target label not found")
	}
	for _, want := range []string{"http://images:1161", `namespace "Collections"`, `collection "audio"`} {
		if !strings.Contains(target.Text, want) {
			t.Fatalf("target label = %q, want it to contain %q", target.Text, want)
		}
	}
}

func TestTargetSummaryWarnsAboutDirectFile(t *testing.T) {
	got := targetSummary(client.Config{
		TripleStoreURL:  "http://ts:1161",
		TripleStoreFile: "/tmp/images.tie",
	}, "")
	for _, want := range []string{"local file", "/tmp/images.tie", "ignored"} {
		if !strings.Contains(got, want) {
			t.Fatalf("targetSummary = %q, want it to contain %q", got, want)
		}
	}
}
