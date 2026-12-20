package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"

	"github.com/uidbz/tie-gui/gallery"

	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/data"
)

// enableAlbumDragToQueue wires the gallery's tile-drag hooks so a cover can be
// dragged onto the desktop playlist pane and dropped at a chosen position.
// Called by the App shell on desktop with the playlist page; a no-op setup on
// mobile (where the gallery attaches no drag catcher and there is no pane).
func (b *browsePage) enableAlbumDragToQueue(queue *queuePage) {
	if b.mobile || queue == nil {
		return
	}
	b.queue = queue
	b.queuePanel = queue.object
	b.viewer.OnTileDragStart = b.startAlbumDrag
	b.viewer.OnTileDragged = b.moveAlbumDrag
	b.viewer.OnTileDragEnd = b.endAlbumDrag
}

// albumForTile resolves the album backing a cover tile, or false for a
// non-album tile.
func albumForTile(t *gallery.Tile) (data.Album, bool) {
	if t == nil || t.Info == nil {
		return data.Album{}, false
	}
	if item, ok := t.Info.CustomReader.(*AudioAlbumItem); ok {
		return item.album, true
	}
	return data.Album{}, false
}

// startAlbumDrag records the picked-up album so the drop knows what to enqueue.
// The ghost itself is created on the first move (which carries a position).
// A non-album tile leaves dragActive false, so the move/end hooks ignore it
// instead of showing a stale cue or inserting an empty album.
func (b *browsePage) startAlbumDrag(t *gallery.Tile) {
	a, ok := albumForTile(t)
	if !ok {
		b.dragActive = false
		b.dragAlbum = data.Album{}
		return
	}
	b.dragActive = true
	b.dragAlbum = a
	b.queueBoundsDone = false
}

// moveAlbumDrag shows/moves a floating label under the cursor naming the album
// being dragged, so the reorder gesture has a visible drag cue. Over the
// playlist pane the label gains a "→ Playlist" hint and an insertion line marks
// where the album will land, matching the intra-playlist reorder feedback.
//
// Only the first move creates and shows the PopUp; later moves just Move it,
// and the label text is set only when the over-playlist hint changes. Showing
// the popup (which refreshes its text/layout) and re-walking the widget tree on
// every pointer event made dragging stutter badly.
func (b *browsePage) moveAlbumDrag(t *gallery.Tile, pos fyne.Position) {
	if !b.dragActive {
		return
	}
	text := b.dragAlbum.Display()
	if b.overQueue(pos) {
		text += "  →  Playlist"
		if b.queue != nil {
			b.queue.dropLineAt(pos)
		}
	} else if b.queue != nil {
		b.queue.clearDropLine()
	}
	target := pos.AddXY(12, 8)
	if b.dragGhost == nil {
		lbl := widget.NewLabel(text)
		lbl.TextStyle = fyne.TextStyle{Bold: true}
		b.dragGhost = widget.NewPopUp(lbl, b.win.Canvas())
		b.dragGhost.ShowAtPosition(target)
		return
	}
	if lbl, ok := b.dragGhost.Content.(*widget.Label); ok && lbl.Text != text {
		lbl.SetText(text)
		b.dragGhost.Refresh()
	}
	b.dragGhost.Move(target)
}

// endAlbumDrag dismisses the cue and insertion line and, when the drop landed on
// the playlist pane, inserts the album at the dropped position.
func (b *browsePage) endAlbumDrag(t *gallery.Tile, pos fyne.Position) {
	if b.dragGhost != nil {
		b.dragGhost.Hide()
		b.dragGhost = nil
	}
	if b.queue != nil {
		b.queue.clearDropLine()
	}
	if b.dragActive && b.queue != nil && b.overQueue(pos) {
		b.albumInsertAt(b.dragAlbum, b.queue.gapAt(pos))
	}
	b.dragAlbum = data.Album{}
	b.dragActive = false
	b.queueBoundsDone = false
}

// overQueue reports whether an absolute position falls within the playlist pane.
// The pane's absolute rect is resolved once per drag (and cached in
// queueOrigin/queueSize): resolving it per pointer event walked the entire
// gallery widget tree, including creating renderers for off-screen tiles.
func (b *browsePage) overQueue(pos fyne.Position) bool {
	if b.queuePanel == nil {
		return false
	}
	if !b.queueBoundsDone {
		b.queueOrigin = fyne.CurrentApp().Driver().AbsolutePositionForObject(b.queuePanel)
		b.queueSize = b.queuePanel.Size()
		b.queueBoundsDone = true
	}
	origin, size := b.queueOrigin, b.queueSize
	return pos.X >= origin.X && pos.X <= origin.X+size.Width &&
		pos.Y >= origin.Y && pos.Y <= origin.Y+size.Height
}
