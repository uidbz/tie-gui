package ui

// Tag explorer presentational widgets: the count-scaled cloud entry, its
// favorite star, and the virtualized list row. The explorer owns the data and
// selection state; these widgets only render and report taps.

import (
	"fmt"
	"image/color"
	"math"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/uidbz/tie-gui/tiestyle"
)

const (
	cloudTagPad    = 6
	cloudTagMinTap = 30
	cloudNameMax   = 18
	tagRowHeight   = 42
)

// tagExplorerTag is one row/cell of the explorer's tag browser. It is a
// snapshot: toggling a filter rebuilds these from the index.
type tagExplorerTag struct {
	Name      string
	Count     int
	LastAdded time.Time
	Favorite  bool
	Included  bool
	Excluded  bool
	Unused    bool
}

// cloudFontSize maps an album count onto a cloud font size with a sqrt curve:
// the most-used tag is large, but a long tail is still readable rather than
// collapsing to one size.
func cloudFontSize(count, maxCount int) float32 {
	base := theme.TextSize()
	if count <= 0 {
		return base
	}
	if maxCount <= 1 {
		return base + 4
	}
	ratio := math.Sqrt(float64(count) / float64(maxCount))
	return base + float32(ratio)*(base+2)
}

// cloudTag is one tappable tag in the cloud.
type cloudTag struct {
	widget.BaseWidget

	name     string
	fontSize float32
	included bool
	excluded bool
	favorite bool
	unused   bool
	strong   bool
	hover    bool

	onTap  func()
	onMenu func(fyne.CanvasObject)
}

func newCloudTag(tag tagExplorerTag, size float32, onTap func(), onMenu func(fyne.CanvasObject)) *cloudTag {
	t := &cloudTag{
		name:     tag.Name,
		fontSize: size,
		included: tag.Included,
		excluded: tag.Excluded,
		favorite: tag.Favorite,
		unused:   tag.Unused,
		strong:   tag.Count > 0 && size >= theme.TextSize()+8,
		onTap:    onTap,
		onMenu:   onMenu,
	}
	t.ExtendBaseWidget(t)
	return t
}

func (t *cloudTag) setState(included, excluded, favorite bool) {
	if t.included == included && t.excluded == excluded && t.favorite == favorite {
		return
	}
	t.included, t.excluded, t.favorite = included, excluded, favorite
	t.Refresh()
}

func (t *cloudTag) label() string {
	name := t.name
	if runes := []rune(name); len(runes) > cloudNameMax {
		name = string(runes[:cloudNameMax]) + "…"
	}
	if t.favorite {
		return "★ " + name
	}
	return name
}

func (t *cloudTag) textStyle() fyne.TextStyle {
	return fyne.TextStyle{Bold: t.included || t.favorite || t.strong, Italic: t.excluded}
}

func (t *cloudTag) MinSize() fyne.Size {
	measured := fyne.MeasureText(t.label(), t.fontSize, t.textStyle())
	return fyne.NewSize(measured.Width+cloudTagPad*2,
		fyne.Max(measured.Height+cloudTagPad, cloudTagMinTap))
}

func (t *cloudTag) Tapped(*fyne.PointEvent) {
	if t.onTap != nil {
		t.onTap()
	}
}

func (t *cloudTag) TappedSecondary(*fyne.PointEvent) {
	if t.onMenu != nil {
		t.onMenu(t)
	}
}

func (t *cloudTag) MouseIn(*desktop.MouseEvent) {
	t.hover = true
	t.Refresh()
}

func (t *cloudTag) MouseMoved(*desktop.MouseEvent) {}

func (t *cloudTag) MouseOut() {
	t.hover = false
	t.Refresh()
}

func (t *cloudTag) Cursor() desktop.Cursor { return desktop.PointerCursor }

func (t *cloudTag) CreateRenderer() fyne.WidgetRenderer {
	return &cloudTagRenderer{
		tag:  t,
		bg:   canvas.NewRectangle(color.Transparent),
		text: canvas.NewText("", theme.Color(theme.ColorNameForeground)),
	}
}

type cloudTagRenderer struct {
	tag  *cloudTag
	bg   *canvas.Rectangle
	text *canvas.Text
}

func (r *cloudTagRenderer) Layout(size fyne.Size) {
	r.bg.Resize(size)
	r.bg.Move(fyne.NewPos(0, 0))
	textSize := r.text.MinSize()
	r.text.Resize(textSize)
	r.text.Move(fyne.NewPos((size.Width-textSize.Width)/2, (size.Height-textSize.Height)/2))
}

func (r *cloudTagRenderer) MinSize() fyne.Size { return r.tag.MinSize() }

func (r *cloudTagRenderer) Refresh() {
	t := r.tag
	r.text.Text = t.label()
	r.text.TextSize = t.fontSize
	r.text.TextStyle = t.textStyle()
	r.text.Color = theme.Color(theme.ColorNameForeground)
	if t.unused && !t.favorite {
		r.text.Color = theme.Color(theme.ColorNameDisabled)
	} else if t.excluded {
		r.text.Color = theme.Color(theme.ColorNameError)
	} else if t.included {
		r.text.Color = theme.Color(theme.ColorNamePrimary)
	}
	r.text.Refresh()

	switch {
	case t.included:
		r.bg.FillColor = theme.Color(tiestyle.ColorOKWash)
	case t.excluded:
		r.bg.FillColor = theme.Color(tiestyle.ColorErrWash)
	case t.hover:
		r.bg.FillColor = theme.Color(theme.ColorNameHover)
	case t.favorite:
		r.bg.FillColor = theme.Color(tiestyle.ColorAccentWash)
	default:
		r.bg.FillColor = color.Transparent
	}
	r.bg.CornerRadius = 5
	r.bg.Refresh()
	r.Layout(r.tag.Size())
}

func (r *cloudTagRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.bg, r.text} }
func (r *cloudTagRenderer) Destroy()                     {}

// tagStar is a compact ☆/★ toggle that, like tagselection's star, does not
// take keyboard focus.
type tagStar struct {
	widget.BaseWidget
	label   *canvas.Text
	starred bool
	onTap   func()
}

func newTagStar(starred bool, onTap func()) *tagStar {
	s := &tagStar{starred: starred, onTap: onTap}
	s.label = canvas.NewText("☆", theme.Color(theme.ColorNameForeground))
	s.label.TextSize = theme.TextSize() + 2
	s.ExtendBaseWidget(s)
	return s
}

func (s *tagStar) setStarred(starred bool) {
	if s.starred == starred {
		return
	}
	s.starred = starred
	s.Refresh()
}

func (s *tagStar) Tapped(*fyne.PointEvent) {
	if s.onTap != nil {
		s.onTap()
	}
}

func (s *tagStar) Cursor() desktop.Cursor { return desktop.PointerCursor }

func (s *tagStar) MinSize() fyne.Size {
	return fyne.NewSize(theme.TextSize()*2, theme.TextSize()*2)
}

func (s *tagStar) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(s.label)
}

func (s *tagStar) Refresh() {
	if s.starred {
		s.label.Text = "★"
		s.label.Color = theme.Color(theme.ColorNamePrimary)
	} else {
		s.label.Text = "☆"
		s.label.Color = theme.Color(theme.ColorNameDisabled)
	}
	s.label.TextSize = theme.TextSize() + 2
	s.label.Refresh()
}

// tagListRow is one virtualized list entry: name, album count, last-added age
// and a favorite star. The whole row toggles the include filter; the star is
// its own tap target.
type tagListRow struct {
	widget.BaseWidget

	data    tagExplorerTag
	content fyne.CanvasObject
	bg      *canvas.Rectangle
	name    *widget.Label
	meta    *widget.Label
	star    *tagStar
	hover   bool

	onTap  func(name string)
	onMenu func(fyne.CanvasObject, string)
}

func newTagListRow(onTap func(name string), onStar func(name string, starred bool), onMenu func(fyne.CanvasObject, string)) *tagListRow {
	r := &tagListRow{
		bg:     canvas.NewRectangle(color.Transparent),
		name:   widget.NewLabel(""),
		meta:   widget.NewLabel(""),
		onTap:  onTap,
		onMenu: onMenu,
	}
	r.bg.CornerRadius = 4
	r.name.Truncation = fyne.TextTruncateEllipsis
	r.name.TextStyle = fyne.TextStyle{Bold: true}
	r.meta.Alignment = fyne.TextAlignTrailing
	r.meta.Importance = widget.LowImportance
	r.star = newTagStar(false, func() {
		if r.data.Name != "" {
			onStar(r.data.Name, !r.data.Favorite)
		}
	})
	left := container.NewBorder(nil, nil, nil, container.NewHBox(r.meta, r.star), r.name)
	r.content = container.NewStack(r.bg, container.New(tagRowLayout{}, container.NewPadded(left)))
	r.ExtendBaseWidget(r)
	return r
}

func (r *tagListRow) setData(tag tagExplorerTag) {
	r.data = tag
	r.name.SetText(tag.Name)
	r.name.TextStyle = fyne.TextStyle{Bold: tag.Included || tag.Favorite}
	r.meta.SetText(tagRowMeta(tag))
	r.star.setStarred(tag.Favorite)
	r.Refresh()
}

func (r *tagListRow) Tapped(*fyne.PointEvent) {
	if r.onTap != nil && r.data.Name != "" {
		r.onTap(r.data.Name)
	}
}

func (r *tagListRow) TappedSecondary(*fyne.PointEvent) {
	if r.onMenu != nil && r.data.Name != "" {
		r.onMenu(r, r.data.Name)
	}
}

func (r *tagListRow) MouseIn(*desktop.MouseEvent) {
	r.hover = true
	r.Refresh()
}

func (r *tagListRow) MouseMoved(*desktop.MouseEvent) {}

func (r *tagListRow) MouseOut() {
	r.hover = false
	r.Refresh()
}

func (r *tagListRow) Cursor() desktop.Cursor { return desktop.PointerCursor }

func (r *tagListRow) MinSize() fyne.Size {
	return fyne.NewSize(220, tagRowHeight)
}

func (r *tagListRow) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(r.content)
}

func (r *tagListRow) Refresh() {
	switch {
	case r.data.Included:
		r.bg.FillColor = theme.Color(tiestyle.ColorOKWash)
	case r.data.Excluded:
		r.bg.FillColor = theme.Color(tiestyle.ColorErrWash)
	case r.hover:
		r.bg.FillColor = theme.Color(theme.ColorNameHover)
	default:
		r.bg.FillColor = color.Transparent
	}
	r.bg.Refresh()
	if r.data.Unused {
		r.name.Importance = widget.LowImportance
	} else {
		r.name.Importance = widget.MediumImportance
	}
	r.name.Refresh()
	r.meta.Refresh()
	r.content.Refresh()
}

// tagRowMeta is the list row's secondary line: usage count and the newest
// album age, or "unused" for a registry tag with no albums.
func tagRowMeta(tag tagExplorerTag) string {
	if tag.Unused {
		return "unused"
	}
	meta := countLabel(tag.Count, "album")
	if !tag.LastAdded.IsZero() {
		meta += " · " + tagAge(tag.LastAdded)
	}
	return meta
}

// tagAge renders a tag's newest-album time as a compact relative age.
func tagAge(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	d := time.Since(t)
	switch {
	case d < time.Hour:
		return "just now"
	case d < 48*time.Hour:
		return "today"
	case d < 14*24*time.Hour:
		return countLabel(int(d/(24*time.Hour)), "day")
	case d < 60*24*time.Hour:
		return countLabel(int(d/(7*24*time.Hour)), "week")
	case d < 2*365*24*time.Hour:
		return countLabel(int(d/(30*24*time.Hour)), "month")
	default:
		return countLabel(int(d/(365*24*time.Hour)), "year")
	}
}

// countLabel renders "1 album", "2 albums".
func countLabel(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// tagRowLayout gives its child a minimum height so a list row stays a
// finger-sized target while the labels keep their natural height.
type tagRowLayout struct{}

func (tagRowLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var w, h float32
	for _, o := range objs {
		m := o.MinSize()
		w = max(w, m.Width)
		h = max(h, m.Height)
	}
	return fyne.NewSize(w, fyne.Max(h, tagRowHeight))
}

func (tagRowLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	for _, o := range objs {
		o.Move(fyne.NewPos(0, 0))
		o.Resize(size)
	}
}
