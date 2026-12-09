package ui

import (
	"errors"
	"image"
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/config"
	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/data"
)

// openAlbum loads an album's metadata, release group and tracks off the UI
// goroutine, then shows the album page. A search-result track tile opens its
// owning album (so the hit is playable in context); standalone tracks keep
// their one-track listing.
func (b *browsePage) openAlbum(a data.Album) {
	// Archive albums resolve via a blob download + member hashing that can
	// take tens of seconds: only the newest open may swap the view, or a
	// slow archive yanks the page back over whatever the user opened next.
	b.albumGen++
	gen := b.albumGen
	target := a
	if a.Kind == data.AlbumTrack && a.OwnerUID != "" && a.OwnerUID != a.UID {
		kind := a.OwnerKind
		if kind == data.AlbumTrack {
			kind = data.AlbumDir // an owner we could not classify is a directory
		}
		target = data.Album{UID: a.OwnerUID, Kind: kind, Title: a.AlbumTitle, Artist: a.Artist}
	}
	go func() {
		view, err := b.sess().LoadAlbum(target, "")
		if err != nil && target.UID != a.UID {
			// The owner row was missing or of an unexpected kind: fall back to
			// the hit itself rather than failing the open.
			target = a
			view, err = b.sess().LoadAlbum(a, "")
		}
		fyne.Do(func() {
			if gen != b.albumGen {
				return
			}
			b.showAlbumView(view, err)
		})
	}()
}

// openAlbumRelease switches the open album to another release of its group.
// The same generation guard as openAlbum keeps a slow archive release from
// replacing a view the user has already moved on from.
func (b *browsePage) openAlbumRelease(rel data.Album) {
	if rel.UID == "" || (b.album.UID != "" && rel.UID == b.album.UID) {
		return
	}
	b.albumGen++
	gen := b.albumGen
	go func() {
		view, err := b.sess().LoadAlbum(rel, rel.UID)
		fyne.Do(func() {
			if gen != b.albumGen {
				return
			}
			b.showAlbumView(view, err)
		})
	}()
}

// showBrowse restores the browse wall as the window content, in its
// configured rendering (cover grid, album table or tag explorer).
//
// Coming back from another view (the playlist, settings, an album) re-shows
// the grid as it was — same page, same scroll position — instead of
// reloading every tile; only a wall whose contents were swapped behind its
// back (wallStale) is re-rendered.
func (b *browsePage) showBrowse() {
	if b.compact && b.explorerReturn {
		b.explorerReturn = false
		b.showTagExplorer()
		return
	}
	b.clearAlbumState()
	if b.feed == feedHome {
		b.showHomeView()
		return
	}
	if b.tagMode() {
		b.showTagExplorer()
		return
	}
	b.setViewTabsEnabled(true)
	if b.wallStale || b.tableMode() || b.nowPlayingMode() || !b.viewer.Loaded() {
		b.wallStale = false
		b.showWall()
		return
	}
	b.win.SetContent(b.viewer.Content)
}

// clearAlbumState leaves the album view: it forgets the open album's widgets
// and releases the playlist reorder lock. Called whenever a wall feed or
// another full-screen view replaces the album page.
func (b *browsePage) clearAlbumState() {
	b.setExplorerOpen(false)
	b.explorerReturn = false
	b.albumOpen = false
	b.albumTable = nil
	b.albumPlaying = nil
	b.albumTracks = nil
	b.albumReleases = nil
	b.albumGroupUID = ""
	b.releaseSelect = nil
	b.releaseByLabel = nil
	b.lockQueueEditing(false)
}

// showAlbumView replaces the page content with an album header and track list.
func (b *browsePage) showAlbumView(view data.AlbumView, err error) {
	a := view.Album
	b.album = a
	b.albumOpen = true
	// Set the album first: the explorer callback re-syncs the Back handler,
	// which must see albumOpen and keep the handler installed.
	b.setExplorerOpen(false)
	b.albumTracks = view.Tracks
	b.albumReleases = view.Releases
	b.albumGroupUID = view.GroupUID
	b.releaseSelect = nil
	b.releaseByLabel = nil
	// Reordering the playlist beside an open album was an easy accidental
	// gesture; the album page owns the playback context and locks it.
	b.lockQueueEditing(true)

	header := b.buildAlbumHeader(view, err)
	body, table := b.buildTrackTable(view.Tracks, err, func(t data.Track) {
		// Use the untouched natural-order slice, not the table's sortable copy.
		b.playAlbumTrack(b.albumTracks, t)
	})
	b.albumTable = table
	b.syncAlbumNowPlaying()
	b.win.SetContent(container.NewBorder(header, nil, nil, nil, body))
	if table != nil {
		table.show()
	}
}

// showTrackListView shows a flat track list (free-text search hits, history)
// with its own minimal header. Row clicks replace the queue as before; this is
// not an album, so it has no release picker or info panel.
func (b *browsePage) showTrackListView(title string, tracks []data.Track, err error) {
	b.album = data.Album{UID: "search:" + title, Kind: data.AlbumDir, Title: title}
	b.albumOpen = true
	b.setExplorerOpen(false)
	b.albumTracks = tracks
	b.albumReleases = nil
	b.albumGroupUID = ""
	b.releaseSelect = nil
	b.releaseByLabel = nil
	b.lockQueueEditing(false)

	header := b.buildTrackListHeader(title, tracks, err)
	var table *trackTable
	body, table := b.buildTrackTable(tracks, err, func(t data.Track) {
		for i := range table.tracks {
			if table.tracks[i].Key() == t.Key() {
				b.playTracks(table.tracks, i)
				return
			}
		}
	})
	b.albumTable = table
	b.syncAlbumNowPlaying()
	b.win.SetContent(container.NewBorder(header, nil, nil, nil, body))
	if table != nil {
		table.show()
	}
}

// buildTrackTable builds the shared indicator/sortable track table. onPlay
// receives the track the user tapped, resolved against the displayed order.
func (b *browsePage) buildTrackTable(tracks []data.Track, err error, onPlay func(data.Track)) (fyne.CanvasObject, *trackTable) {
	if err != nil {
		return widget.NewLabel("Error loading tracks: " + err.Error()), nil
	}
	if len(tracks) == 0 {
		return widget.NewLabel("No tracks found."), nil
	}
	colKeys := b.sess().Cfg.AlbumColumns
	opts := trackTableOpts{sortable: true, builtinColumnsButton: true}
	if b.compact {
		colKeys = nil
		opts = trackTableOpts{sortable: true, defaultCols: compactAlbumColumns}
	}
	var table *trackTable
	opts.indicator = func(row int) string {
		if table != nil && row >= 0 && row < len(table.tracks) &&
			b.playingHash != "" && table.tracks[row].Key() == b.playingHash {
			return "▶"
		}
		return ""
	}
	table = newTrackTable(b.win, slices.Clone(tracks), colKeys,
		func(i int) {
			if i >= 0 && i < len(table.tracks) {
				onPlay(table.tracks[i])
			}
		},
		b.saveAlbumColumns,
		opts,
	)
	return table.object, table
}

// playingRow is the display row of the playing track in the open album view,
// or -1.
func (b *browsePage) playingRow() int {
	if !b.albumOpen || b.albumTable == nil || b.playingHash == "" {
		return -1
	}
	for i, t := range b.albumTable.tracks {
		if t.Key() == b.playingHash {
			return i
		}
	}
	return -1
}

// syncAlbumNowPlaying updates the open album view's "Now playing" chip for
// the current track (the row indicator re-renders on the table refresh the
// caller issues).
func (b *browsePage) syncAlbumNowPlaying() {
	if b.albumPlaying == nil {
		return
	}
	row := b.playingRow()
	if row < 0 {
		b.albumPlaying.Hide()
		return
	}
	b.albumPlaying.SetText("Now playing: " + b.albumTable.tracks[row].Display())
	b.albumPlaying.Show()
}

// revealPlayingRow scrolls the open album view to its playing track.
func (b *browsePage) revealPlayingRow() {
	if row := b.playingRow(); row >= 0 {
		b.albumTable.table.GetFlexTable().ScrollToRow(row)
	}
}

// albumNowPlaying is a transportView that tells the browse page which track
// is playing, so an open album view can mark its row and show the "Now
// playing" chip. It only touches the widgets when the track changes.
type albumNowPlaying struct {
	page *browsePage
}

func (v *albumNowPlaying) apply(st transportState) {
	b := v.page
	if st.trackHash == b.playingHash {
		return
	}
	b.playingHash = st.trackHash
	if b.albumOpen && b.albumTable != nil {
		b.albumTable.table.Refresh()
		b.syncAlbumNowPlaying()
	}
}

func (v *albumNowPlaying) setCover(image.Image) {}

// saveAlbumColumns persists the album track-table's visible-column set/order to
// the app config so it survives across sessions.
func (b *browsePage) saveAlbumColumns(keys []string) {
	b.sess().Cfg.AlbumColumns = keys
	if err := config.Save(b.sess().Cfg); err != nil {
		dialog.ShowError(err, b.win)
	}
}

// saveQueueColumns persists the queue table's visible-column set/order,
// independently of the album columns.
func (b *browsePage) saveQueueColumns(keys []string) {
	b.sess().Cfg.QueueColumns = keys
	if err := config.Save(b.sess().Cfg); err != nil {
		dialog.ShowError(err, b.win)
	}
}

// streamable turns a slice of tracks into aligned (URL, track) lists, dropping
// tracks whose content hash has no configured filehost URL. The aligned tracks
// feed the transport's URL→Track registry so the queue can render full columns.
func (b *browsePage) streamable(tracks []data.Track) (urls []string, meta []data.Track) {
	for _, t := range tracks {
		// Key adds a cue segment fragment for single-image rips; the filehost
		// ignores it, so every segment streams the same blob. Offline, this
		// becomes a symlink into the mirror's blob store instead of a URL.
		url := b.sess().StreamURLForTrack(t)
		if url == "" {
			continue
		}
		urls = append(urls, url)
		meta = append(meta, t)
	}
	return urls, meta
}

// playTracks replaces the queue with the album from index start onward and
// starts playback. Selecting a track plays from that track. The queue view is
// told about the replacement up front (noteQueueReplaced), so the new queue
// shows immediately instead of when the server's asynchronous replace lands.
func (b *browsePage) playTracks(tracks []data.Track, start int) bool {
	if start < 0 || start >= len(tracks) {
		start = 0
	}
	urls, meta := b.streamable(tracks[start:])
	if len(urls) == 0 {
		b.reportPlaybackError(errors.New("no streamable tracks (is a filehost configured?)"))
		return false
	}
	b.transport.SetQueue(urls, meta)
	if b.queue != nil {
		b.queue.noteQueueReplaced(urls)
	}
	go func() {
		if b.queue != nil {
			defer b.queue.endQueueMutation()
		}
		if err := b.sess().Backend.PlayAlbum(urls); err != nil {
			fyne.Do(func() { b.reportPlaybackError(err) })
		}
	}()
	return true
}

// playAlbumTrack implements the album page's row click: the full release is
// appended to the playlist (unless it is already there as one contiguous run)
// and playback starts at the clicked track. The clicked track is matched by
// Key, so a sorted table or a cue segment still lands on the right entry.
func (b *browsePage) playAlbumTrack(natural []data.Track, clicked data.Track) bool {
	urls, meta := b.streamable(natural)
	if len(urls) == 0 {
		b.reportPlaybackError(errors.New("no streamable tracks (is a filehost configured?)"))
		return false
	}
	start := -1
	for i, m := range meta {
		if m.Key() == clicked.Key() {
			start = i
			break
		}
	}
	if start < 0 {
		b.reportPlaybackError(errors.New("this track has no stream URL"))
		return false
	}

	if b.queue != nil {
		if base, ok := b.queue.albumRun(urls); ok {
			b.queue.playRow(base + start)
			return true
		}
	}
	base := 0
	if b.queue != nil {
		base = len(b.queue.playlist)
	}
	b.transport.AppendQueue(urls, meta)
	if b.queue != nil {
		b.queue.noteEnqueued(urls)
	}
	go func() {
		if b.queue != nil {
			defer b.queue.endQueueMutation()
		}
		if err := b.sess().Backend.Enqueue(urls...); err != nil {
			fyne.Do(func() { b.reportPlaybackError(err) })
			return
		}
		if b.queue != nil {
			fyne.Do(func() { b.queue.playRow(base + start) })
		}
	}()
	return true
}

// playAlbumAndShow opens the playlist first and then starts the album, so the
// press gives immediate feedback even when the queue page has a large table to
// rebuild. The backend call itself stays on its own goroutine.
func (b *browsePage) playAlbumAndShow(tracks []data.Track) {
	if b.showPlaylist != nil {
		b.showPlaylist()
	}
	b.playTracks(tracks, 0)
}

// jumpToPlaylist opens the playlist without starting playback; used by actions
// whose track list still has to be loaded in the background.
func (b *browsePage) jumpToPlaylist() {
	if b.showPlaylist != nil {
		b.showPlaylist()
	}
}

// enqueueTracks appends the album's tracks to the current queue. The queue
// view is told about the addition up front (noteEnqueued), so the tracks
// appear immediately instead of at the next status poll.
func (b *browsePage) enqueueTracks(tracks []data.Track) bool {
	urls, meta := b.streamable(tracks)
	if len(urls) == 0 {
		b.reportPlaybackError(errors.New("no streamable tracks (is a filehost configured?)"))
		return false
	}
	b.transport.AppendQueue(urls, meta)
	if b.queue != nil {
		b.queue.noteEnqueued(urls)
	}
	go func() {
		if b.queue != nil {
			defer b.queue.endQueueMutation()
		}
		if err := b.sess().Backend.Enqueue(urls...); err != nil {
			fyne.Do(func() { b.reportPlaybackError(err) })
		}
	}()
	return true
}

// enqueueAndShow opens the playlist first and then appends the tracks, so the
// press gives immediate feedback.
func (b *browsePage) enqueueAndShow(tracks []data.Track) {
	if b.showPlaylist != nil {
		b.showPlaylist()
	}
	b.enqueueTracks(tracks)
}

// albumInsertAt loads an album's tracks off the UI goroutine, then inserts them
// into the playlist at position gap (from a cover dragged onto the playlist pane).
func (b *browsePage) albumInsertAt(a data.Album, gap int) {
	go func() {
		tracks, err := b.sess().AlbumTracks(a)
		fyne.Do(func() {
			if err != nil {
				b.reportPlaybackError(err)
				return
			}
			urls, meta := b.streamable(tracks)
			if len(urls) == 0 {
				b.reportPlaybackError(errors.New("no streamable tracks (is a filehost configured?)"))
				return
			}
			b.queue.insertTracksAt(gap, urls, meta)
		})
	}()
}

// reportPlaybackError surfaces a playback failure to the user.
func (b *browsePage) reportPlaybackError(err error) {
	dialog.ShowError(err, b.win)
}

// showAlbumMenu pops up Play/Add-to-queue actions over a cover-wall tile or an
// album-table row (obj positions the popup) so an album can be played without
// opening its track list first.
func (b *browsePage) showAlbumMenu(obj fyne.CanvasObject, a data.Album) {
	menu := fyne.NewMenu("",
		fyne.NewMenuItem("Play album", func() { b.albumAction(a, true) }),
		fyne.NewMenuItem("Add to playlist", func() { b.albumAction(a, false) }),
	)
	menu.Items = append(menu.Items, b.downloadMenuItems(a)...)
	pos := fyne.CurrentApp().Driver().AbsolutePositionForObject(obj)
	widget.ShowPopUpMenuAtPosition(menu, b.win.Canvas(), pos)
}

// albumAction loads an album's tracks off the UI goroutine, then plays or
// enqueues them.
func (b *browsePage) albumAction(a data.Album, play bool) {
	// Jump immediately; the track list is still loaded in the background. The
	// playlist then updates optimistically as soon as the tracks arrive.
	b.jumpToPlaylist()
	go func() {
		tracks, err := b.sess().AlbumTracks(a)
		fyne.Do(func() {
			if err != nil {
				b.reportPlaybackError(err)
				return
			}
			if play {
				b.playTracks(tracks, 0)
			} else {
				b.enqueueTracks(tracks)
			}
		})
	}()
}

// commonArtist returns the artist shared by every track, or "" if they differ
// or none is set — used to label an album whose dir carries no artist triple.
func commonArtist(tracks []data.Track) string {
	artist := ""
	for _, t := range tracks {
		if t.Artist == "" {
			continue
		}
		if artist == "" {
			artist = t.Artist
		} else if artist != t.Artist {
			return ""
		}
	}
	return artist
}

// commonAlbum returns the album title shared by every track, or "" when they
// disagree (a cue-described image opened as its own album).
func commonAlbum(tracks []data.Track) string {
	album := ""
	for _, t := range tracks {
		if t.Album == "" {
			continue
		}
		if album == "" {
			album = t.Album
		} else if album != t.Album {
			return ""
		}
	}
	return album
}
