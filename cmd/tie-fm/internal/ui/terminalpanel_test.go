package ui

import (
	"runtime"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"

	"github.com/fyne-io/terminal"
)

func TestShellQuote(t *testing.T) {
	cases := map[string]string{
		"/home/user/music": "'/home/user/music'",
		"/tmp/with space":  "'/tmp/with space'",
		"/tmp/it's here":   `'/tmp/it'\''s here'`,
		"/tmp/a'b'c":       `'/tmp/a'\''b'\''c'`,
	}
	for in, want := range cases {
		if got := shellQuote(in); got != want {
			t.Errorf("shellQuote(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCdCommand(t *testing.T) {
	got := cdCommand("/tmp/with space")
	if runtime.GOOS == "windows" {
		if !strings.HasPrefix(got, `cd "`) {
			t.Fatalf("windows cd command = %q", got)
		}
		return
	}
	want := "\x15cd -- '/tmp/with space'\r"
	if got != want {
		t.Fatalf("cdCommand = %q, want %q", got, want)
	}
}

// TestTerminalPanelFollowOnlyLocal checks the drawer ignores remote schemes
// and relative paths, and records local pane directories.
func TestTerminalPanelFollowOnlyLocal(t *testing.T) {
	test.NewApp()
	p := NewTerminalPanel(nil, "/tmp")
	if p.dir != "/tmp" {
		t.Fatalf("initial dir = %q, want /tmp", p.dir)
	}

	p.Follow("tie:/music")
	if p.dir != "/tmp" {
		t.Fatalf("tie path changed terminal dir to %q", p.dir)
	}
	p.Follow("relative/path")
	if p.dir != "/tmp" {
		t.Fatalf("relative path changed terminal dir to %q", p.dir)
	}

	p.Follow("/var/log")
	if p.dir != "/var/log" {
		t.Fatalf("local path dir = %q, want /var/log", p.dir)
	}
}

// TestTerminalPanelFollowSendsCD checks a visible, running shell is moved with
// a cd command rather than restarted.
func TestTerminalPanelFollowSendsCD(t *testing.T) {
	test.NewApp()
	p := NewTerminalPanel(nil, "/tmp")
	p.term = &terminalWidget{Terminal: terminal.New()}
	p.running = true
	p.ready = true
	p.visible = true

	p.Follow("/var")
	if p.shellDir != "/var" {
		t.Fatalf("shellDir = %q, want /var", p.shellDir)
	}

	// Same directory again: no second cd (the recorded state is unchanged).
	p.Follow("/var")
	if p.shellDir != "/var" {
		t.Fatalf("shellDir after repeat = %q, want /var", p.shellDir)
	}
}

// TestTerminalPanelHide checks hiding calls the relayout/focus hook.
func TestTerminalPanelHide(t *testing.T) {
	test.NewApp()
	p := NewTerminalPanel(nil, "/tmp")
	p.visible = true
	p.content.Show()

	hidden := false
	p.SetOnHidden(func() { hidden = true })
	p.Hide()

	if p.Visible() || p.content.Visible() {
		t.Fatal("panel stayed visible after Hide")
	}
	if !hidden {
		t.Fatal("onHidden hook was not called")
	}
	p.Hide() // idempotent
	if !hidden {
		t.Fatal("unexpected hook state")
	}
}

// TestTerminalWidgetF4 checks the terminal wrapper intercepts F4 before the
// shell receives it, closing the drawer.
func TestTerminalWidgetF4(t *testing.T) {
	test.NewApp()
	p := NewTerminalPanel(nil, "/tmp")
	p.visible = true
	p.content.Show()
	hidden := false
	p.SetOnHidden(func() { hidden = true })

	win := test.NewWindow(nil)
	defer win.Close()
	w := &terminalWidget{Terminal: terminal.New(), win: win, onKey: p.handleKey}
	win.SetContent(container.NewStack(w))
	win.Resize(fyne.NewSize(600, terminalHeight))

	w.TypedKey(&fyne.KeyEvent{Name: fyne.KeyF4})
	if !hidden {
		t.Fatal("F4 in the terminal did not close the drawer")
	}

	// A click must leave the wrapper (not the embedded terminal) focused:
	// otherwise the next F4 would be sent to the shell as an escape sequence.
	win.Canvas().Focus(w)
	w.MouseDown(&desktop.MouseEvent{Button: desktop.MouseButtonPrimary})
	if got := win.Canvas().Focused(); got != w {
		t.Fatalf("focused object = %T, want the terminal wrapper", got)
	}
}
