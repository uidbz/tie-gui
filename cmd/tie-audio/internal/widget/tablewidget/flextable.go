package tablewidget

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"

	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"

	"image/color"
	"sort"
	"time"

	"fyne.io/fyne/v2/theme"
)

// doubleTapInterval is the window within which two taps on the same row count as
// a double-tap. We detect double-taps manually (see cellTapped) rather than
// implementing fyne.DoubleTappable, because that interface makes the driver
// delay every single Tapped to disambiguate — regressing the album view's
// instant single-tap-to-play.
//
// The platform's own double-click interval is used (Fyne exposes it on the
// driver), because a hard-coded 300 ms made a normal system double-click fail
// on platforms where the setting is 400–500 ms. It is clamped so a pathological
// setting cannot turn two deliberate clicks into a play command.
func doubleTapInterval() time.Duration {
	const fallback = 300 * time.Millisecond
	d := fallback
	if app := fyne.CurrentApp(); app != nil {
		if delay := app.Driver().DoubleTapDelay(); delay > d {
			d = delay
		}
	}
	if d > 700*time.Millisecond {
		d = 700 * time.Millisecond
	}
	return d
}

// currentKeyModifiers returns the keyboard modifiers held right now, or 0 on a
// driver without a keyboard (mobile). Used to give taps standard shift/ctrl
// multi-select semantics.
func currentKeyModifiers() fyne.KeyModifier {
	if d, ok := fyne.CurrentApp().Driver().(desktop.Driver); ok {
		return d.CurrentKeyModifiers()
	}
	return 0
}

// stripeAltColor returns the alternate-row background for the current theme.
// It blends the theme background toward the foreground by a small factor so the
// stripe is always visible in both light and dark variants (unlike a fixed theme
// color name such as OverlayBackground, which equals Background in light mode).
func stripeAltColor() color.Color {
	bg := theme.Color(theme.ColorNameBackground)
	fg := theme.Color(theme.ColorNameForeground)
	return blendColor(bg, fg, 0.07)
}

func blendColor(base, over color.Color, t float64) color.NRGBA {
	br, bg, bb, ba := base.RGBA()
	or, og, ob, _ := over.RGBA()
	lerp := func(a, b uint32) uint8 {
		return uint8(float64(a>>8)*(1-t) + float64(b>>8)*t)
	}
	return color.NRGBA{R: lerp(br, or), G: lerp(bg, og), B: lerp(bb, ob), A: uint8(ba >> 8)}
}

type FlexTable struct {
	widget.BaseWidget
	data  *TableData
	table *widget.Table
	// Row-interaction hooks. Row is the display-row index into the currently
	// set data. They fire from both string-mode (TableCell) and widget-mode
	// (WidgetCell) cells. OnClickSecondary receives the cell object so callers
	// can position a popup menu.
	//
	// A single tap in SelectColumn toggles row selection and fires OnClick; a
	// single tap in any other column fires OnActivate. When SelectColumn is < 0
	// (the default) every column selects and OnActivate never fires. Cells are
	// intentionally NOT DoubleTappable so a single tap fires immediately instead
	// of being delayed to disambiguate a double tap.
	OnClick          func(row int)
	OnClickSecondary func(row int, obj fyne.CanvasObject)
	OnActivate       func(row int)
	// OnDoubleTap, when set, fires on a double-tap of a row (detected manually via
	// tap timing). The queue uses it to play the double-clicked track. Single taps
	// still fire immediately for selection.
	OnDoubleTap  func(row int)
	SelectColumn int
	// OnSort, when set, is called on a header click instead of the built-in
	// in-place TableData sort. It lets a consumer that owns the backing data
	// (e.g. an external []Entry) re-sort its own source and rebuild the table.
	OnSort func(colId string, ascending bool)
	// Drag-and-drop. A drag gesture starting on a row fires OnDragStart(row); on
	// release OnDrop(row, absPos) fires with the pointer's last absolute position
	// so a consumer can hit-test it against another widget's bounds (Fyne has no
	// cross-widget drop target). Drag events keep flowing to the source cell for
	// the whole gesture, so dragPos tracks the pointer across the window.
	OnDragStart func(row int)
	OnDragMove  func(absPos fyne.Position)
	OnDrop      func(row int, absPos fyne.Position)
	// OnReorder, when set, turns a drag gesture into an intra-table row move:
	// on release the grabbed row's new index is computed from the pointer's
	// vertical travel (in whole row heights) and OnReorder(from, to) fires. It
	// takes precedence over OnDrop, which stays for cross-widget drops. The
	// pixel-delta approach is scroll-position independent within a single drag.
	OnReorder func(from, to int)
	// RowSelectable, when set, reports whether a row can be selected, dragged
	// or double-tapped. Non-selectable rows (e.g. the queue's album header
	// rows) ignore taps and drags entirely. Nil means every row is.
	RowSelectable func(row int) bool
	// DragEnabled reports whether row drag gestures are accepted. The queue
	// disables it while an album page is open, so a stray drag cannot reorder
	// the playlist. Selection and taps are unaffected. Zero value is false, so
	// NewFlexTable sets it true explicitly.
	DragEnabled   bool
	dragging      bool
	dragStartRow  int
	dragStartPos  fyne.Position
	dragRowHeight float32
	dragPos       fyne.Position
	// dragRowTop is the grabbed row's absolute top and dragTableY the table's
	// absolute top at drag start; their difference converts a row boundary to a
	// table-local Y for the drop-indicator line.
	dragRowTop float32
	dragTableY float32
	// dropLine is a thin bar drawn at the insertion boundary during a reorder
	// drag. Owned by the renderer; positioned in dragMove and hidden otherwise.
	dropLine     *canvas.Rectangle
	selectedRows map[int]bool
	// selAnchor is the pivot row for shift-range selection (the last row selected
	// without shift). -1 when there is no anchor.
	selAnchor int
	// lastTapRow/lastTapTime power manual double-tap detection.
	lastTapRow     int
	lastTapTime    time.Time
	minWidth       float32
	scroll         *container.Scroll
	w              fyne.Window
	SelectionColor color.Color
	CellBgColor    color.Color
	CellBgColorAlt color.Color
	headerBgColor  color.Color

	// Widget mode support
	widgetMode     bool
	createCellFunc func(col, row int) fyne.CanvasObject
	updateCellFunc func(col, row int, obj fyne.CanvasObject)

	// dataGen bumps on every SetData (a real data change). A WidgetCell records
	// the generation it last ran UpdateCell at; a geometry-only refresh (e.g. a
	// column-resize drag, which forces a full re-render of every visible cell)
	// then skips the per-cell UpdateCell VM round-trip because the content is
	// unchanged. This is the difference between fluid and choppy column resizing.
	dataGen int

	// sortCol/sortAsc hold the current header sort state. They live on the
	// FlexTable (not the TableData) so they survive SetData, which swaps in a
	// fresh TableData on every page load and would otherwise reset the sort
	// direction and erase the header arrow.
	sortCol string
	sortAsc bool

	// templateHeight caches the table's default row height (the header's
	// MinSize — the widget-mode cell wrapper measures zero on its own), used
	// by SetRowHeight to reset a row to the template height.
	templateHeight float32
}

func NewFlexTable(data *TableData, onClick func(row int)) *FlexTable {
	table := &FlexTable{
		OnClick:        onClick,
		SelectColumn:   -1,
		DragEnabled:    true,
		selectedRows:   map[int]bool{},
		selAnchor:      -1,
		lastTapRow:     -1,
		minWidth:       float32(data.ColumnCount() * 200),
		SelectionColor: theme.Color(theme.ColorNameSelection),
		CellBgColor:    theme.Color(theme.ColorNameBackground),
		CellBgColorAlt: theme.Color(theme.ColorNameInputBackground),
		// headerBgColor must be a real color: a nil one leaves the header
		// background rectangle's FillColor nil, which the GL painter tolerates
		// but the software painter (tests, Capture) crashes on.
		headerBgColor: theme.Color(theme.ColorNameBackground),
	}

	table.table = widget.NewTable(
		func() (int, int) {
			return table.data.RowCount(), table.data.ColumnCount()
		},
		func() fyne.CanvasObject {
			if table.widgetMode && table.createCellFunc != nil {
				// Widget mode: create a wrapper that can be replaced
				return NewWidgetCell(table)
			}
			// String mode: use Label cell (current behavior)
			return NewCell(table)
		},
		func(id widget.TableCellID, o fyne.CanvasObject) {
			if table.widgetMode && table.updateCellFunc != nil {
				// Widget mode: Replace the widget in the cell
				if widgetCell, ok := o.(*WidgetCell); ok {
					// Check if we need to recreate the widget
					needsRecreation := widgetCell.currentID.Col != id.Col ||
						widgetCell.currentID.Row != id.Row

					if needsRecreation {
						cellWidget := table.createCellFunc(id.Col, id.Row)
						widgetCell.SetWidget(cellWidget, id)
					}
					// Skip the UpdateCell VM round-trip when this cell already
					// reflects the current data at its current position. A
					// geometry-only refresh (column-resize drag) re-renders every
					// visible cell but changes no content, so re-running the
					// script callback per cell per drag-pixel is pure waste and is
					// what makes resizing choppy. Recreation or a new data
					// generation forces a real update.
					if widgetCell.content != nil && (needsRecreation || widgetCell.lastGen != table.dataGen) {
						// Render from the currently displayed data by display row.
						// Sorting/filtering reorder t.data itself, so the display
						// row is always the correct index into it.
						table.updateCellFunc(id.Col, id.Row, widgetCell.content)
						widgetCell.lastGen = table.dataGen
					}
					// Apply row striping to widget-mode cells
					widgetCell.background.FillColor = table.cellBg(id.Row)
					widgetCell.background.Refresh()
				}
			} else {
				// String mode: update Label (current behavior)
				// Handle both TableCell and WidgetCell (for when filtering in widget mode)
				if widgetCell, ok := o.(*WidgetCell); ok {
					// WidgetCell in string mode - replace content with a label showing string data
					txt := table.data.Get(id.Col, id.Row)
					if widgetCell.content == nil || widgetCell.currentID.Col != id.Col || widgetCell.currentID.Row != id.Row {
						label := widget.NewLabel(txt)
						widgetCell.SetWidget(label, id)
					} else if lbl, ok := widgetCell.content.(*widget.Label); ok {
						lbl.SetText(txt)
					}
				} else if cell, ok := o.(*TableCell); ok {
					txt := table.data.Get(id.Col, id.Row)
					if cell.label.Text != txt {
						cell.label.SetText(txt)
					}
					cell.Id = id
					cell.background.FillColor = table.cellBg(id.Row)
				}
			}
		})
	table.table.ShowHeaderRow = true

	table.SetData(data)

	table.ExtendBaseWidget(table)

	return table
}

func (t *FlexTable) SetData(data *TableData) {
	t.data = data
	t.dataGen++
	// Selection indices address rows of the previous data; a page/filter/data
	// change silently re-points them at unrelated rows (and shift-clicks at a
	// stale anchor), so a data swap starts with a clean slate.
	t.selectedRows = map[int]bool{}
	t.selAnchor = -1
	// The row under the pointer may mean something else now; do not pair a
	// tap before the swap with one after it as a double-tap.
	t.lastTapRow = -1
	t.table.CreateHeader = func() fyne.CanvasObject {
		return NewHeader("", t.headerBgColor, t)
	}
	t.table.UpdateHeader = func(id widget.TableCellID, o fyne.CanvasObject) {
		h := o.(*Header)
		h.SetText(data.Columns[id.Col])
		h.colId = data.Columns[id.Col]
		h.RefreshSortIcon()
	}
	// for i, _ := range data.Columns {
	// 	t.table.SetColumnWidth(i, 300)
	// }
	t.table.Refresh()
}

func (t *FlexTable) SetColumnWidth(id int, width float32) {
	t.table.SetColumnWidth(id, width)
}

// ScrollToTop scrolls the table back to the first row. Consumers call it when
// the listing is replaced (a directory change) or the page/filter changes: a
// stale offset otherwise leaves the table showing the tail of the previous
// listing, or nothing at all when the new one is shorter.
func (t *FlexTable) ScrollToTop() {
	// ScrollToOffset (rather than widget.Table.ScrollToTop) also refreshes the
	// scroll bars, so the thumb cannot stay at the old position while the rows
	// start at the top.
	t.table.ScrollToOffset(fyne.NewPos(0, 0))
}

// ScrollToRow scrolls the table so the given display row is visible.
func (t *FlexTable) ScrollToRow(row int) {
	if row < 0 {
		return
	}
	t.table.ScrollTo(widget.TableCellID{Row: row, Col: 0})
}

// SetRowHeight sets one row's height. height <= 0 resets the row to the
// template height — widget.Table.SetRowHeight has no reset of its own (a 0
// there would collapse the row to nothing), and a row that was once given an
// explicit height keeps it until reset.
func (t *FlexTable) SetRowHeight(id int, height float32) {
	if height <= 0 {
		if t.templateHeight == 0 {
			t.templateHeight = NewHeader("Mg", nil, t).MinSize().Height
		}
		height = t.templateHeight
	}
	t.table.SetRowHeight(id, height)
}

// SetSort records the current sort column and direction for the header arrow
// without triggering a sort. Consumers that own their own sort state (via
// OnSort) call it to seed the arrow before any header click.
func (t *FlexTable) SetSort(colId string, ascending bool) {
	t.sortCol = colId
	t.sortAsc = ascending
}

// CellText returns the display text at the given column and display row of the
// currently set data. Widget-mode update callbacks use it to render from the
// live (possibly sorted/filtered) data.
func (t *FlexTable) CellText(col, row int) string {
	return t.data.Get(col, row)
}

// cellBg returns the row background for the current theme and selection.
func (t *FlexTable) cellBg(row int) color.Color {
	if t.selectedRows[row] {
		return theme.Color(theme.ColorNameSelection)
	}
	if row%2 == 0 {
		return theme.Color(theme.ColorNameBackground)
	}
	return stripeAltColor()
}

func (t *FlexTable) Refresh() {
	// Re-resolve the cached theme colors so a live light/dark switch repaints
	// the whole table rather than leaving old-palette cells behind.
	t.SelectionColor = theme.Color(theme.ColorNameSelection)
	t.CellBgColor = theme.Color(theme.ColorNameBackground)
	t.CellBgColorAlt = stripeAltColor()
	t.headerBgColor = theme.Color(theme.ColorNameBackground)
	if t.dropLine != nil {
		t.dropLine.FillColor = theme.Color(theme.ColorNamePrimary)
		t.dropLine.Refresh()
	}
	// Treat an explicit Refresh as a possible content change (e.g. header-click
	// sort mutates data in place and calls this without SetData). Bumping dataGen
	// forces visible cells to re-run UpdateCell. The interactive column-resize
	// drag does NOT come through here — it drives the inner widget.Table directly
	// — so resize still skips the per-cell VM round-trip.
	t.dataGen++
	t.table.Refresh()
}

func (t *FlexTable) SetCreateCell(fn func(col, row int) fyne.CanvasObject) {
	t.createCellFunc = fn
	t.widgetMode = true
}

func (t *FlexTable) SetUpdateCell(fn func(col, row int, obj fyne.CanvasObject)) {
	t.updateCellFunc = fn
}

type tableRenderer struct {
	table   *widget.Table
	objects []fyne.CanvasObject
}

func (tr *tableRenderer) Destroy() {
}

func (tr *tableRenderer) Layout(size fyne.Size) {
	tr.table.Resize(size)
}

func (tr *tableRenderer) MinSize() fyne.Size {
	s := fyne.NewSize(200, 200)
	return s
}

func (tr *tableRenderer) Objects() []fyne.CanvasObject {
	return tr.objects
}

func (tr *tableRenderer) Refresh() {
	canvas.Refresh(tr.table)
}

func (t *FlexTable) CreateRenderer() fyne.WidgetRenderer {
	if t.dropLine == nil {
		t.dropLine = canvas.NewRectangle(theme.Color(theme.ColorNamePrimary))
		t.dropLine.Hide()
	}
	tr := &tableRenderer{
		table: t.table,
	}
	// The line is listed after the table so it paints on top of the rows.
	tr.objects = []fyne.CanvasObject{t.table, t.dropLine}
	return tr
}

type TableCell struct {
	widget.BaseWidget
	background *canvas.Rectangle
	label      *widget.Label
	table      *FlexTable
	Id         widget.TableCellID
	isEmpty    bool
	rowCells   []*TableCell
}

func NewCell(table *FlexTable) *TableCell {
	cell := &TableCell{
		background: canvas.NewRectangle(theme.Color(theme.ColorNameBackground)),
		label:      widget.NewLabel(""),
		table:      table,
		isEmpty:    true,
	}
	cell.label.Truncation = fyne.TextTruncateEllipsis

	cell.ExtendBaseWidget(cell)
	return cell
}

func (c *TableCell) CreateRenderer() fyne.WidgetRenderer {
	// Use container.Stack for layering and container.Clip to prevent overflow
	content := container.NewStack(c.background, c.label)
	clipped := container.NewClip(content)
	return &tableCellRenderer{clip: clipped, content: content}
}

// Refresh re-resolves the row background for the current theme/selection.
func (c *TableCell) Refresh() {
	if c.background != nil && c.table != nil {
		c.background.FillColor = c.table.cellBg(c.Id.Row)
		c.background.Refresh()
	}
	c.BaseWidget.Refresh()
}

// tableCellRenderer lays the cell content out itself instead of delegating to a
// SimpleRenderer around the clip: the vendored container.Clip drops the Resize
// that precedes its renderer (NewClip does not ExtendBaseWidget), and a
// recycled cell is never resized again, so the content would stay 0x0. The
// same workaround lives in widgetCellRenderer.
type tableCellRenderer struct {
	clip    *container.Clip
	content *fyne.Container
}

func (r *tableCellRenderer) Destroy() {}

func (r *tableCellRenderer) Layout(size fyne.Size) {
	r.clip.Resize(size)
	r.content.Resize(size)
}

func (r *tableCellRenderer) MinSize() fyne.Size {
	return r.content.MinSize()
}

func (r *tableCellRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.clip}
}

func (r *tableCellRenderer) Refresh() {
	canvas.Refresh(r.clip)
}

// cellTapped routes a tap. A tap in SelectColumn (or any column when
// SelectColumn < 0) updates the selection (with standard plain/ctrl/shift
// semantics) and fires OnClick; a tap in any other column fires OnActivate.
// When OnDoubleTap is set, a second tap on the same row within doubleTapInterval
// fires OnDoubleTap instead (the first tap's selection has already applied).
// Rows RowSelectable rejects ignore the tap entirely.
func (t *FlexTable) cellTapped(row, col int) {
	if t.RowSelectable != nil && !t.RowSelectable(row) {
		return
	}
	if t.OnDoubleTap != nil {
		now := time.Now()
		if t.lastTapRow == row && now.Sub(t.lastTapTime) < doubleTapInterval() {
			t.lastTapRow = -1
			t.OnDoubleTap(row)
			return
		}
		t.lastTapRow = row
		t.lastTapTime = now
	}

	if t.SelectColumn < 0 || col == t.SelectColumn {
		t.applySelection(row)
		if t.OnClick != nil {
			t.OnClick(row)
		}
		t.Refresh()
		return
	}
	if t.OnActivate != nil {
		t.OnActivate(row)
	}
}

// applySelection mutates selectedRows for a tap on row, honoring the modifiers
// held at tap time: plain replaces the selection with just this row; ctrl/super
// toggles this row; shift selects the contiguous range from the anchor (adding
// to the selection when ctrl is also held, else replacing it).
func (t *FlexTable) applySelection(row int) {
	mods := currentKeyModifiers()
	shift := mods&fyne.KeyModifierShift != 0
	toggle := mods&(fyne.KeyModifierControl|fyne.KeyModifierSuper) != 0

	switch {
	case shift && t.selAnchor >= 0:
		if !toggle {
			t.selectedRows = map[int]bool{}
		}
		lo, hi := t.selAnchor, row
		if lo > hi {
			lo, hi = hi, lo
		}
		for r := lo; r <= hi; r++ {
			t.selectedRows[r] = true
		}
		// anchor stays put so the range can be re-dragged from the same pivot
	case toggle:
		if t.selectedRows[row] {
			delete(t.selectedRows, row)
		} else {
			t.selectedRows[row] = true
		}
		t.selAnchor = row
	default:
		t.selectedRows = map[int]bool{row: true}
		t.selAnchor = row
	}
}

// rowSecondary fires OnClickSecondary with the cell object. It leaves the
// multi-select set untouched: the context menu targets its own row argument.
func (t *FlexTable) rowSecondary(row int, obj fyne.CanvasObject) {
	if t.OnClickSecondary != nil {
		t.OnClickSecondary(row, obj)
	}
}

// dragStart marks the beginning of a drag gesture on the given display row. It
// is idempotent within a gesture: OnDragStart fires only on the first event so
// dragStartRow captures the row the drag was grabbed from. Rows RowSelectable
// rejects cannot be grabbed.
func (t *FlexTable) dragStart(row int, cell fyne.CanvasObject, startPos fyne.Position, rowHeight float32) {
	if t.dragging || !t.DragEnabled {
		return
	}
	if t.RowSelectable != nil && !t.RowSelectable(row) {
		return
	}
	t.dragging = true
	t.dragStartRow = row
	t.dragStartPos = startPos
	// The on-screen row pitch is the cell height plus the inter-row padding the
	// table lays between cells (see widget.Table.findY); using the bare cell
	// height makes the drop line drift by one padding per row.
	t.dragRowHeight = rowHeight + theme.Size(theme.SizeNamePadding)
	d := fyne.CurrentApp().Driver()
	t.dragRowTop = d.AbsolutePositionForObject(cell).Y
	t.dragTableY = d.AbsolutePositionForObject(t).Y
	if t.OnDragStart != nil {
		t.OnDragStart(row)
	}
}

// dropGap returns the insertion gap the current pointer travel maps to: the
// number of rows above the boundary the drop will land at, clamped to [0, n].
// The grabbed row's top tracks the pointer by the vertical travel since grab,
// and the gap is that top rounded to the nearest row boundary. Both the live
// insertion line and the committed move derive from this one value, so they can
// never disagree.
func (t *FlexTable) dropGap() int {
	gap := t.dragStartRow
	if t.dragRowHeight > 0 {
		travel := (t.dragPos.Y - t.dragStartPos.Y) / t.dragRowHeight
		gap = t.dragStartRow + int(roundHalf(travel))
	}
	if gap < 0 {
		gap = 0
	}
	if n := t.data.RowCount(); gap > n {
		gap = n
	}
	return gap
}

// roundHalf rounds to the nearest integer, halves away from zero.
func roundHalf(f float32) float32 {
	if f < 0 {
		return -roundHalf(-f)
	}
	return float32(int(f + 0.5))
}

// dragMove records the pointer position, notifies OnDragMove (cursor-following
// ghost) and, for a reorder drag, positions the insertion-line bar at the live
// drop boundary — the same gap the release will commit to.
func (t *FlexTable) dragMove(pos fyne.Position) {
	if !t.dragging {
		return
	}
	t.dragPos = pos
	if t.OnDragMove != nil {
		t.OnDragMove(pos)
	}
	if t.OnReorder != nil && t.dropLine != nil {
		gap := t.dropGap()
		y := (t.dragRowTop - t.dragTableY) + float32(gap-t.dragStartRow)*t.dragRowHeight
		t.dropLine.Move(fyne.NewPos(0, y-1))
		t.dropLine.Resize(fyne.NewSize(t.Size().Width, 3))
		t.dropLine.Show()
		canvas.Refresh(t.dropLine)
	}
}

// dragEnd ends the current gesture. With OnReorder set it converts the pointer's
// insertion gap into a MoveItems final index and fires OnReorder(from, to);
// otherwise it fires OnDrop for a cross-widget drop.
func (t *FlexTable) dragEnd() {
	if !t.dragging {
		return
	}
	t.dragging = false
	if t.dropLine != nil {
		t.dropLine.Hide()
		canvas.Refresh(t.dropLine)
	}
	if t.OnReorder != nil {
		gap := t.dropGap()
		// Gap → final index: inserting after the grabbed row's own slot shifts the
		// target up by one once the row is lifted out. gap == from and gap == from+1
		// both mean "stay put".
		to := gap
		if gap > t.dragStartRow {
			to = gap - 1
		}
		if n := t.data.RowCount(); to >= n {
			to = n - 1
		}
		// Always fire (even when to == dragStartRow) so consumers can reliably
		// clear per-gesture state; they no-op on an unchanged index.
		t.OnReorder(t.dragStartRow, to)
		return
	}
	if t.OnDrop != nil {
		t.OnDrop(t.dragStartRow, t.dragPos)
	}
}

// InsertionGapAt maps an absolute pointer position to a row insertion gap in
// [0, rows] for an external (cross-widget) drag, where no cell receives the
// pointer events. Callers use it to compute the destination index of a drop
// originating outside the table (e.g. an album cover dragged from the gallery).
func (t *FlexTable) InsertionGapAt(absPos fyne.Position) int {
	localY := absPos.Y - fyne.CurrentApp().Driver().AbsolutePositionForObject(t).Y
	gap, _ := t.table.RowInsertGapAt(localY)
	return gap
}

// ShowInsertionLineAt positions the drop-indicator line at the insertion gap
// under an external drag's pointer and returns that gap. It reuses the same bar
// the intra-table reorder draws, so a cover dragged from the gallery lands with
// identical feedback.
func (t *FlexTable) ShowInsertionLineAt(absPos fyne.Position) int {
	localY := absPos.Y - fyne.CurrentApp().Driver().AbsolutePositionForObject(t).Y
	gap, lineY := t.table.RowInsertGapAt(localY)
	if t.dropLine != nil {
		wasVisible := t.dropLine.Visible()
		t.dropLine.Resize(fyne.NewSize(t.Size().Width, 3))
		t.dropLine.Show()
		t.dropLine.Move(fyne.NewPos(0, lineY-1))
		if !wasVisible {
			canvas.Refresh(t.dropLine)
		}
	}
	return gap
}

// HideInsertionLine hides the drop-indicator line after an external drag.
func (t *FlexTable) HideInsertionLine() {
	if t.dropLine != nil && t.dropLine.Visible() {
		t.dropLine.Hide()
		canvas.Refresh(t.dropLine)
	}
}

// SelectedRows returns the currently selected display-row indices, sorted.
func (t *FlexTable) SelectedRows() []int {
	rows := make([]int, 0, len(t.selectedRows))
	for r := range t.selectedRows {
		rows = append(rows, r)
	}
	sort.Ints(rows)
	return rows
}

// SelectRow programmatically selects one display row (replacing the current
// selection) and refreshes. It matches a plain tap's selection semantics and is
// used by callers that restore a selection after a data rebuild, and by tests.
func (t *FlexTable) SelectRow(row int) {
	if row < 0 || t.data == nil || row >= t.data.RowCount() {
		return
	}
	t.selectedRows = map[int]bool{row: true}
	t.selAnchor = row
	t.Refresh()
}

// ClearSelection deselects all rows and refreshes.
func (t *FlexTable) ClearSelection() {
	if len(t.selectedRows) == 0 {
		return
	}
	t.selectedRows = map[int]bool{}
	t.selAnchor = -1
	t.Refresh()
}

func (c *TableCell) Tapped(_ *fyne.PointEvent) {
	c.table.cellTapped(c.Id.Row, c.Id.Col)
}

func (c *TableCell) TappedSecondary(_ *fyne.PointEvent) {
	c.table.rowSecondary(c.Id.Row, c)
}

func (c *TableCell) ColumnName() string {
	return c.table.data.Columns[c.Id.Col]
}

func (c *TableCell) Text() string {
	return c.label.Text
}

func (c *TableCell) IsEmpty() bool {
	if c.Text() == "" {
		return true
	}
	return false
}

// func (c *TableCell) SetText(text string) {
// 	c.label.Text = text
// 	c.label.SetText()
// 	c.label.Refresh()
// }

type Header struct {
	TableCell
	bgColor color.Color
	icon    *widget.Icon
	colId   string
}

func NewHeader(columnName string, bgColor color.Color, table *FlexTable) *Header {
	header := &Header{}
	header.background = canvas.NewRectangle(bgColor)
	// header.label = canvas.NewText(columnName, color.RGBA{211, 211, 233, 255})
	header.label = widget.NewLabel(columnName)
	header.label.TextStyle.Bold = true
	header.label.Importance = widget.HighImportance
	// header.label.TextSize = theme.TextSize() * 1.2
	header.table = table
	header.bgColor = theme.Color(theme.ColorNameBackground)

	header.ExtendBaseWidget(header)
	return header
}

func (h *Header) SetText(columnName string) {
	// SetText (not a raw field write) so the label's property/theme invalidation
	// runs; a direct .Text assignment can leave stale rendering in Fyne 2.8.
	h.label.SetText(columnName)
}

func (h *Header) CreateRenderer() fyne.WidgetRenderer {
	h.icon = widget.NewIcon(nil)
	item := container.NewStack(h.background, container.NewBorder(nil, nil, nil, h.icon, h.label))
	return widget.NewSimpleRenderer(item)
}

// Refresh re-resolves the header surface color for the current theme.
func (h *Header) Refresh() {
	if h.background != nil {
		h.background.FillColor = theme.Color(theme.ColorNameBackground)
		h.background.Refresh()
	}
	h.BaseWidget.Refresh()
}

func (h *Header) RefreshSortIcon() {
	defer h.Refresh()

	if h.table.sortCol != h.colId {
		h.icon.Hide()
		return
	}
	if h.table.sortAsc {
		h.icon.SetResource(theme.MenuDropDownIcon())
	} else {
		h.icon.SetResource(theme.MenuDropUpIcon())
	}
	h.icon.Show()
}

func (h *Header) Tapped(_ *fyne.PointEvent) {
	// First click on a column starts ascending; only re-clicking the current
	// sort column flips the direction.
	if h.table.sortCol == h.colId {
		h.table.sortAsc = !h.table.sortAsc
	} else {
		h.table.sortAsc = true
	}
	h.table.sortCol = h.colId
	if h.table.OnSort != nil {
		h.table.OnSort(h.colId, h.table.sortAsc)
		return
	}
	h.table.data.Sort(h.colId, h.table.sortAsc)
	h.table.Refresh()
}

// WidgetCell is a cell that can hold any widget (for widget mode)
type WidgetCell struct {
	widget.BaseWidget
	background *canvas.Rectangle
	content    fyne.CanvasObject
	currentID  widget.TableCellID
	table      *FlexTable
	lastGen    int // FlexTable.dataGen this cell last ran UpdateCell at (0 = never)
}

func NewWidgetCell(table *FlexTable) *WidgetCell {
	cell := &WidgetCell{
		background: canvas.NewRectangle(theme.Color(theme.ColorNameBackground)),
		currentID:  widget.TableCellID{Col: -1, Row: -1},
		table:      table,
	}
	cell.ExtendBaseWidget(cell)
	return cell
}

func (w *WidgetCell) Tapped(_ *fyne.PointEvent) {
	w.table.cellTapped(w.currentID.Row, w.currentID.Col)
}

func (w *WidgetCell) TappedSecondary(_ *fyne.PointEvent) {
	w.table.rowSecondary(w.currentID.Row, w)
}

// Dragged / DragEnd implement fyne.Draggable so a row can be dragged onto the
// sibling panel. The row is captured on the first event; the pointer's absolute
// position is recorded on every event for the drop hit-test.
func (w *WidgetCell) Dragged(e *fyne.DragEvent) {
	w.table.dragStart(w.currentID.Row, w, e.AbsolutePosition, w.Size().Height)
	w.table.dragMove(e.AbsolutePosition)
}

func (w *WidgetCell) DragEnd() {
	w.table.dragEnd()
}

func (w *WidgetCell) SetWidget(content fyne.CanvasObject, id widget.TableCellID) {
	// Only replace widget if the cell position changed
	if w.currentID.Col != id.Col || w.currentID.Row != id.Row {
		w.content = content
		w.currentID = id
	}
	w.Refresh()
}

func (w *WidgetCell) CreateRenderer() fyne.WidgetRenderer {
	clip := container.NewClip(w.content)
	stack := container.NewStack(w.background, clip)
	return &widgetCellRenderer{
		cell:  w,
		clip:  clip,
		stack: stack,
	}
}

type widgetCellRenderer struct {
	cell  *WidgetCell
	clip  *container.Clip
	stack *fyne.Container
}

func (r *widgetCellRenderer) Destroy() {}

func (r *widgetCellRenderer) Layout(size fyne.Size) {
	r.stack.Resize(size)
	// Resize the content directly: the vendored container.Clip drops its
	// first layout (NewClip does not ExtendBaseWidget, so the Resize before
	// its renderer exists is a no-op), leaving the content at zero size until
	// a second layout pass — one frame of unlaid-out content in production,
	// and permanently in single-pass test renders.
	if r.cell.content != nil {
		r.cell.content.Resize(size)
	}
}

func (r *widgetCellRenderer) MinSize() fyne.Size {
	if r.cell.content != nil {
		return r.cell.content.MinSize()
	}
	return fyne.NewSize(0, 0)
}

func (r *widgetCellRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.stack}
}

func (r *widgetCellRenderer) Refresh() {
	// Update the clip container's content when cell content changes
	if r.clip.Content != r.cell.content {
		r.clip.Content = r.cell.content
	}
	if r.cell.table != nil && r.cell.background != nil {
		r.cell.background.FillColor = r.cell.table.cellBg(r.cell.currentID.Row)
	}
	// Lay the content out at the cell's size. A recycled table cell keeps its
	// old size, so replacing its content does not trigger a Resize/Layout pass
	// on its own; without this, cells created for a new listing stay 0x0 and
	// the table renders blank until an unrelated layout pass (scrolling or
	// resizing the window) refreshes them.
	r.Layout(r.cell.Size())
	r.cell.background.Refresh()
	r.stack.Refresh()
}
