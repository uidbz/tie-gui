package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/uidbz/tie/client"

	"github.com/uidbz/fynerisor/browser"
	"github.com/uidbz/fynerisor/gui/scene3"
	"github.com/uidbz/fynerisor/gui/scene3/hostkit"
	"github.com/uidbz/fynerisor/gui/scene3/hostkit/hosttest"
	"github.com/uidbz/fynerisor/scene"
	"github.com/uidbz/fynerisor/scene/handlers"
	tiestore "github.com/uidbz/fynerisor/scene/store/tie"
)

func TestWrapHome(t *testing.T) {
	if got := wrapHome("scenes/home"); got != "tie:/scenes/home" {
		t.Fatalf("wrapHome = %q", got)
	}
	if got := wrapHome("/scenes/home"); got != "tie:/scenes/home" {
		t.Fatalf("wrapHome absolute = %q", got)
	}
	if got := wrapHome("tie:/scenes/home"); got != "tie:/scenes/home" {
		t.Fatalf("wrapHome kept = %q", got)
	}
}

func TestEnsureHomeScene(t *testing.T) {
	cfg := client.TestingConfig()
	cfg.Username = "defaultuser"
	cfg.Password = "defaultpassword"
	tc := client.NewTieClient(cfg)
	tc.SetTimeout(2 * time.Second)
	if _, err := tc.ServerVersion(); err != nil {
		t.Skipf("tie test environment not running: %v", err)
	}
	store := tiestore.New(tc)
	home := fmt.Sprintf("tie:/fynerisor-browser-tests/%d/home", time.Now().UnixNano())
	ctx := context.Background()
	if err := ensureHomeScene(ctx, store, home); err != nil {
		t.Fatal(err)
	}
	snap, err := store.Load(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := scene.Decode(snap.Data)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Title == "" || doc.Count() < 3 {
		t.Fatalf("welcome scene looks empty: %+v", doc)
	}
}

func TestRenderHomeScene(t *testing.T) {
	cfg := client.TestingConfig()
	cfg.Username = "defaultuser"
	cfg.Password = "defaultpassword"
	tc := client.NewTieClient(cfg)
	tc.SetTimeout(2 * time.Second)
	if _, err := tc.ServerVersion(); err != nil {
		t.Skipf("tie test environment not running: %v", err)
	}
	store := tiestore.New(tc)
	home := fmt.Sprintf("tie:/fynerisor-browser-tests/%d/browser-home", time.Now().UnixNano())
	if err := ensureHomeScene(context.Background(), store, home); err != nil {
		t.Fatal(err)
	}
	a := test.NewApp()
	defer a.Quit()
	w := test.NewWindow(nil)
	w.Resize(fyne.NewSize(900, 600))
	tb := newTieBrowser(a, w, tc, store)
	tb.setHome(home)
	page := waitSceneInit(t, tb)
	obj, ok := page.View().LiveObject("title")
	if !ok {
		t.Fatal("welcome scene has no live title label")
	}
	if got := obj.(*widget.Label).Text; got != "tie-browser" {
		t.Fatalf("welcome title = %q", got)
	}
}

// waitSceneInit waits for the navigation goroutine to mount a scene and its
// v3 init entry point to finish.
func waitSceneInit(t *testing.T, tb *TieBrowser) *scene3.Page {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		page, done := tb.currentScene()
		if page != nil && done != nil {
			select {
			case <-done:
				return page
			default:
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("scene did not finish init (page=%v)", tb.browser.CurrentPage())
	return nil
}

// TestRenderSceneShowsContentWithoutScript is the end-to-end regression for
// the blank page: the data-only scene must be on screen before (and even if)
// the sidecar script fails, and its nodes must actually paint.
func TestRenderSceneShowsContentWithoutScript(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	w := test.NewWindow(nil)
	w.Resize(fyne.NewSize(400, 300))

	cfg := client.TestingConfig()
	tc := client.NewTieClient(cfg) // no request: rendering must not need the server
	store := tiestore.New(tc)
	tb := newTieBrowser(a, w, tc, store)

	doc := &scene.Document{
		Format: scene.Format,
		Root: &scene.Node{
			ID: "root", Type: "free",
			Props: map[string]any{"designW": 100.0, "designH": 100.0, "scale": "none", "letterbox": "#000000"},
			Children: []*scene.Node{{
				ID: "box", Type: "rect", Place: scene.Place{X: 10, Y: 10, W: 40, H: 40},
				Props: map[string]any{"fill": "#ff0000"},
			}},
		},
	}
	body, err := scene.Encode(doc)
	if err != nil {
		t.Fatal(err)
	}
	p := &browser.Page{
		URL: "tie:/scenes/test", Kind: browser.KindScene, Body: body, Version: "v1",
		Writable: true, ScriptErr: errors.New("broken sidecar"),
	}
	if err := tb.renderScene(tb.browser, p); err != nil {
		t.Fatal(err)
	}
	waitSceneInit(t, tb)
	if len(tb.window.GetContentContainer().Objects) == 0 {
		t.Fatal("render failed but left no content")
	}
	capable, ok := w.Canvas().(interface{ Capture() image.Image })
	if !ok {
		t.Skip("test canvas has no Capture")
	}
	img := capable.Capture()
	bounds := img.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			if r > 0xc000 && g < 0x4000 && b < 0x4000 {
				return // the red node painted somewhere in the page area
			}
		}
	}
	t.Fatal("scene node painted no pixels")
}

// TestRenderSceneRunsV3Script drives a real v3 sidecar: init's data action
// must land on the live label after the page is mounted.
func TestRenderSceneRunsV3Script(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	w := test.NewWindow(nil)
	w.Resize(fyne.NewSize(400, 300))

	cfg := client.TestingConfig()
	tc := client.NewTieClient(cfg)
	tb := newTieBrowser(a, w, tc, tiestore.New(tc))

	doc := &scene.Document{
		Format: scene.Format,
		Root: &scene.Node{
			ID: "root", Type: "vbox",
			Children: []*scene.Node{
				{ID: "title", Type: "label", Props: map[string]any{"text": "before"}},
				{ID: "go", Type: "button", Props: map[string]any{"text": "Go"},
					On: map[string][]scene.Action{
						"tapped": {{Do: "call", Handler: "on_go"}},
					}},
			},
		},
	}
	body, err := scene.Encode(doc)
	if err != nil {
		t.Fatal(err)
	}
	script := []byte(`
export const init = (doc: Doc, state: State): Outcome => ({
    state: {count: 0},
    actions: [{do: "set", node: "title", prop: "text", value: "count 0"}]
});

export const on_go = (doc: Doc, state: State, ev: Event): Outcome => ({
    state: {count: state.count + 1},
    actions: [{do: "set", node: "title", prop: "text", value: "count " + string(state.count + 1)}]
});
`)
	p := &browser.Page{
		URL: "tie:/scenes/test", Kind: browser.KindScene, Body: body, Version: "v1",
		Writable: true, Script: script,
	}
	if err := tb.renderScene(tb.browser, p); err != nil {
		t.Fatal(err)
	}
	page := waitSceneInit(t, tb)
	obj, ok := page.View().LiveObject("title")
	if !ok {
		t.Fatal("no live title label")
	}
	if got := obj.(*widget.Label).Text; got != "count 0" {
		t.Fatalf("title = %q, want the v3 init action result", got)
	}

	// The document's own call action must reach the exported v3 entry point,
	// and the host-owned state must survive between runs.
	button, ok := page.View().LiveObject("go")
	if !ok {
		t.Fatal("no live Go button")
	}
	test.Tap(button.(*widget.Button))
	page.Flush()
	if got := obj.(*widget.Label).Text; got != "count 1" {
		t.Fatalf("title = %q after tap, want the v3 handler result", got)
	}
	state, _ := page.State().(map[string]any)
	if got := fmt.Sprint(state["count"]); got != "1" {
		t.Fatalf("state = %#v, want count 1", page.State())
	}
}

// TestRenderSceneItemAndHoverEvents covers the v2-parity event kinds from the
// tie component and hotspot surfaces: item payloads and pointer positions
// reach the v3 entry point.
func TestRenderSceneItemAndHoverEvents(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	w := test.NewWindow(nil)
	w.Resize(fyne.NewSize(400, 300))

	cfg := client.TestingConfig()
	tc := client.NewTieClient(cfg)
	tb := newTieBrowser(a, w, tc, tiestore.New(tc))

	doc := &scene.Document{
		Format: scene.Format,
		Root: &scene.Node{
			ID: "root", Type: "vbox",
			Children: []*scene.Node{{
				ID: "echo", Type: "label", Props: map[string]any{"text": "-"},
			}},
		},
	}
	body, err := scene.Encode(doc)
	if err != nil {
		t.Fatal(err)
	}
	script := []byte(`
export const onItem = (doc: Doc, state: State, ev: Event): Outcome => ({
    state: state,
    actions: [{do: "set", node: "echo", prop: "text",
               value: "item:" + string(ev.item ?? "")}]
});

export const onHover = (doc: Doc, state: State, ev: Event): Outcome => ({
    state: state,
    actions: [{do: "set", node: "echo", prop: "text",
               value: "hover:" + string(ev.x ?? 0)}]
});
`)
	p := &browser.Page{
		URL: "tie:/scenes/test", Kind: browser.KindScene, Body: body, Version: "v1",
		Writable: true, Script: script,
	}
	if err := tb.renderScene(tb.browser, p); err != nil {
		t.Fatal(err)
	}
	page := waitSceneInit(t, tb)
	obj, ok := page.View().LiveObject("echo")
	if !ok {
		t.Fatal("no live echo label")
	}
	echo := obj.(*widget.Label)

	page.Call("onItem", map[string]any{
		"id": "gallery", "event": "itemTapped", "item": "hash123", "value": "Photo",
	})
	page.Flush()
	if echo.Text != "item:hash123" {
		t.Fatalf("echo = %q after itemTapped, want item:hash123", echo.Text)
	}

	page.Call("onHover", map[string]any{
		"id": "door", "event": "hoverIn", "x": float32(12.5), "y": float32(3),
	})
	page.Flush()
	if echo.Text != "hover:12.5" {
		t.Fatalf("echo = %q after hoverIn, want hover:12.5", echo.Text)
	}
}

// TestRenderSceneBindings covers the ${...} property bindings: they resolve
// against the v3 state after init and after every handler.
func TestRenderSceneBindings(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	w := test.NewWindow(nil)
	w.Resize(fyne.NewSize(400, 300))

	cfg := client.TestingConfig()
	tc := client.NewTieClient(cfg)
	tb := newTieBrowser(a, w, tc, tiestore.New(tc))

	doc := &scene.Document{
		Format: scene.Format,
		Root: &scene.Node{
			ID: "root", Type: "vbox",
			Children: []*scene.Node{{
				ID: "count", Type: "label",
				Props: map[string]any{"text": "count: ${count}"},
			}},
		},
	}
	body, err := scene.Encode(doc)
	if err != nil {
		t.Fatal(err)
	}
	script := []byte(`
export const init = (doc: Doc, state: State): Outcome => ({
    state: {count: 1},
    actions: []
});

export const inc = (doc: Doc, state: State, ev: Event): Outcome => ({
    state: {count: state.count + 1},
    actions: []
});
`)
	p := &browser.Page{
		URL: "tie:/scenes/test", Kind: browser.KindScene, Body: body, Version: "v1",
		Writable: true, Script: script,
	}
	if err := tb.renderScene(tb.browser, p); err != nil {
		t.Fatal(err)
	}
	page := waitSceneInit(t, tb)
	obj, ok := page.View().LiveObject("count")
	if !ok {
		t.Fatal("no live count label")
	}
	label := obj.(*widget.Label)
	if label.Text != "count: 1" {
		t.Fatalf("label = %q after init", label.Text)
	}
	page.Call("inc", map[string]any{"id": "root", "event": "tapped"})
	page.Flush()
	if label.Text != "count: 2" {
		t.Fatalf("label = %q after inc", label.Text)
	}
}

// TestRenderSceneHelpers covers the scene.parse/encode/new host functions.
func TestRenderSceneHelpers(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	w := test.NewWindow(nil)
	w.Resize(fyne.NewSize(400, 300))

	cfg := client.TestingConfig()
	tc := client.NewTieClient(cfg)
	tb := newTieBrowser(a, w, tc, tiestore.New(tc))

	doc := &scene.Document{
		Format: scene.Format,
		Root: &scene.Node{
			ID: "root", Type: "vbox",
			Children: []*scene.Node{{
				ID: "echo", Type: "label", Props: map[string]any{"text": "-"},
			}},
		},
	}
	body, err := scene.Encode(doc)
	if err != nil {
		t.Fatal(err)
	}
	script := []byte(`
export const probe = (doc: Doc, state: State): Outcome => {
    const blank = scene.new();
    const text = scene.encode(blank);
    const parsed = scene.parse(text);
    ({state: state, actions: [{do: "set", node: "echo", prop: "text",
      value: parsed.title ?? "none"}]})
};
`)
	p := &browser.Page{
		URL: "tie:/scenes/test", Kind: browser.KindScene, Body: body, Version: "v1",
		Writable: true, Script: script,
	}
	if err := tb.renderScene(tb.browser, p); err != nil {
		t.Fatal(err)
	}
	page := waitSceneInit(t, tb)
	page.Call("probe", map[string]any{"id": "root", "event": "tapped"})
	page.Flush()
	obj, ok := page.View().LiveObject("echo")
	if !ok {
		t.Fatal("no live echo label")
	}
	if got := obj.(*widget.Label).Text; got != "Untitled scene" {
		t.Fatalf("echo = %q, want the scene.new/encode/parse round trip", got)
	}
}

// TestRenderSceneRejectsV2Script pins the migration contract: a v2 page
// script is not executed. The page renders data-only and the v2 text never
// reaches the widget.
func TestRenderSceneRejectsV2Script(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	w := test.NewWindow(nil)
	w.Resize(fyne.NewSize(400, 300))

	cfg := client.TestingConfig()
	tc := client.NewTieClient(cfg)
	tb := newTieBrowser(a, w, tc, tiestore.New(tc))

	doc := &scene.Document{
		Format: scene.Format,
		Root: &scene.Node{
			ID: "root", Type: "vbox",
			Children: []*scene.Node{{
				ID: "title", Type: "label", Props: map[string]any{"text": "data only"},
			}},
		},
	}
	body, err := scene.Encode(doc)
	if err != nil {
		t.Fatal(err)
	}
	script := []byte(`
let on_title_tapped = (evt) => {
    page.Node("title").SetText("v2 ran")
}
page.Bind({on_title_tapped})
`)
	p := &browser.Page{
		URL: "tie:/scenes/test", Kind: browser.KindScene, Body: body, Version: "v1",
		Writable: true, Script: script,
	}
	if err := tb.renderScene(tb.browser, p); err != nil {
		t.Fatal(err)
	}
	page := waitSceneInit(t, tb)
	obj, ok := page.View().LiveObject("title")
	if !ok {
		t.Fatal("no live title label")
	}
	if got := obj.(*widget.Label).Text; got != "data only" {
		t.Fatalf("title = %q; a v2 script must not run", got)
	}
	if entries := page.Entries(); len(entries) != 1 || entries[0].Name != "_noop" {
		t.Fatalf("fallback entries = %v, want the data-only program", entries)
	}
}

func TestFillV3Handlers(t *testing.T) {
	doc := &scene.Document{
		Format: scene.Format,
		Root: &scene.Node{ID: "root", Type: "vbox", Children: []*scene.Node{
			{ID: "table-cell", Type: "label", On: map[string][]scene.Action{
				"tapped": {{Do: "call"}},
			}},
			{ID: "table", Type: "table", On: map[string][]scene.Action{
				"cellTapped": {{Do: "call"}, {Do: "call", Handler: "custom"}},
			}},
		}},
	}
	names, changed := handlers.V3FillHandlers(doc)
	if !changed {
		t.Fatal("expected unnamed call actions to be named")
	}
	want := []string{"on_table_cell_tapped", "on_table_cell_tapped_2", "custom"}
	if len(names) != len(want) {
		t.Fatalf("names = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("names = %v, want %v", names, want)
		}
	}
	if got := doc.Root.Children[0].On["tapped"][0].Handler; got != "on_table_cell_tapped" {
		t.Errorf("first handler = %q", got)
	}
	if got := doc.Root.Children[1].On["cellTapped"][0].Handler; got != "on_table_cell_tapped_2" {
		t.Errorf("collision handler = %q", got)
	}
	if got := handlers.HandlerName("table", "cellTapped"); got != "on_table_cell_tapped" {
		t.Errorf("v3HandlerName = %q", got)
	}
}

func TestEnsureV3Stubs(t *testing.T) {
	src := handlers.V3HandlerStub("on_a_tapped")
	out, added := handlers.V3EnsureStubs(src, []string{"on_a_tapped", "on_b_tapped"})
	if !added {
		t.Fatal("expected a missing handler stub")
	}
	if !handlers.V3HasExport(out, "on_a_tapped") || !handlers.V3HasExport(out, "on_b_tapped") {
		t.Fatalf("stubs missing:\n%s", out)
	}
	if strings.Count(out, "export const on_a_tapped") != 1 {
		t.Fatalf("existing handler duplicated:\n%s", out)
	}
	if _, added := handlers.V3EnsureStubs(out, []string{"on_a_tapped", "on_b_tapped"}); added {
		t.Fatal("second pass added a stub for an existing handler")
	}

	// The generated stubs must compile against the host's v3 contract.
	a := test.NewApp()
	defer a.Quit()
	page, err := scene3.New([]byte(`{"format":"fynerisor.scene/1","root":{"id":"root","type":"label"}}`),
		out, scene3.Config{
			Version: hostkit.DefaultKernelVersion, StateText: hostkit.DefaultStateText,
			InitialState: map[string]any{},
		})
	if err != nil {
		t.Fatalf("generated stubs do not compile: %v", err)
	}
	page.Close()
}

func TestIsV3Sidecar(t *testing.T) {
	cases := []struct {
		src  string
		want bool
	}{
		{"", true},
		{"// scratch\n", true},
		{"export const init = (doc: Doc, state: State): Outcome => ({state: state, actions: []});", true},
		{"let n = 0\npage.Bind({})\n", false},
		{"page.Node(\"title\").SetText(\"x\")\n", false},
	}
	for _, c := range cases {
		if got := handlers.V3IsSidecar(c.src); got != c.want {
			t.Errorf("isV3Sidecar(%q) = %v, want %v", c.src, got, c.want)
		}
	}
}

func TestSplitQuery(t *testing.T) {
	include, exclude := splitQuery("family 2014 -private -draft")
	if len(include) != 2 || include[0] != "family" || include[1] != "2014" {
		t.Fatalf("include = %v", include)
	}
	if len(exclude) != 2 || exclude[0] != "private" || exclude[1] != "draft" {
		t.Fatalf("exclude = %v", exclude)
	}
}

// TestHostkitConformance runs the shared host contract through the real
// tie-browser renderScene path.
func TestHostkitConformance(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	w := test.NewWindow(nil)
	w.Resize(fyne.NewSize(480, 320))

	cfg := client.TestingConfig()
	tc := client.NewTieClient(cfg)
	tb := newTieBrowser(a, w, tc, tiestore.New(tc))

	hosttest.Run(t, tb.openSceneForTest)
}
