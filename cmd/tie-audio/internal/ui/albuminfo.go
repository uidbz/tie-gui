package ui

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/data"
)

// buildAlbumHeader renders the release information panel above an album's
// track list: cover, title/artist/year, the technical summary (format,
// average bitrate, size), tags/genres, the release picker, and the playback
// actions.
func (b *browsePage) buildAlbumHeader(view data.AlbumView, err error) fyne.CanvasObject {
	a := view.Album
	title := albumTitle(a, view.Tracks)
	artist := a.Artist
	if artist == "" {
		artist = commonArtist(view.Tracks)
	}
	subtitle := artist
	if a.Year != "" {
		subtitle = joinDot(subtitle, a.Year)
	}
	titleLbl := widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	subtitleLbl := widget.NewLabel(subtitle)
	tech := widget.NewLabel(albumTechLine(a, view.Tracks))
	tech.Importance = widget.LowImportance

	details := container.NewVBox(titleLbl, subtitleLbl, tech)
	if rel := releaseDescriptor(a); rel != "" {
		lbl := widget.NewLabel(rel)
		lbl.Importance = widget.LowImportance
		details.Add(lbl)
	}
	if chips := albumChips(a); chips != nil {
		details.Add(chips)
	}
	if picker := b.buildReleasePicker(view); picker != nil {
		details.Add(picker)
	}

	playBtn := widget.NewButtonWithIcon("Play album", theme.MediaPlayIcon(), func() {
		b.playAlbumAndShow(view.Tracks)
	})
	playBtn.Importance = widget.HighImportance
	queueBtn := widget.NewButtonWithIcon("Add to playlist", theme.ContentAddIcon(), func() {
		b.enqueueAndShow(view.Tracks)
	})
	if err != nil || len(view.Tracks) == 0 {
		playBtn.Disable()
		queueBtn.Disable()
	}
	nowChip := b.newAlbumNowChip()
	actionRow := []fyne.CanvasObject{playBtn, queueBtn}
	// Offline download ("Bandcamp mode"): pin this album into the local
	// mirror; hidden in offline mode itself, where everything shown is local.
	if dl := b.downloadControl(a); dl != nil {
		actionRow = append(actionRow, dl)
	}
	details.Add(container.NewHBox(actionRow...))
	details.Add(nowChip)

	coverSize := float32(120)
	if b.compact {
		coverSize = 72
	}
	cover := newCoverCell(b.covers)
	uid := a.UID
	if a.CoverUID != "" {
		uid = a.CoverUID
	}
	cover.show(uid)
	coverBox := container.NewGridWrap(fyne.NewSize(coverSize, coverSize), cover)

	back := widget.NewButtonWithIcon("Albums", theme.NavigateBackIcon(), b.showBrowse)
	body := container.NewBorder(nil, nil, coverBox, nil, details)
	return container.NewVBox(container.NewHBox(back), body, widget.NewSeparator())
}

// buildTrackListHeader is the minimal header for a flat track list (search
// results, history): no release metadata or picker, because the list is not an
// album.
func (b *browsePage) buildTrackListHeader(title string, tracks []data.Track, err error) fyne.CanvasObject {
	titleLbl := widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	subtitle := fmt.Sprintf("%d %s", len(tracks), plural(len(tracks), "track", "tracks"))
	if total := totalDuration(tracks); total > 0 {
		subtitle = joinDot(subtitle, formatDuration(total))
	}
	sub := widget.NewLabel(subtitle)
	sub.Importance = widget.LowImportance

	playBtn := widget.NewButtonWithIcon("Play all", theme.MediaPlayIcon(), func() {
		b.playAlbumAndShow(tracks)
	})
	playBtn.Importance = widget.HighImportance
	queueBtn := widget.NewButtonWithIcon("Add to playlist", theme.ContentAddIcon(), func() {
		b.enqueueAndShow(tracks)
	})
	if err != nil || len(tracks) == 0 {
		playBtn.Disable()
		queueBtn.Disable()
	}
	nowChip := b.newAlbumNowChip()
	back := widget.NewButtonWithIcon("Albums", theme.NavigateBackIcon(), b.showBrowse)
	return container.NewVBox(
		container.NewHBox(back),
		titleLbl,
		sub,
		container.NewHBox(playBtn, queueBtn),
		nowChip,
		widget.NewSeparator(),
	)
}

// newAlbumNowChip builds the "Now playing: …" button shared by the album and
// flat track-list headers.
func (b *browsePage) newAlbumNowChip() *widget.Button {
	chip := widget.NewButtonWithIcon("", theme.MediaPlayIcon(), func() {
		if b.onNowPlayingChip != nil {
			b.onNowPlayingChip()
		}
	})
	chip.Importance = widget.LowImportance
	chip.Alignment = widget.ButtonAlignLeading
	chip.Hide()
	b.albumPlaying = chip
	return chip
}

// buildReleasePicker renders the release selector when the album has more than
// one release. The visible labels are unique: an unlikely duplicate gets a
// short UID suffix so selecting never lands on the wrong release.
func (b *browsePage) buildReleasePicker(view data.AlbumView) fyne.CanvasObject {
	if len(view.Releases) < 2 {
		return nil
	}
	labels := make([]string, 0, len(view.Releases))
	byLabel := make(map[string]data.Album, len(view.Releases))
	for _, rel := range view.Releases {
		label := releaseOptionLabel(rel)
		if _, dup := byLabel[label]; dup {
			label += " · " + shortUID(rel.UID)
		}
		labels = append(labels, label)
		byLabel[label] = rel
	}
	sel := widget.NewSelect(labels, func(label string) {
		if b.releaseEcho {
			return
		}
		if rel, ok := byLabel[label]; ok {
			b.openAlbumRelease(rel)
		}
	})
	sel.PlaceHolder = "Choose release"
	for _, label := range labels {
		if rel := byLabel[label]; rel.UID == view.Album.UID {
			b.releaseEcho = true
			sel.SetSelected(label)
			b.releaseEcho = false
			break
		}
	}
	b.releaseSelect = sel
	b.releaseByLabel = byLabel
	caption := widget.NewLabel("Release")
	caption.Importance = widget.LowImportance
	return container.NewVBox(caption, sel)
}

// albumTitle keeps the cue-image special case: a single image opened from the
// file tree shows the CUE sheet's album title rather than the file name.
func albumTitle(a data.Album, tracks []data.Track) string {
	title := a.Display()
	if a.Kind == data.AlbumTrack && len(tracks) > 1 {
		if album := commonAlbum(tracks); album != "" {
			title = album
		}
	}
	return title
}

// albumTechLine summarizes a release's audio: format, average bitrate, track
// count, total time and size. Values stored on the album row win; missing ones
// are derived from the loaded tracks.
func albumTechLine(a data.Album, tracks []data.Track) string {
	tech := data.AlbumTech(tracks)
	format := a.AudioFormat
	if format == "" {
		format = tech.Format
	}
	parts := make([]string, 0, 5)
	if format != "" {
		parts = append(parts, format)
	}
	br := a.BitrateKbps
	if br == 0 {
		br = tech.AvgKbps
	}
	if br > 0 {
		lo, hi := a.BitrateMin, a.BitrateMax
		if lo == 0 {
			lo = tech.MinKbps
		}
		if hi == 0 {
			hi = tech.MaxKbps
		}
		if hi > 0 && lo > 0 && hi-lo > maxInt(24, lo/8) {
			parts = append(parts, fmt.Sprintf("~%d–%d kbps", lo, hi))
		} else {
			parts = append(parts, fmt.Sprintf("~%d kbps", br))
		}
	}
	n := a.TrackCount
	if n == 0 {
		n = len(tracks)
	}
	if n > 0 {
		parts = append(parts, fmt.Sprintf("%d %s", n, plural(n, "track", "tracks")))
	}
	if d := a.Duration; d > 0 {
		parts = append(parts, formatDuration(d))
	} else if d := totalDuration(tracks); d > 0 {
		parts = append(parts, formatDuration(d))
	}
	size := a.TotalSize
	if size == 0 {
		size = tech.Size
	}
	if size > 0 {
		parts = append(parts, formatBytes(size))
	}
	return strings.Join(parts, " · ")
}

// releaseDescriptor renders the release's MusicBrainz/edition descriptors.
func releaseDescriptor(a data.Album) string {
	parts := make([]string, 0, 5)
	add := func(s string) {
		if s != "" && !containsString(parts, s) {
			parts = append(parts, s)
		}
	}
	add(a.ReleaseFormat)
	add(a.ReleaseType)
	add(a.ReleaseDate)
	add(a.ReleaseCountry)
	add(a.ReleaseStatus)
	add(a.ReleaseEdition)
	return strings.Join(parts, " · ")
}

// releaseOptionLabel is the compact one-line description used in the picker:
// year/edition, medium, audio format, bitrate and track count.
func releaseOptionLabel(a data.Album) string {
	parts := make([]string, 0, 5)
	if a.Year != "" {
		parts = append(parts, a.Year)
	}
	if a.ReleaseEdition != "" {
		parts = append(parts, a.ReleaseEdition)
	}
	add := func(s string) {
		if s != "" && !containsString(parts, s) {
			parts = append(parts, s)
		}
	}
	add(a.ReleaseFormat)
	add(a.AudioFormat)
	if a.BitrateKbps > 0 {
		add(fmt.Sprintf("~%d kbps", a.BitrateKbps))
	}
	if a.TrackCount > 0 {
		add(fmt.Sprintf("%d tracks", a.TrackCount))
	}
	if len(parts) == 0 {
		return a.Display()
	}
	return strings.Join(parts, " · ")
}

// albumChips renders the release's tags and genres as a horizontally
// scrollable row. Buttons (rather than a wrap layout) keep the height fixed
// and avoid the known Fyne wrap/dialog sizing trap.
func albumChips(a data.Album) fyne.CanvasObject {
	var values []string
	seen := map[string]bool{}
	add := func(v string) {
		v = strings.TrimSpace(v)
		if v == "" {
			return
		}
		k := strings.ToLower(v)
		if seen[k] {
			return
		}
		seen[k] = true
		if k == "favorite" {
			v = "★ favorite"
		}
		values = append(values, v)
	}
	for _, t := range a.Tags {
		add(t)
	}
	for _, g := range a.Genres {
		add(g)
	}
	if len(values) == 0 {
		return nil
	}
	objs := make([]fyne.CanvasObject, 0, len(values))
	for _, v := range values {
		btn := widget.NewButton(v, func() {})
		btn.Importance = widget.LowImportance
		objs = append(objs, btn)
	}
	return container.NewHScroll(container.NewHBox(objs...))
}

func joinDot(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + " · " + b
}

func totalDuration(tracks []data.Track) float64 {
	var total float64
	for _, t := range tracks {
		total += t.Duration
	}
	return total
}

func formatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

func containsString(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}

func shortUID(uid string) string {
	if len(uid) <= 8 {
		return uid
	}
	return uid[:8]
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
