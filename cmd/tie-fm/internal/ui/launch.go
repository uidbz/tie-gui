package ui

import (
	"fmt"
	"os/exec"
	"sort"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/uidbz/tie-gui/cmd/tie-fm/internal/config"
)

// streamableExts are audio/video types likely to be opened in players like
// mpv/vlc that stream over HTTP, so the "App supports streaming" checkbox is
// pre-checked for them on new associations.
var streamableExts = map[string]bool{
	"mp4": true, "mkv": true, "webm": true, "mov": true, "avi": true,
	"m4v": true, "mpg": true, "mpeg": true, "wmv": true, "flv": true, "ts": true,
	"mp3": true, "flac": true, "m4a": true, "aac": true, "ogg": true,
	"opus": true, "wav": true, "wma": true,
}

// isStreamable reports whether name's extension is an audio/video type whose
// association is likely to stream from a URL instead of a downloaded file.
func isStreamable(name string) bool {
	return streamableExts[config.ExtKey(name)]
}

// launch is the hook FileManager.openEntry uses to start the configured
// command; a variable so tests can capture the handed-over target instead of
// spawning processes.
var launch = openLocal

// openLocal launches a local file (or, for streaming/tie: URL associations on
// tie entries, a filehost HTTP URL or tie: URL) using the command configured
// for its file type, falling back to xdg-open when none is set.
func openLocal(cfg *config.Config, target, name string) error {
	if cfg != nil {
		if assoc, ok := cfg.AppFor(name); ok {
			cmd := buildCommand(assoc.Command, target)
			if cmd == nil {
				return fmt.Errorf("invalid open command %q", assoc.Command)
			}
			return cmd.Start()
		}
	}
	return exec.Command("xdg-open", target).Start()
}

// buildCommand splits a stored command line into an *exec.Cmd for opening file.
// A "%f" token in any argument is replaced with the path; otherwise the path is
// appended as the final argument. Arguments are split on whitespace (no shell,
// so quoted arguments containing spaces are not supported).
func buildCommand(cmdline, file string) *exec.Cmd {
	return buildPlaceholderCommand(cmdline, file, "%f", true)
}

// buildTerminalCommand splits a stored terminal command line into an
// *exec.Cmd for opening dir. A "%d" token in any argument is replaced with the
// directory. Without one the emulator process inherits dir as its working
// directory: passing the path as a positional argument breaks terminals such
// as konsole and gnome-terminal, which hand extra arguments to the shell.
func buildTerminalCommand(cmdline, dir string) *exec.Cmd {
	cmd := buildPlaceholderCommand(cmdline, dir, "%d", false)
	if cmd != nil {
		cmd.Dir = dir
	}
	return cmd
}

// buildPlaceholderCommand is buildCommand generalized over the placeholder
// token ("%f" for files, "%d" for directories). appendMissing controls whether
// the value is appended when the command line has no placeholder.
func buildPlaceholderCommand(cmdline, value, token string, appendMissing bool) *exec.Cmd {
	fields := strings.Fields(cmdline)
	if len(fields) == 0 {
		return nil
	}
	replaced := false
	args := make([]string, 0, len(fields))
	for _, f := range fields[1:] {
		if strings.Contains(f, token) {
			f = strings.ReplaceAll(f, token, value)
			replaced = true
		}
		args = append(args, f)
	}
	if appendMissing && !replaced {
		args = append(args, value)
	}
	return exec.Command(fields[0], args...)
}

// launchTerminal is the hook FileManager.openInTerminal uses to start the
// terminal; a variable so tests can capture the handed-over directory instead
// of spawning a terminal.
var launchTerminal = openTerminal

// openTerminal starts the configured terminal with its working directory at
// dir: a "%d" token in the command is replaced by the directory, otherwise the
// directory is appended as the final argument.
func openTerminal(cfg *config.Config, dir string) error {
	cmdline := ""
	if cfg != nil {
		cmdline = cfg.TerminalCommand()
	}
	if cmdline == "" {
		return fmt.Errorf("no terminal configured (Menu → Terminal command…)")
	}
	cmd := buildTerminalCommand(cmdline, dir)
	if cmd == nil {
		return fmt.Errorf("invalid terminal command %q", cmdline)
	}
	return cmd.Start()
}

// ShowTerminalSettings prompts for the terminal command used by "Open in
// terminal" and persists it.
func ShowTerminalSettings(win fyne.Window, cfg *config.Config) {
	entry := widget.NewEntry()
	entry.SetPlaceHolder("e.g. konsole --workingdirectory %d  or  xterm")
	entry.SetText(cfg.Terminal)
	dialog.ShowForm("Terminal", "Save", "Cancel",
		[]*widget.FormItem{
			widget.NewFormItem("Command", entry),
			widget.NewFormItem("", widget.NewLabel("%d is replaced by the directory (else the terminal starts in it).\nEmpty uses $TERMINAL or the first terminal found in PATH.")),
		},
		func(ok bool) {
			if !ok {
				return
			}
			cfg.Terminal = strings.TrimSpace(entry.Text)
			if err := cfg.Save(); err != nil {
				dialog.ShowError(err, win)
			}
		}, win)
}

// promptOpenWith asks for a command to open files of name's type, stores it as
// the association for that extension, and persists. onSaved runs after a
// successful save.
func promptOpenWith(win fyne.Window, cfg *config.Config, name string, onSaved func()) {
	ext := config.ExtKey(name)
	if ext == "" {
		dialog.ShowInformation("Open with", "This file has no extension to associate an app with.", win)
		return
	}
	entry := widget.NewEntry()
	entry.SetPlaceHolder("e.g. mpv %f  or  gimp")
	streamCheck := widget.NewCheck("App supports streaming (pass filehost HTTP URL instead of downloading)", nil)
	streamCheck.Checked = isStreamable(ext)
	tieURLCheck := widget.NewCheck("App understands tie: URLs (pass tie:<hash> instead of downloading)", nil)
	if assoc, ok := cfg.AppFor(name); ok {
		entry.SetText(assoc.Command)
		streamCheck.Checked = assoc.Stream
		tieURLCheck.Checked = assoc.TieURL
	}
	dialog.ShowForm(fmt.Sprintf("Open .%s with", ext), "Save", "Cancel",
		[]*widget.FormItem{
			widget.NewFormItem("Command", entry),
			widget.NewFormItem("", widget.NewLabel("%f is replaced by the file path / URL (else appended).")),
			widget.NewFormItem("", streamCheck),
			widget.NewFormItem("", tieURLCheck),
		},
		func(ok bool) {
			if !ok {
				return
			}
			cfg.SetApp(ext, config.AppAssoc{Command: entry.Text, Stream: streamCheck.Checked, TieURL: tieURLCheck.Checked})
			if err := cfg.Save(); err != nil {
				dialog.ShowError(err, win)
			}
			if onSaved != nil {
				onSaved()
			}
		}, win)
}

// ShowFileAssociations shows a manager for per-extension open commands: view,
// edit, add, and remove associations. Changes are persisted immediately.
func ShowFileAssociations(win fyne.Window, cfg *config.Config) {
	var list *widget.List
	keys := func() []string {
		ks := make([]string, 0, len(cfg.FileApps))
		for k := range cfg.FileApps {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		return ks
	}
	current := keys()

	save := func() {
		if err := cfg.Save(); err != nil {
			dialog.ShowError(err, win)
		}
		current = keys()
		list.Refresh()
	}

	editExt := func(ext string) {
		extEntry := widget.NewEntry()
		extEntry.SetText(ext)
		cmdEntry := widget.NewEntry()
		cmdEntry.SetPlaceHolder("e.g. mpv %f")
		streamCheck := widget.NewCheck("App supports streaming (pass filehost HTTP URL instead of downloading)", nil)
		tieURLCheck := widget.NewCheck("App understands tie: URLs (pass tie:<hash> instead of downloading)", nil)
		if ext != "" {
			assoc := cfg.FileApps[ext]
			cmdEntry.SetText(assoc.Command)
			streamCheck.Checked = assoc.Stream
			tieURLCheck.Checked = assoc.TieURL
		} else {
			// New association: pre-check for media extensions until the user
			// toggles the checkbox explicitly. SetChecked fires OnChanged, so
			// the programmatic pre-check must be flagged — otherwise the first
			// automatic toggle (typing "mp4") would count as a manual edit and
			// freeze the pre-check for every later extension change.
			streamTouched := false
			mutating := false
			streamCheck.OnChanged = func(bool) {
				if !mutating {
					streamTouched = true
				}
			}
			streamCheck.SetChecked(false)
			extEntry.OnChanged = func(s string) {
				if !streamTouched {
					mutating = true
					streamCheck.SetChecked(isStreamable(s))
					mutating = false
				}
			}
		}
		dialog.ShowForm("File association", "Save", "Cancel",
			[]*widget.FormItem{
				widget.NewFormItem("Extension", extEntry),
				widget.NewFormItem("Command", cmdEntry),
				widget.NewFormItem("", streamCheck),
				widget.NewFormItem("", tieURLCheck),
			},
			func(ok bool) {
				if !ok {
					return
				}
				newExt := config.ExtKey("." + strings.TrimPrefix(extEntry.Text, "."))
				apply := func() {
					// If the key was renamed, drop the old entry.
					if ext != "" && newExt != ext {
						cfg.SetApp(ext, config.AppAssoc{})
					}
					cfg.SetApp(newExt, config.AppAssoc{Command: cmdEntry.Text, Stream: streamCheck.Checked, TieURL: tieURLCheck.Checked})
					save()
				}
				// Renaming onto an existing extension replaces that association;
				// confirm instead of silently clobbering it.
				if newExt != "" && newExt != ext {
					if _, clash := cfg.FileApps[newExt]; clash {
						dialog.ShowConfirm("Replace association",
							fmt.Sprintf("An association for .%s already exists. Replace it?", newExt),
							func(yes bool) {
								if yes {
									apply()
								}
							}, win)
						return
					}
				}
				apply()
			}, win)
	}

	list = widget.NewList(
		func() int { return len(current) },
		func() fyne.CanvasObject {
			return container.NewBorder(nil, nil, nil,
				container.NewHBox(
					widget.NewButtonWithIcon("", theme.DocumentCreateIcon(), nil),
					widget.NewButtonWithIcon("", theme.DeleteIcon(), nil),
				),
				widget.NewLabel("template"))
		},
		func(i widget.ListItemID, o fyne.CanvasObject) {
			ext := current[i]
			b := o.(*fyne.Container)
			label := fmt.Sprintf(".%s  →  %s", ext, cfg.FileApps[ext].Command)
			if cfg.FileApps[ext].Stream {
				label += "  (streams)"
			}
			if cfg.FileApps[ext].TieURL {
				label += "  (tie URL)"
			}
			b.Objects[0].(*widget.Label).SetText(label)
			btns := b.Objects[1].(*fyne.Container).Objects
			btns[0].(*widget.Button).OnTapped = func() { editExt(ext) }
			btns[1].(*widget.Button).OnTapped = func() {
				cfg.SetApp(ext, config.AppAssoc{})
				save()
			}
		})

	add := widget.NewButtonWithIcon("Add", theme.ContentAddIcon(), func() { editExt("") })
	content := container.NewBorder(nil, add, nil, nil, list)
	d := dialog.NewCustom("File associations", "Close", content, win)
	d.Resize(fyne.NewSize(480, 360))
	d.Show()
}
