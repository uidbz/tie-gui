package ui

import (
	"image"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// nowPlayingPage is the compact layout's full-screen player: a large cover, the
// track metadata, and — the point of the page — a seek slider and a volume
// slider that each span the whole screen width. On a phone those two controls
// are unusable squeezed into a bar beside the transport buttons, which is the
// pain point this page exists to fix.
//
// The page is a transportView like the bars, so it stays in step with the
// player whether it is on screen or not; the shell simply swaps the window
// content to it.
type nowPlayingPage struct {
	object fyne.CanvasObject

	cover    *coverView
	play     *transportButton
	seek     *widget.Slider
	volume   *widget.Slider
	pos      *widget.Label
	dur      *widget.Label
	title    *widget.Label
	subtitle *widget.Label

	// coverArea/controlsColumn are repositioned by nowPlayingLayout. playlist,
	// when set, is the album-grouped queue shown beside the cover in landscape.
	coverArea      fyne.CanvasObject
	controlsColumn fyne.CanvasObject
	body           *fyne.Container
	playlist       fyne.CanvasObject
}

// newNowPlayingPage builds the page. back is invoked by its Back button (and by
// the shell for the Android back key / edge swipe).
func newNowPlayingPage(p *player, back func()) *nowPlayingPage {
	n := &nowPlayingPage{
		cover:    newCoverView(0), // fills the page's center
		seek:     p.newSeekSlider(),
		volume:   p.newVolumeSlider(),
		pos:      widget.NewLabel("0:00"),
		dur:      widget.NewLabel("0:00"),
		title:    widget.NewLabelWithStyle("Nothing playing", fyne.TextAlignCenter, fyne.TextStyle{Bold: true}),
		subtitle: widget.NewLabelWithStyle("", fyne.TextAlignCenter, fyne.TextStyle{}),
	}
	n.title.Truncation = fyne.TextTruncateEllipsis
	n.subtitle.Truncation = fyne.TextTruncateEllipsis

	backBtn := widget.NewButtonWithIcon("", theme.NavigateBackIcon(), back)
	backBtn.Importance = widget.LowImportance
	header := container.NewBorder(nil, nil, backBtn, nil,
		widget.NewLabelWithStyle("Now playing", fyne.TextAlignCenter, fyne.TextStyle{Bold: true}))

	prev := newTransportButton(theme.MediaSkipPreviousIcon(), nowPlayingButton, false, func() { p.previous() })
	n.play = newTransportButton(theme.MediaPlayIcon(), nowPlayingPlay, true, p.togglePlay)
	next := newTransportButton(theme.MediaSkipNextIcon(), nowPlayingButton, false, func() { p.next() })
	stop := newTransportButton(theme.MediaStopIcon(), nowPlayingButton, false, func() { p.stop() })
	controls := container.NewCenter(container.New(
		layout.NewCustomPaddedHBoxLayout(12),
		prev,
		n.play,
		next,
		stop,
	))

	// Both sliders get the full width: the seek times go *under* the slider
	// rather than beside it, and the volume icon is the only thing sharing the
	// volume row.
	times := container.NewBorder(nil, nil, n.pos, n.dur, nil)
	seekBox := container.NewVBox(n.seek, times)
	volBox := container.NewBorder(nil, nil, widget.NewIcon(theme.VolumeUpIcon()), nil, n.volume)

	bottom := container.NewVBox(
		n.title,
		n.subtitle,
		seekBox,
		controls,
		volBox,
	)

	// A swipe down over the cover leaves the page, mirroring the swipe up that
	// opened it from the mini bar.
	coverArea := container.NewStack(newSwipeDownArea(back), container.NewPadded(n.cover.object))
	// The controls column must span its whole area: wrapping it in NewCenter
	// sizes it to the transport buttons' MinSize, which caps both sliders to
	// the width of the play controls instead of the screen. Spacers keep the
	// block vertically centered in landscape while letting the VBox stretch
	// horizontally in both orientations.
	controlsColumn := container.NewVBox(layout.NewSpacer(), bottom, layout.NewSpacer())
	n.coverArea = coverArea
	n.controlsColumn = controlsColumn
	n.body = container.New(nowPlayingLayout{}, coverArea, controlsColumn)

	n.object = container.NewBorder(header, nil, nil, nil, n.body)
	return n
}

// setPlaylist installs the queue pane shown beside the cover in landscape.
// Called by the App once the queue page exists.
func (n *nowPlayingPage) setPlaylist(playlist fyne.CanvasObject) {
	n.playlist = playlist
	objs := []fyne.CanvasObject{n.coverArea, n.controlsColumn}
	if playlist != nil {
		objs = append(objs, playlist)
	}
	n.body.Objects = objs
	n.body.Refresh()
}

// nowPlayingLayout stacks the cover above the controls in portrait and uses a
// two-column layout in landscape. When a playlist pane is present (the compact
// landscape player), the cover and controls share the left column and the
// queue fills the right, so a phone's extra width shows the album art *and*
// what is coming next instead of only the transport controls.
type nowPlayingLayout struct{}

func (nowPlayingLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	if len(objects) < 2 {
		return
	}
	cover, controls := objects[0], objects[1]
	var playlist fyne.CanvasObject
	if len(objects) > 2 {
		playlist = objects[2]
	}
	landscape := size.Width > size.Height

	if landscape && playlist != nil {
		if !playlist.Visible() {
			playlist.Show()
		}
		leftW := size.Width * 0.46
		if leftW < 240 {
			leftW = 240
		}
		if leftW > 560 {
			leftW = 560
		}
		if leftW > size.Width {
			leftW = size.Width
		}
		controlsH := controls.MinSize().Height
		if controlsH > size.Height*0.58 {
			controlsH = size.Height * 0.58
		}
		if controlsH < 0 {
			controlsH = 0
		}
		cover.Resize(fyne.NewSize(leftW, size.Height-controlsH))
		cover.Move(fyne.NewPos(0, 0))
		controls.Resize(fyne.NewSize(leftW, controlsH))
		controls.Move(fyne.NewPos(0, size.Height-controlsH))
		playlist.Resize(fyne.NewSize(size.Width-leftW, size.Height))
		playlist.Move(fyne.NewPos(leftW, 0))
		return
	}
	if playlist != nil && playlist.Visible() {
		playlist.Hide()
	}
	if landscape {
		half := size.Width / 2
		cover.Resize(fyne.NewSize(half, size.Height))
		cover.Move(fyne.NewPos(0, 0))
		controls.Resize(fyne.NewSize(size.Width-half, size.Height))
		controls.Move(fyne.NewPos(half, 0))
		return
	}
	h := controls.MinSize().Height
	if h > size.Height*0.6 {
		h = size.Height * 0.6
	}
	cover.Resize(fyne.NewSize(size.Width, size.Height-h))
	cover.Move(fyne.NewPos(0, 0))
	controls.Resize(fyne.NewSize(size.Width, h))
	controls.Move(fyne.NewPos(0, size.Height-h))
}

func (nowPlayingLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	if len(objects) < 2 {
		return fyne.Size{}
	}
	cover, controls := objects[0], objects[1]
	c := controls.MinSize()
	cv := cover.MinSize()
	// The playlist's width is deliberately ignored: in portrait it is hidden,
	// and including it would force a phone's portrait window wider.
	return fyne.NewSize(fyne.Max(c.Width, cv.Width), c.Height+cv.Height)
}

func (n *nowPlayingPage) Object() fyne.CanvasObject { return n.object }

func (n *nowPlayingPage) apply(st transportState) {
	applyPlayIcon(n.play, st.playing)
	n.title.SetText(st.title)
	sub := st.subtitle
	if st.buffering {
		sub = loadingText
	}
	n.subtitle.SetText(sub)
	applySeek(n.seek, n.pos, n.dur, st)
	if st.applyVolume {
		n.volume.SetValue(st.volume)
	}
}

func (n *nowPlayingPage) setCover(img image.Image) { n.cover.set(img) }
