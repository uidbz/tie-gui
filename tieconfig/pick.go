package tieconfig

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
)

// PickConfigFile opens a .toml file picker for a tie config and calls onPicked
// with the chosen path on the UI goroutine. Cancelling does nothing; picker
// errors are shown in a dialog. A picked config should be loaded with LoadFile
// so a broken file is reported instead of silently replaced by the default.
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
		onPicked(rc.URI().Path())
	}, win)
	d.SetFilter(storage.NewExtensionFileFilter([]string{".toml"}))
	d.Show()
}
