package tieconfig

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
)

// PickConfigFile opens a .toml file picker for a tie config and calls onPicked
// with a local file path that can be read and later saved by the connection
// editor. On desktop the picked file's own path is used. Android's document
// picker returns a content:// URI, which is not a filesystem path: the chosen
// document is read through the picker and copied into Dir()/imports under its
// display name, and that private writable copy is passed on (later Apply edits
// the copy). Cancelling does nothing; picker and copy errors are shown in a
// dialog. A picked config should be loaded with LoadFile so a broken file is
// reported instead of silently replaced by the default.
func PickConfigFile(win fyne.Window, onPicked func(path string)) {
	d := dialog.NewFileOpen(func(rc fyne.URIReadCloser, err error) {
		if err != nil {
			dialog.ShowError(err, win)
			return
		}
		if rc == nil {
			return
		}
		defer rc.Close()
		path, err := localConfigPath(rc)
		if err != nil {
			dialog.ShowError(fmt.Errorf("cannot import %s: %w", rc.URI().Name(), err), win)
			return
		}
		onPicked(path)
	}, win)
	d.SetFilter(storage.NewExtensionFileFilter([]string{".toml"}))
	d.Show()
}

func materializeConfigURI(scheme string) bool {
	if scheme == "file" || scheme == "" {
		return runtime.GOOS == "android" || runtime.GOOS == "ios"
	}
	return true
}

// localConfigPath maps a picker result to a filesystem path. On desktop a
// file:// URI already names an accessible file and is used as-is. Document
// URIs (Android content://) have no usable filesystem path, and on mobile even
// a file:// pick is scoped to the picker's read grant and is not writable for
// later Apply; those bytes are read through the picker's stream and saved 0600
// into Dir()/imports/<name>, a private file the app can also write back to.
func localConfigPath(rc fyne.URIReadCloser) (string, error) {
	u := rc.URI()
	if u == nil {
		return "", fmt.Errorf("no file selected")
	}
	if !materializeConfigURI(u.Scheme()) {
		return u.Path(), nil
	}

	name := u.Name()
	if name == "" || name == "." || name == string(filepath.Separator) {
		name = "config.toml"
	}
	name = filepath.Base(name)
	if !strings.HasSuffix(strings.ToLower(name), ".toml") {
		name += ".toml"
	}

	dir := filepath.Join(Dir(), "imports")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	data, err := io.ReadAll(rc)
	if err != nil {
		return "", err
	}
	// Write atomically so a failed import cannot leave a truncated config in
	// place; the file holds credentials, so keep it owner-only.
	tmp, err := os.CreateTemp(dir, ".import-*.toml")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if err := tmp.Chmod(0o600); err != nil {
		cleanup()
		return "", err
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return "", err
	}
	dest := filepath.Join(dir, name)
	if err := os.Rename(tmpName, dest); err != nil {
		_ = os.Remove(tmpName)
		return "", err
	}
	return dest, nil
}
