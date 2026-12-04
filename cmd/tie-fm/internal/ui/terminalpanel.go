package ui

import (
	"image/color"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/fyne-io/terminal"

	"github.com/uidbz/tie-gui/cmd/tie-fm/internal/fs"
	"github.com/uidbz/tie-gui/tiestyle"
)

// terminalHeight is the fixed height of the bottom terminal drawer. The panel
// is the embedded terminal's only size constraint: the shell sizes itself from
// it on first layout.
const terminalHeight = 260

// TerminalPanel is the Dolphin-style terminal drawer along the bottom of the
// window. It is created hidden; F4 toggles it and the shell follows the active
// pane's local directory (a running shell is sent a "cd" instead of being
// restarted).
type TerminalPanel struct {
	win fyne.Window

	content  *fyne.Container
	body     *fyne.Container
	spacer   *canvas.Rectangle
	dirLabel *widget.Label
	term     *terminalWidget

	dir      string // last local directory requested by the active pane
	shellDir string // directory the running shell was last moved to
	visible  bool
	running  bool
	ready    bool // the PTY is up; safe to send commands

	// onHidden runs after the panel hides (toggle or shell exit), so the main
	// window can relayout and return focus to the active pane.
	onHidden func()
}

// NewTerminalPanel builds the hidden terminal drawer. startDir seeds the shell's
// first working directory; non-local locations are ignored.
func NewTerminalPanel(win fyne.Window, startDir string) *TerminalPanel {
	p := &TerminalPanel{win: win}

	title := widget.NewLabelWithStyle("Terminal", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	p.dirLabel = widget.NewLabel("")
	p.dirLabel.Truncation = fyne.TextTruncateEllipsis
	p.dirLabel.Importance = widget.LowImportance
	closeBtn := widget.NewButtonWithIcon("", theme.CancelIcon(), func() { p.Hide() })
	closeBtn.Importance = widget.LowImportance
	header := container.NewBorder(nil, nil, title, closeBtn, p.dirLabel)

	p.spacer = canvas.NewRectangle(color.Transparent)
	p.spacer.SetMinSize(fyne.NewSize(0, terminalHeight))
	p.body = container.NewStack(p.spacer)
	inner := container.NewBorder(header, nil, nil, nil, p.body)
	p.content = container.NewBorder(widget.NewSeparator(), nil, nil, nil, inner)
	p.content.Hide()

	p.setDir(startDir)
	p.updateDirLabel()
	return p
}

// View returns the panel's top-level object. It starts hidden.
func (p *TerminalPanel) View() fyne.CanvasObject { return p.content }

// Visible reports whether the drawer is shown.
func (p *TerminalPanel) Visible() bool { return p.visible }

// SetOnHidden registers the callback run after the drawer hides.
func (p *TerminalPanel) SetOnHidden(fn func()) { p.onHidden = fn }

// Toggle shows the drawer (starting the shell at dir when necessary) or hides
// it. dir is the active pane's current path; remote schemes keep the shell in
// its last local directory.
func (p *TerminalPanel) Toggle(dir string) {
	if p.visible {
		p.Hide()
		return
	}
	p.Show(dir)
}

// Show reveals the drawer and focuses its terminal.
func (p *TerminalPanel) Show(dir string) {
	p.setDir(dir)
	p.visible = true
	p.content.Show()
	if !p.running || p.term == nil {
		p.startShell()
	}
	p.updateDirLabel()
	p.focusTerminal()
}

// Hide conceals the drawer without stopping the shell, so reopening it keeps
// the session, scrollback and running commands.
func (p *TerminalPanel) Hide() {
	if !p.visible {
		return
	}
	p.visible = false
	p.content.Hide()
	if p.onHidden != nil {
		p.onHidden()
	}
}

// Follow moves the terminal to the active pane's path. Only local directories
// are meaningful to a shell; a tie: or mtp: location leaves it where it is.
func (p *TerminalPanel) Follow(path string) {
	if !p.setDir(path) {
		return
	}
	p.updateDirLabel()
	if !p.visible || !p.running || !p.ready || p.term == nil || p.dir == p.shellDir {
		return
	}
	// Like Dolphin's terminal panel, following the file view moves the shell,
	// not just the panel title.
	_, err := p.term.Write([]byte(cdCommand(p.dir)))
	if err == nil {
		p.shellDir = p.dir
	}
}

// Close shuts the shell down; it is called at window shutdown.
func (p *TerminalPanel) Close() {
	if p.term != nil {
		p.term.Terminal.Close()
		p.term = nil
	}
	p.running = false
}

// setDir records path as the desired directory when it is a real local path.
func (p *TerminalPanel) setDir(path string) bool {
	if path == "" || !fs.IsLocal(path) {
		return false
	}
	dir := fs.LocalPath(path)
	if dir == "" || !filepath.IsAbs(dir) {
		return false
	}
	p.dir = dir
	return true
}

func (p *TerminalPanel) updateDirLabel() {
	if p.dirLabel == nil {
		return
	}
	text := p.dir
	if text == "" {
		text = "~"
	}
	p.dirLabel.SetText(text)
}

func (p *TerminalPanel) focusTerminal() {
	if p.term == nil || p.win == nil || p.win.Canvas() == nil {
		return
	}
	p.win.Canvas().Focus(p.term)
}

func (p *TerminalPanel) startShell() {
	if p.running {
		return
	}
	if p.term != nil {
		p.term.Terminal.Close()
		p.term = nil
	}
	// The library's ANSI palette is process-global; re-applying the tie colors
	// on each start keeps the shell on the current theme's colors.
	terminal.SetPalette(tiestyle.TerminalColors())
	t := &terminalWidget{
		Terminal: terminal.New(),
		win:      p.win,
		onKey:    p.handleKey,
	}
	if p.dir != "" {
		t.SetStartDir(p.dir)
	}
	p.term = t
	p.shellDir = p.dir
	p.running = true
	p.ready = false
	p.setBody(t)

	// The terminal waits for its first layout before starting the PTY. Mark it
	// ready shortly after so Follow never races the PTY setup; a directory
	// change during that window is applied when it lands.
	time.AfterFunc(250*time.Millisecond, func() {
		fyne.Do(func() {
			if p.term != t || !p.running {
				return
			}
			p.ready = true
			if p.visible && p.dir != p.shellDir {
				p.Follow(p.dir)
			}
		})
	})

	go func() {
		err := t.RunLocalShell()
		fyne.Do(func() {
			if p.term != t {
				return // replaced by a restart
			}
			p.running = false
			p.ready = false
			p.term = nil
			p.setBody(nil)
			if err != nil {
				fyne.LogError("tie-fm: terminal", err)
			}
			if p.visible {
				p.Hide()
			}
		})
	}()
	p.focusTerminal()
}

// setBody swaps the terminal widget in the body stack, keeping the fixed-height
// spacer that gives the drawer its size.
func (p *TerminalPanel) setBody(t *terminalWidget) {
	objs := []fyne.CanvasObject{p.spacer}
	if t != nil {
		objs = append(objs, t)
	}
	p.body.Objects = objs
	p.body.Refresh()
}

// handleKey gives the terminal widget the drawer's global keys before sending
// them to the shell. F4 closes the panel from inside the terminal too.
func (p *TerminalPanel) handleKey(ev *fyne.KeyEvent) bool {
	if ev.Name == fyne.KeyF4 {
		p.Hide()
		return true
	}
	return false
}

// terminalWidget wraps terminal.Terminal to intercept F4 before it reaches the
// shell. The embedded widget still owns rendering, selection and shortcuts; the
// wrapper only becomes the canvas focus target so typed keys reach TypedKey.
type terminalWidget struct {
	*terminal.Terminal
	win   fyne.Window
	onKey func(*fyne.KeyEvent) bool
}

func (t *terminalWidget) TypedKey(ev *fyne.KeyEvent) {
	if t.onKey != nil && t.onKey(ev) {
		return
	}
	t.Terminal.TypedKey(ev)
}

func (t *terminalWidget) Tapped(*fyne.PointEvent) { t.focus() }

func (t *terminalWidget) MouseDown(ev *desktop.MouseEvent) {
	t.Terminal.MouseDown(ev)
	t.focus() // keep the wrapper focused so F4 stays a drawer toggle
}

func (t *terminalWidget) focus() {
	if t.win == nil || t.win.Canvas() == nil {
		return
	}
	t.win.Canvas().Focus(t)
}

// cdCommand builds the line sent to the shell to change directory. On Unix a
// leading Ctrl+U clears a half-typed command line; Windows uses PowerShell
// (the terminal package always runs it there).
func cdCommand(dir string) string {
	if runtime.GOOS == "windows" {
		return `cd "` + strings.ReplaceAll(dir, `"`, `""`) + `"` + "\r"
	}
	return "\x15cd -- " + shellQuote(dir) + "\r"
}

// shellQuote single-quotes s for a POSIX shell, escaping embedded quotes.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
