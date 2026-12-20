package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/uidbz/tie-gui/gallery"

	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/data"
)

// A cover drag reuses its floating cue across pointer moves: only the first
// move creates/shows the PopUp, later moves reposition the same one. Re-showing
// the popup (and refreshing its label) on every move made dragging stutter.
func TestAlbumDragCueReusedAcrossMoves(t *testing.T) {
	newTestApp(t)
	win := test.NewWindow(widget.NewLabel("wall"))
	defer win.Close()
	win.Resize(fyne.NewSize(800, 600))

	b := &browsePage{win: win}
	album := data.Album{UID: "album-1", Title: "Test Album"}
	tile := &gallery.Tile{Info: &gallery.ImageInfo{
		CustomReader: &AudioAlbumItem{album: album},
	}}

	b.startAlbumDrag(tile)
	b.moveAlbumDrag(tile, fyne.NewPos(100, 100))
	ghost := b.dragGhost
	if ghost == nil {
		t.Fatal("first drag move did not create the cue")
	}
	if got, want := ghost.Position(), fyne.NewPos(112, 108); got != want {
		t.Fatalf("cue position = %v, want %v", got, want)
	}

	b.moveAlbumDrag(tile, fyne.NewPos(260, 140))
	if b.dragGhost != ghost {
		t.Fatal("later drag move replaced the cue instead of moving it")
	}
	if got, want := ghost.Position(), fyne.NewPos(272, 148); got != want {
		t.Fatalf("moved cue position = %v, want %v", got, want)
	}

	b.endAlbumDrag(tile, fyne.NewPos(260, 140))
	if b.dragGhost != nil {
		t.Fatal("drag end left the cue attached")
	}
}

// A non-album tile cannot start an album drag; move/end ignore it instead of
// showing a stale cue or inserting an empty album.
func TestNonAlbumTileIgnoredByAlbumDrag(t *testing.T) {
	newTestApp(t)
	win := test.NewWindow(widget.NewLabel("wall"))
	defer win.Close()
	b := &browsePage{win: win}
	tile := &gallery.Tile{Info: &gallery.ImageInfo{CustomReader: &AudioAlbumItem{album: data.Album{UID: "old"}}}}

	b.startAlbumDrag(tile) // a valid album, then a non-album gesture
	nonAlbum := &gallery.Tile{Info: &gallery.ImageInfo{}}
	b.startAlbumDrag(nonAlbum)
	b.moveAlbumDrag(nonAlbum, fyne.NewPos(100, 100))
	if b.dragGhost != nil {
		t.Fatal("non-album tile started a drag cue")
	}
	b.endAlbumDrag(nonAlbum, fyne.NewPos(100, 100))
}
