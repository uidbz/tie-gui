package ui

// comboSearch is tie-audio's single search bar. It combines tag-filter
// suggestions (from the sidebar's tag trie) with free-text library search, so
// the sidebar/drawer no longer needs a separate "search tags" field beside the
// album search row. It lives in the desktop wall header and at the top of the
// compact Tags drawer (the same widget in two slots, whichever layout is on
// screen).

import (
	"image/color"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/uidbz/tie-gui/tagselection"
)

const (
	comboMaxTagRows = 8
	comboSearchWait = 400 * time.Millisecond
)

// comboEntry is the text field inside a comboSearch. It intercepts the
// navigation keys so the dropdown can be driven without leaving the field.
type comboEntry struct {
	widget.Entry
	onDown   func()
	onUp     func()
	onEnter  func()
	onEscape func()
}

func newComboEntry() *comboEntry {
	e := &comboEntry{}
	e.PlaceHolder = "Search tags, albums, artists, tracks…"
	e.ExtendBaseWidget(e)
	return e
}

func (e *comboEntry) TypedKey(key *fyne.KeyEvent) {
	switch key.Name {
	case fyne.KeyDown:
		if e.onDown != nil {
			e.onDown()
		}
	case fyne.KeyUp:
		if e.onUp != nil {
			e.onUp()
		}
	case fyne.KeyReturn, fyne.KeyEnter:
		if e.onEnter != nil {
			e.onEnter()
		}
	case fyne.KeyEscape:
		if e.onEscape != nil {
			e.onEscape()
		}
	default:
		e.Entry.TypedKey(key)
	}
}

// comboRow is one tappable suggestion row in the combo dropdown. A custom
// widget (rather than widget.Button) lets the label truncate ellipsis in a
// narrow drawer and avoids stealing keyboard focus from the entry.
type comboRow struct {
	widget.BaseWidget
	label       *widget.Label
	icon        *widget.Icon
	bg          *canvas.Rectangle
	content     fyne.CanvasObject
	highlighted bool
	onTap       func()
}

func newComboRow(text string, icon fyne.Resource, onTap func()) *comboRow {
	r := &comboRow{onTap: onTap}
	r.label = widget.NewLabel(text)
	r.label.Truncation = fyne.TextTruncateEllipsis
	var content fyne.CanvasObject = r.label
	if icon != nil {
		r.icon = widget.NewIcon(icon)
		content = container.NewBorder(nil, nil, r.icon, nil, r.label)
	}
	r.bg = canvas.NewRectangle(color.Transparent)
	r.bg.CornerRadius = 4
	r.content = container.NewStack(r.bg, container.NewPadded(content))
	r.ExtendBaseWidget(r)
	return r
}

func (r *comboRow) MinSize() fyne.Size {
	return fyne.NewSize(120, 34)
}

func (r *comboRow) Tapped(*fyne.PointEvent) {
	if r.onTap != nil {
		r.onTap()
	}
}

func (r *comboRow) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(r.content)
}

func (r *comboRow) setHighlighted(on bool) {
	if r.highlighted == on {
		return
	}
	r.highlighted = on
	r.Refresh()
}

func (r *comboRow) Refresh() {
	if r.highlighted {
		r.bg.FillColor = theme.Color(theme.ColorNameSelection)
	} else {
		r.bg.FillColor = color.Transparent
	}
	r.bg.Refresh()
	r.BaseWidget.Refresh()
}

type comboSearch struct {
	widget.BaseWidget
	page *browsePage
	// live enables search-as-you-type debouncing (desktop header). The compact
	// drawer submits explicitly, closing the drawer so the result wall is
	// visible instead of searching behind an open drawer.
	live bool

	entry      *comboEntry
	submitBtn  *widget.Button
	row        *fyne.Container
	resultsBg  *canvas.Rectangle
	resultsBox *fyne.Container
	panel      *fyne.Container
	content    *fyne.Container

	rows       []*comboRow
	tags       []string
	hasAction  bool
	focusIndex int
	query      string
	echo       bool
	timer      *time.Timer

	onSearch         func(string)
	onMinSizeChanged func()
}

func newComboSearch(page *browsePage, live bool) *comboSearch {
	c := &comboSearch{page: page, live: live, focusIndex: -1}
	if page != nil {
		c.onSearch = page.startSearch
	}
	c.entry = newComboEntry()
	c.entry.onDown = func() { c.moveFocus(1) }
	c.entry.onUp = func() { c.moveFocus(-1) }
	c.entry.onEnter = c.enter
	c.entry.onEscape = func() {
		c.hideResults()
		if c.page != nil && c.page.win != nil {
			c.page.win.Canvas().Unfocus()
		}
	}
	c.entry.OnSubmitted = func(string) { c.enter() }
	c.entry.OnChanged = func(s string) {
		if c.echo {
			c.echo = false
			return
		}
		c.query = s
		c.focusIndex = -1
		c.rebuildResults(s)
		if c.live {
			c.scheduleSearch(s)
		}
	}

	c.submitBtn = widget.NewButtonWithIcon("", theme.SearchIcon(), c.enter)
	c.submitBtn.Importance = widget.HighImportance
	c.row = container.NewBorder(nil, nil, nil, c.submitBtn, c.entry)

	c.resultsBox = container.NewVBox()
	c.resultsBg = canvas.NewRectangle(theme.Color(theme.ColorNameMenuBackground))
	c.resultsBg.StrokeColor = theme.Color(theme.ColorNameInputBorder)
	c.resultsBg.StrokeWidth = 1
	c.resultsBg.CornerRadius = 6
	c.panel = container.NewStack(c.resultsBg, container.NewPadded(c.resultsBox))
	c.panel.Hide()
	c.content = container.NewVBox(c.row, c.panel)
	c.ExtendBaseWidget(c)
	return c
}

// Text returns the current query text.
func (c *comboSearch) Text() string { return c.entry.Text }

// SetText programs the query without firing a library search or suggestion
// dropdown (used when a search is started/cleared from elsewhere).
func (c *comboSearch) SetText(s string) {
	if c.entry.Text != s {
		c.echo = true
		c.entry.SetText(s)
		if c.echo {
			c.echo = false // SetText did not fire OnChanged synchronously
		}
	}
	c.query = s
	c.stopTimer()
	c.hideResults()
}

// Focus focuses the text field (used by the toolbar/menu search entry points).
func (c *comboSearch) Focus() {
	if c.page != nil && c.page.win != nil {
		c.page.win.Canvas().Focus(c.entry)
	}
}

func (c *comboSearch) stopTimer() {
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
}

func (c *comboSearch) scheduleSearch(s string) {
	c.stopTimer()
	c.timer = time.AfterFunc(comboSearchWait, func() {
		fyne.Do(func() {
			if c.page == nil || c.entry.Text != s {
				return
			}
			c.page.startSearch(s)
		})
	})
}

func (c *comboSearch) MinSize() fyne.Size {
	return c.content.MinSize()
}

func (c *comboSearch) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(c.content)
}

func (c *comboSearch) Refresh() {
	c.resultsBg.FillColor = theme.Color(theme.ColorNameMenuBackground)
	c.resultsBg.StrokeColor = theme.Color(theme.ColorNameInputBorder)
	c.resultsBg.Refresh()
	c.BaseWidget.Refresh()
}

func (c *comboSearch) relayout() {
	c.Resize(c.MinSize())
	c.Refresh()
	canvas.Refresh(c)
	if c.onMinSizeChanged != nil {
		c.onMinSizeChanged()
	}
}

// rebuildResults updates the dropdown rows for the query: matching tags
// (tap/arrow to filter by them) plus a library-search action row.
func (c *comboSearch) rebuildResults(raw string) {
	q := strings.TrimSpace(raw)
	var tags []string
	if q != "" && c.page != nil && c.page.ts != nil {
		tags = c.page.ts.MatchingTags(q)
		if len(tags) > comboMaxTagRows {
			tags = tags[:comboMaxTagRows]
		}
	}
	showAction := len([]rune(q)) >= 2
	wasVisible := c.panel.Visible()
	oldCount := len(c.resultsBox.Objects)

	c.tags = tags
	c.hasAction = showAction
	c.rows = c.rows[:0]
	rows := make([]fyne.CanvasObject, 0, len(tags)+1)
	for _, tag := range tags {
		tag := tag
		row := newComboRow(tag, nil, func() { c.chooseTag(tag) })
		rows = append(rows, row)
		c.rows = append(c.rows, row)
	}
	if showAction {
		label := "Search library for “" + q + "”"
		row := newComboRow(label, theme.SearchIcon(), func() { c.submitLibrary(q) })
		rows = append(rows, row)
		c.rows = append(c.rows, row)
	}
	c.resultsBox.Objects = rows
	if len(rows) == 0 {
		c.panel.Hide()
	} else {
		c.panel.Show()
	}
	c.applyHighlight()
	c.resultsBox.Refresh()

	if wasVisible != c.panel.Visible() || oldCount != len(rows) {
		c.relayout()
	} else {
		c.content.Refresh()
	}
}

func (c *comboSearch) applyHighlight() {
	for i, row := range c.rows {
		row.setHighlighted(i == c.focusIndex)
	}
}

func (c *comboSearch) moveFocus(delta int) {
	n := len(c.rows)
	if n == 0 {
		return
	}
	if c.focusIndex < 0 {
		if delta > 0 {
			c.focusIndex = 0
		} else {
			c.focusIndex = n - 1
		}
	} else {
		c.focusIndex = (c.focusIndex + delta + n) % n
	}
	c.applyHighlight()
}

func (c *comboSearch) enter() {
	if c.focusIndex >= 0 && c.focusIndex < len(c.rows) {
		if c.focusIndex < len(c.tags) {
			c.chooseTag(c.tags[c.focusIndex])
		} else {
			c.submitLibrary(strings.TrimSpace(c.entry.Text))
		}
		return
	}
	c.submitLibrary(strings.TrimSpace(c.entry.Text))
}

func (c *comboSearch) chooseTag(tag string) {
	c.stopTimer()
	c.hideResults()
	c.SetText("")
	if c.page != nil && c.page.ts != nil {
		c.page.ts.AddSelected(tagselection.NewTagItemData(tag))
	}
}

func (c *comboSearch) submitLibrary(q string) {
	q = strings.TrimSpace(q)
	if q == "" {
		return
	}
	c.stopTimer()
	c.hideResults()
	if c.page == nil {
		return
	}
	if c.page.compact {
		c.page.closeSidebar()
		if c.page.win != nil {
			c.page.win.Canvas().Unfocus()
		}
	}
	if c.onSearch != nil {
		c.onSearch(q)
	}
}

func (c *comboSearch) hideResults() {
	c.focusIndex = -1
	c.tags = nil
	c.hasAction = false
	c.rows = nil
	c.resultsBox.Objects = nil
	wasVisible := c.panel.Visible()
	c.panel.Hide()
	c.resultsBox.Refresh()
	if wasVisible {
		c.relayout()
	} else {
		c.content.Refresh()
	}
}
