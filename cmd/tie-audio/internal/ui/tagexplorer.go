package ui

// The tag explorer is the browse wall's tag-first view. It renders a
// count-scaled tag cloud (or a virtualized list) beside a live filter result:
// albums carrying every included tag and none of the excluded ones, related
// tags with the number of albums left after adding them, cover previews and
// the actions that bridge back to the normal album wall.
//
// The index is loaded once (all albums plus the tag registry) and filtering is
// local, so exploring tags is instant. "Show albums" hands the composed filter
// to the wall's existing tag query, which is also where playback and album
// opening continue.

import (
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/uidbz/tie-gui/gallery"

	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/config"
	"github.com/uidbz/tie-gui/cmd/tie-audio/internal/data"
)

const (
	tagIndexMaxAge  = 5 * time.Minute
	tagCloudLimit   = 300
	tagRefineLimit  = 24
	tagPreviewLimit = 16
)

// tagExplorer is the tag-first browse page.
type tagExplorer struct {
	page *browsePage
	win  fyne.Window

	compact bool
	root    fyne.CanvasObject
	header  fyne.CanvasObject
	// headerBox/headerSearch/headerControls let the compact detail page hide
	// the tag-browsing controls and give the results the screen.
	headerBox      *fyne.Container
	headerSearch   fyne.CanvasObject
	headerControls fyne.CanvasObject

	idx      *data.TagIndex
	fav      map[string]bool
	loadedAt time.Time
	loading  bool
	err      error
	gen      int
	seeded   bool

	// Filter state. include and exclude are exact tag names; the UI toggles
	// them through the cloud/list and the detail pane's refinement rows.
	include       []string
	exclude       []string
	query         string
	sortBy        string
	mode          string
	modeChosen    bool
	showUnused    bool
	favoritesOnly bool
	detailOpen    bool
	shuffling     bool
	shuffleGen    int
	actionText    string

	bodyBox   *fyne.Container
	detailBox *fyne.Container

	// Header widgets, rebuilt with the root (layout mode switch).
	title     *widget.Label
	backBtn   *widget.Button
	stats     *widget.Label
	status    *widget.Label
	search    *widget.Entry
	sortSel   *widget.Select
	cloudBtn  *widget.Button
	listBtn   *widget.Button
	favBtn    *widget.Button
	unusedBtn *widget.Button
	chipsBox  *fyne.Container
	actionLbl *widget.Label

	// Body widgets. cloudTags is keyed by name for cheap state updates when a
	// facet is toggled; the list rebuilds its visible rows on Refresh.
	cloudTags map[string]*cloudTag
	list      *widget.List
	listTags  []tagExplorerTag

	// Hooks keep the widget testable without a live tie session.
	loadFn      func() (*data.TagIndex, error)
	applyFn     func(include, exclude []string)
	starFn      func(name string, starred bool)
	openAlbumFn func(data.Album)
}

// newTagExplorer builds the page shell. Data loading starts on the first
// Object()/ensure call, which keeps Root cheap and lets tests fill the index.
func newTagExplorer(page *browsePage) *tagExplorer {
	cfg := config.AppConfig{}
	if page.sess() != nil {
		cfg = page.sess().Cfg
	}
	x := &tagExplorer{
		page:      page,
		win:       page.win,
		compact:   page.compact,
		sortBy:    cfg.TagExplorerSort,
		mode:      cfg.TagExplorerView,
		bodyBox:   container.NewStack(),
		detailBox: container.NewStack(),
	}
	if !validTagSort(x.sortBy) {
		x.sortBy = config.TagSortPopular
	}
	x.modeChosen = validTagView(x.mode)
	if !x.modeChosen {
		if page.compact {
			x.mode = config.TagExplorerList
		} else {
			x.mode = config.TagExplorerCloud
		}
	}
	return x
}

func validTagSort(sortBy string) bool {
	switch sortBy {
	case config.TagSortPopular, config.TagSortAZ, config.TagSortRecent, config.TagSortLeast:
		return true
	}
	return false
}

func validTagView(mode string) bool {
	return mode == config.TagExplorerCloud || mode == config.TagExplorerList
}

// Object returns the page root, rebuilding the shell when the layout mode
// changed and starting the first index load.
func (x *tagExplorer) Object() fyne.CanvasObject {
	if x.root == nil || x.compact != x.page.compact {
		x.buildRoot()
	}
	x.ensure()
	return x.root
}

// ensure loads the index once and refreshes it lazily after tagIndexMaxAge, so
// returning to the explorer after imports elsewhere picks up new tags without
// a reload every tab switch.
func (x *tagExplorer) ensure() {
	if x.loading {
		return
	}
	if x.idx == nil {
		x.load()
		return
	}
	if time.Since(x.loadedAt) > tagIndexMaxAge {
		x.load()
	}
}

func (x *tagExplorer) reload() { x.load() }

// reset drops everything bound to a collection/connection. The next show
// builds a fresh index and re-seeds the filter from the sidebar.
func (x *tagExplorer) reset() {
	x.gen++
	x.idx = nil
	x.fav = nil
	x.loadedAt = time.Time{}
	x.loading = false
	x.err = nil
	x.seeded = false
	x.include = nil
	x.exclude = nil
	x.query = ""
	x.detailOpen = false
	x.actionText = ""
	x.shuffling = false
	x.cloudTags = nil
	x.list = nil
	x.listTags = nil
	if x.search != nil {
		x.search.SetText("")
	}
	x.renderAll()
}

func (x *tagExplorer) load() {
	if x.loading {
		return
	}
	x.gen++
	gen := x.gen
	x.shuffleGen++
	x.shuffling = false
	x.actionText = ""
	x.loading = true
	x.err = nil
	x.updateHeader()
	if x.idx == nil {
		x.renderBody()
	}
	load := x.loadFn
	if load == nil {
		if x.page == nil || x.page.sess() == nil {
			x.loading = false
			x.err = fmt.Errorf("no tie session")
			x.renderAll()
			return
		}
		sess := x.page.sess()
		load = sess.LoadTagIndex
	}
	go func() {
		idx, err := load()
		fyne.Do(func() {
			if gen != x.gen {
				return
			}
			x.loading = false
			if err != nil {
				x.err = err
				x.updateHeader()
				x.renderBody()
				x.renderDetail()
				return
			}
			x.idx = idx
			x.loadedAt = time.Now()
			x.err = nil
			x.syncFavorites()
			if !x.seeded {
				x.seedFromSidebar()
			}
			x.renderAll()
		})
	}()
}

// seedFromSidebar makes the explorer open on the sidebar's current selection.
// It runs once: the explorer is a workspace after that, and "Show albums" is
// the explicit bridge back to the wall.
func (x *tagExplorer) seedFromSidebar() {
	x.seeded = true
	if x.page == nil || x.page.ts == nil {
		return
	}
	in, ex := x.page.ts.SelectedTags()
	x.include = append([]string(nil), in...)
	x.exclude = append([]string(nil), ex...)
	if x.compact && len(x.include)+len(x.exclude) > 0 {
		x.detailOpen = true
	}
}

func (x *tagExplorer) syncFavorites() {
	x.fav = make(map[string]bool)
	if x.idx != nil {
		for tag := range x.idx.Favorites {
			x.fav[tag] = true
		}
	}
	// The sidebar's star toggles are the live source when it has loaded.
	if x.page != nil && x.page.starred != nil {
		x.fav = make(map[string]bool, len(x.page.starred))
		for _, tag := range x.page.starred {
			x.fav[tag] = true
		}
	}
}

func (x *tagExplorer) buildRoot() {
	x.compact = x.page.compact
	if !x.modeChosen {
		if x.compact {
			x.mode = config.TagExplorerList
		} else {
			x.mode = config.TagExplorerCloud
		}
	}
	x.header = x.makeHeader()

	if x.compact {
		content := container.NewStack(x.bodyBox, x.detailBox)
		x.root = container.NewBorder(x.header, nil, nil, nil, content)
	} else {
		left := container.New(minWidthBox{min: 280}, x.bodyBox)
		right := container.New(minWidthBox{min: 320}, x.detailBox)
		split := container.NewHSplit(left, right)
		split.SetOffset(0.58)
		x.root = container.NewBorder(x.header, nil, nil, nil, split)
	}
	x.renderAll()
	x.updateDetailVisibility()
}

func (x *tagExplorer) makeHeader() fyne.CanvasObject {
	x.title = widget.NewLabelWithStyle("Explore tags", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	x.stats = widget.NewLabel("")
	x.stats.Importance = widget.LowImportance

	reload := widget.NewButtonWithIcon("", theme.ViewRefreshIcon(), x.reload)
	reload.Importance = widget.LowImportance
	x.backBtn = widget.NewButtonWithIcon("", theme.NavigateBackIcon(), func() {
		x.setDetailOpen(false)
	})
	x.backBtn.Importance = widget.LowImportance
	x.backBtn.Hide()
	titleRow := container.NewBorder(nil, nil, container.NewHBox(x.backBtn, x.title),
		container.NewHBox(x.stats, reload))

	x.search = widget.NewEntry()
	x.search.SetPlaceHolder("Filter tags…")
	if x.query != "" {
		x.search.SetText(x.query)
	}
	x.search.OnChanged = func(s string) {
		x.query = s
		x.renderBody()
	}
	x.search.OnSubmitted = func(string) { x.activateFirstMatch() }
	clear := widget.NewButtonWithIcon("", theme.CancelIcon(), func() { x.search.SetText("") })
	clear.Importance = widget.LowImportance
	searchRow := container.NewBorder(nil, nil, nil, clear, x.search)

	x.sortSel = widget.NewSelect(tagSortLabels(), func(label string) {
		x.setSort(tagSortKey(label))
	})
	x.cloudBtn = widget.NewButtonWithIcon("Cloud", theme.GridIcon(), func() {
		x.setMode(config.TagExplorerCloud)
	})
	x.listBtn = widget.NewButtonWithIcon("List", theme.ListIcon(), func() {
		x.setMode(config.TagExplorerList)
	})
	x.favBtn = widget.NewButton("☆ Favorites", x.toggleFavoritesOnly)
	x.unusedBtn = widget.NewButton("", x.toggleUnused)
	for _, b := range []*widget.Button{x.cloudBtn, x.listBtn, x.favBtn, x.unusedBtn} {
		b.Importance = widget.LowImportance
	}
	var controls fyne.CanvasObject
	if x.compact {
		controls = container.NewVBox(
			container.NewHBox(x.sortSel, x.cloudBtn, x.listBtn),
			container.NewHBox(x.favBtn, x.unusedBtn),
		)
	} else {
		controls = container.NewHScroll(container.NewHBox(
			x.sortSel, x.cloudBtn, x.listBtn, x.favBtn, x.unusedBtn,
		))
	}

	x.chipsBox = container.NewVBox()
	x.chipsBox.Hide()
	x.status = widget.NewLabel("")
	x.status.Wrapping = fyne.TextWrapWord
	x.status.Importance = widget.LowImportance
	x.status.Hide()

	x.headerSearch = searchRow
	x.headerControls = controls
	x.headerBox = container.NewVBox(titleRow, searchRow, controls, x.chipsBox, x.status)
	return x.headerBox
}

func (x *tagExplorer) updateHeader() {
	if x.stats == nil {
		return
	}
	if x.idx == nil {
		if x.loading {
			x.stats.SetText("Loading tags…")
		} else if x.err != nil {
			x.stats.SetText("Could not load tags")
		} else {
			x.stats.SetText("")
		}
	} else {
		unused := 0
		for _, st := range x.idx.Tags {
			if st.Count == 0 {
				unused++
			}
		}
		text := fmt.Sprintf("%s · %s",
			countLabel(len(x.idx.Tags), "tag"), countLabel(len(x.idx.Albums), "album"))
		if !x.compact {
			text += " · " + countLabel(x.idx.Untagged, "untagged album")
		}
		if x.loading {
			text += " · refreshing…"
		}
		x.stats.SetText(text)
		x.unusedBtn.SetText(fmt.Sprintf("Show unused (%d)", unused))
		if x.showUnused {
			x.unusedBtn.SetText(fmt.Sprintf("Hide unused (%d)", unused))
		}
		if unused == 0 && !x.showUnused {
			x.unusedBtn.Hide()
		} else {
			x.unusedBtn.Show()
		}
	}
	if x.sortSel != nil {
		label := tagSortLabel(x.sortBy)
		if x.sortSel.Selected != label {
			x.sortSel.SetSelected(label)
		}
	}
	setActiveButton(x.cloudBtn, x.mode == config.TagExplorerCloud)
	setActiveButton(x.listBtn, x.mode == config.TagExplorerList)
	setActiveButton(x.favBtn, x.favoritesOnly)
	if x.favoritesOnly {
		x.favBtn.SetText("★ Favorites")
	} else {
		x.favBtn.SetText("☆ Favorites")
	}
	setActiveButton(x.unusedBtn, x.showUnused)

	if x.status != nil {
		switch {
		case x.err != nil:
			x.status.SetText("Could not load tags: " + x.err.Error())
			x.status.Show()
		case x.loading && x.idx != nil:
			x.status.SetText("Refreshing tag index…")
			x.status.Show()
		default:
			x.status.Hide()
		}
	}
	if x.headerBox != nil {
		x.headerBox.Refresh()
	}
}

func setActiveButton(b *widget.Button, active bool) {
	if b == nil {
		return
	}
	want := widget.LowImportance
	if active {
		want = widget.HighImportance
	}
	if b.Importance != want {
		b.Importance = want
		b.Refresh()
	}
}

func (x *tagExplorer) renderAll() {
	x.updateHeader()
	x.renderChips()
	x.renderBody()
	x.renderDetail()
	x.updateDetailVisibility()
}

func (x *tagExplorer) renderChips() {
	if x.chipsBox == nil {
		return
	}
	if len(x.include) == 0 && len(x.exclude) == 0 {
		x.chipsBox.Objects = nil
		x.chipsBox.Hide()
		x.chipsBox.Refresh()
		if x.headerBox != nil {
			x.headerBox.Refresh()
		}
		return
	}
	row := gallery.FilterChipRow(gallery.TagFilterChips(x.include, x.exclude, x.removeTag), nil)
	if row == nil {
		x.chipsBox.Objects = nil
		x.chipsBox.Hide()
		return
	}
	clear := widget.NewButton("Clear", x.clearFilter)
	clear.Importance = widget.LowImportance
	x.chipsBox.Objects = []fyne.CanvasObject{container.NewBorder(nil, nil, nil, clear, row)}
	x.chipsBox.Show()
	x.chipsBox.Refresh()
	if x.headerBox != nil {
		x.headerBox.Refresh()
	}
}

func (x *tagExplorer) renderBody() {
	if x.bodyBox == nil {
		return
	}
	if x.idx == nil {
		x.bodyBox.Objects = []fyne.CanvasObject{x.placeholderBody()}
		x.bodyBox.Refresh()
		return
	}
	tags := x.visibleTags()
	if len(tags) == 0 {
		x.bodyBox.Objects = []fyne.CanvasObject{x.emptyBody()}
	} else if x.mode == config.TagExplorerList {
		x.buildList(tags)
	} else {
		x.buildCloud(tags)
	}
	x.bodyBox.Refresh()
}

func (x *tagExplorer) placeholderBody() fyne.CanvasObject {
	if x.loading || (x.idx == nil && x.err == nil) {
		return container.NewPadded(container.NewVBox(
			widget.NewLabelWithStyle("Loading tags…", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			widget.NewLabel("Building the tag index from the collection's albums."),
		))
	}
	var retry *widget.Button
	retry = widget.NewButton("Retry", func() {
		retry.Disable()
		x.load()
	})
	text := "Could not load tags."
	if x.err != nil {
		text += " " + x.err.Error()
	}
	return container.NewPadded(container.NewVBox(
		widget.NewLabelWithStyle(text, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		retry,
	))
}

func (x *tagExplorer) emptyBody() fyne.CanvasObject {
	parts := []fyne.CanvasObject{}
	switch {
	case len(x.idx.Tags) == 0:
		parts = append(parts,
			widget.NewLabelWithStyle("No tags yet", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			widget.NewLabel("Import albums with tags (tie-fm \"Import as albums…\" or `tie import audio-dir`) and they appear here."),
		)
	case x.favoritesOnly:
		parts = append(parts,
			widget.NewLabelWithStyle("No favorite tags", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			widget.NewLabel("Tap ☆ on a tag, here or in the sidebar, to pin it as a favorite."),
		)
	case strings.TrimSpace(x.query) != "":
		parts = append(parts,
			widget.NewLabelWithStyle("No tags match", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			widget.NewLabel(fmt.Sprintf("Nothing matches %q.", x.query)),
		)
	default:
		parts = append(parts,
			widget.NewLabelWithStyle("All tags are unused", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			widget.NewLabel("The tag registry has names, but no album carries one yet."),
		)
		if !x.showUnused {
			show := widget.NewButton("Show unused tags", x.toggleUnused)
			parts = append(parts, show)
		}
	}
	return container.NewPadded(container.NewVBox(parts...))
}

func (x *tagExplorer) visibleTags() []tagExplorerTag {
	if x.idx == nil {
		return nil
	}
	query := strings.ToLower(strings.TrimSpace(x.query))
	tags := make([]tagExplorerTag, 0, len(x.idx.Tags))
	for _, st := range x.idx.Tags {
		fav := x.fav[st.Name]
		unused := st.Count == 0
		if x.favoritesOnly && !fav {
			continue
		}
		// A search is explicit: let it find zero-album registry tags too, so
		// they can be inspected or unstarred. Without a search, unused tags
		// stay out of the way unless asked for (or starred).
		if unused && !x.showUnused && !fav && query == "" {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(st.Name), query) {
			continue
		}
		tags = append(tags, tagExplorerTag{
			Name:      st.Name,
			Count:     st.Count,
			LastAdded: st.LastAdded,
			Favorite:  fav,
			Included:  x.isIncluded(st.Name),
			Excluded:  x.isExcluded(st.Name),
			Unused:    unused,
		})
	}
	x.sortTags(tags)
	return tags
}

func (x *tagExplorer) sortTags(tags []tagExplorerTag) {
	byName := func(i, j int) bool {
		li, lj := strings.ToLower(tags[i].Name), strings.ToLower(tags[j].Name)
		if li != lj {
			return li < lj
		}
		return tags[i].Name < tags[j].Name
	}
	switch x.sortBy {
	case config.TagSortAZ:
		sort.SliceStable(tags, byName)
	case config.TagSortRecent:
		sort.SliceStable(tags, func(i, j int) bool {
			if tags[i].LastAdded.Equal(tags[j].LastAdded) {
				return byName(i, j)
			}
			return tags[i].LastAdded.After(tags[j].LastAdded)
		})
	case config.TagSortLeast:
		sort.SliceStable(tags, func(i, j int) bool {
			if tags[i].Count != tags[j].Count {
				return tags[i].Count < tags[j].Count
			}
			return byName(i, j)
		})
	default: // popular
		sort.SliceStable(tags, func(i, j int) bool {
			if tags[i].Count != tags[j].Count {
				return tags[i].Count > tags[j].Count
			}
			return byName(i, j)
		})
	}
}

func (x *tagExplorer) buildCloud(tags []tagExplorerTag) {
	shown := tags
	var footer fyne.CanvasObject
	if len(shown) > tagCloudLimit {
		shown = shown[:tagCloudLimit]
		more := widget.NewLabel(fmt.Sprintf("Showing %d of %d tags.", tagCloudLimit, len(tags)))
		more.Importance = widget.LowImportance
		list := widget.NewButton("Switch to list", func() { x.setMode(config.TagExplorerList) })
		list.Importance = widget.LowImportance
		footer = container.NewBorder(nil, nil, more, list)
	}

	maxCount := 0
	for _, tag := range tags {
		if tag.Count > maxCount {
			maxCount = tag.Count
		}
	}
	x.cloudTags = make(map[string]*cloudTag, len(shown))
	objects := make([]fyne.CanvasObject, 0, len(shown))
	for _, tag := range shown {
		name := tag.Name
		ct := newCloudTag(tag, cloudFontSize(tag.Count, maxCount),
			func() { x.toggleTag(name) },
			func(obj fyne.CanvasObject) { x.showTagMenu(obj, name) })
		x.cloudTags[name] = ct
		objects = append(objects, ct)
	}
	x.list = nil
	cloud := container.New(layout.NewRowWrapLayoutWithCustomPadding(8, 6), objects...)
	scroll := container.NewVScroll(cloud)
	if footer != nil {
		x.bodyBox.Objects = []fyne.CanvasObject{container.NewBorder(nil, footer, nil, nil, scroll)}
	} else {
		x.bodyBox.Objects = []fyne.CanvasObject{scroll}
	}
}

func (x *tagExplorer) buildList(tags []tagExplorerTag) {
	x.cloudTags = nil
	x.listTags = tags
	x.list = widget.NewList(
		func() int { return len(x.listTags) },
		func() fyne.CanvasObject {
			return newTagListRow(x.toggleTag, x.setStar, x.showRowMenu)
		},
		func(i widget.ListItemID, o fyne.CanvasObject) {
			if i < 0 || i >= len(x.listTags) {
				return
			}
			o.(*tagListRow).setData(x.listTags[i])
		})
	x.bodyBox.Objects = []fyne.CanvasObject{x.list}
}

func (x *tagExplorer) updateBodyStates() {
	for name, ct := range x.cloudTags {
		ct.setState(x.isIncluded(name), x.isExcluded(name), x.fav[name])
	}
	if x.list != nil {
		for i := range x.listTags {
			tag := &x.listTags[i]
			tag.Included = x.isIncluded(tag.Name)
			tag.Excluded = x.isExcluded(tag.Name)
			tag.Favorite = x.fav[tag.Name]
		}
		x.list.Refresh()
	}
}

func (x *tagExplorer) renderDetail() {
	if x.detailBox == nil {
		return
	}
	if x.idx == nil {
		x.detailBox.Objects = []fyne.CanvasObject{x.placeholderDetail()}
		x.detailBox.Refresh()
		return
	}
	var content fyne.CanvasObject
	if len(x.include) == 0 && len(x.exclude) == 0 {
		content = x.introObject()
	} else {
		content = x.resultsObject()
	}
	x.detailBox.Objects = []fyne.CanvasObject{container.NewVScroll(container.NewPadded(content))}
	x.detailBox.Refresh()
}

func (x *tagExplorer) placeholderDetail() fyne.CanvasObject {
	if x.loading || (x.idx == nil && x.err == nil) {
		return container.NewPadded(widget.NewLabel("Loading tags…"))
	}
	return container.NewPadded(widget.NewLabel("Pick a tag to start exploring."))
}

func (x *tagExplorer) introObject() fyne.CanvasObject {
	parts := []fyne.CanvasObject{
		widget.NewLabelWithStyle("Explore your tags", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		wrappedLabel("Pick tags to compose a filter. Each related tag shows how many albums would remain if you add it."),
	}
	if x.idx.Untagged > 0 {
		are, stay := "are", "stay"
		if x.idx.Untagged == 1 {
			are, stay = "is", "stays"
		}
		parts = append(parts, wrappedLabel(fmt.Sprintf("%s %s untagged and %s out of this view.",
			countLabel(x.idx.Untagged, "album"), are, stay)))
	}
	if top := x.idx.Refinements(nil, x.exclude, 8); len(top) > 0 {
		parts = append(parts,
			widget.NewLabelWithStyle("Most used", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			x.suggestionRow(top),
		)
	}
	if favs := x.favoriteTags(8); len(favs) > 0 {
		parts = append(parts,
			widget.NewLabelWithStyle("Favorites", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			x.favoriteRow(favs),
		)
	}
	surprise := widget.NewButtonWithIcon("Surprise me", theme.ViewRefreshIcon(), x.surprise)
	surprise.Importance = widget.HighImportance
	parts = append(parts, surprise)
	return container.NewVBox(parts...)
}

func (x *tagExplorer) favoriteTags(limit int) []string {
	if x.idx == nil {
		return nil
	}
	var out []string
	for _, st := range x.idx.Tags {
		if x.fav[st.Name] && st.Count > 0 {
			out = append(out, st.Name)
			if len(out) == limit {
				break
			}
		}
	}
	return out
}

func (x *tagExplorer) suggestionRow(refs []data.TagRefinement) fyne.CanvasObject {
	buttons := make([]fyne.CanvasObject, 0, len(refs))
	for _, ref := range refs {
		name := ref.Name
		b := widget.NewButton(fmt.Sprintf("%s · %d", name, ref.Albums), func() { x.includeTag(name) })
		b.Importance = widget.LowImportance
		buttons = append(buttons, b)
	}
	return container.New(layout.NewRowWrapLayoutWithCustomPadding(6, 6), buttons...)
}

func (x *tagExplorer) favoriteRow(tags []string) fyne.CanvasObject {
	buttons := make([]fyne.CanvasObject, 0, len(tags))
	for _, name := range tags {
		name := name
		b := widget.NewButton("★ "+name, func() { x.activateTag(name) })
		b.Importance = widget.LowImportance
		buttons = append(buttons, b)
	}
	return container.New(layout.NewRowWrapLayoutWithCustomPadding(6, 6), buttons...)
}

func (x *tagExplorer) resultsObject() fyne.CanvasObject {
	albums := x.idx.MatchingAlbums(x.include, x.exclude)
	summary := data.Summarize(albums)

	var parts []fyne.CanvasObject

	title := x.filterTitle()
	titleLabel := widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	titleLabel.Wrapping = fyne.TextWrapWord
	titleRow := container.NewBorder(nil, nil, titleLabel, x.filterStarButton())
	parts = append(parts, titleRow, wrappedLabel(tagSummaryLine(summary)))

	show := widget.NewButtonWithIcon("Show albums", theme.GridIcon(), x.showOnWall)
	show.Importance = widget.HighImportance
	shuffle := widget.NewButtonWithIcon("Shuffle", theme.MediaPlayIcon(), x.shuffle)
	if len(albums) == 0 {
		shuffle.Disable()
	}
	clear := widget.NewButton("Clear", x.clearFilter)
	buttons := container.NewHScroll(container.NewHBox(show, shuffle, clear))
	parts = append(parts, buttons)

	x.actionLbl = widget.NewLabel(x.actionText)
	x.actionLbl.Wrapping = fyne.TextWrapWord
	if x.actionText == "" {
		x.actionLbl.Hide()
	}
	parts = append(parts, x.actionLbl)

	parts = append(parts, widget.NewLabelWithStyle("Albums", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))
	if len(albums) == 0 {
		parts = append(parts, wrappedLabel("No albums match this filter. Remove a tag or clear the filter to widen it."))
	} else {
		if len(albums) > tagPreviewLimit {
			more := widget.NewButton(fmt.Sprintf("See all %d", len(albums)), x.showOnWall)
			more.Importance = widget.LowImportance
			parts = append(parts, more)
		}
		parts = append(parts, x.albumStrip(albums))
	}

	parts = append(parts, widget.NewLabelWithStyle("Narrow further", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))
	refs := x.idx.Refinements(x.include, x.exclude, tagRefineLimit)
	if len(refs) == 0 {
		parts = append(parts, wrappedLabel("No further refinements: these tags already cover the matching albums."))
	} else {
		for _, ref := range refs {
			parts = append(parts, x.refinementRow(ref))
		}
	}
	return container.NewVBox(parts...)
}

func (x *tagExplorer) filterTitle() string {
	switch {
	case len(x.include) == 1 && len(x.exclude) == 0:
		return x.include[0]
	case len(x.include) > 0:
		name := x.include[0]
		if len(x.include) > 2 {
			return fmt.Sprintf("%s + %d more", name, len(x.include)-1)
		}
		if len(x.include) == 2 {
			return x.include[0] + " + " + x.include[1]
		}
		return name
	case len(x.exclude) == 1:
		return "Excluding " + x.exclude[0]
	default:
		return "Excluding " + strings.Join(x.exclude, ", ")
	}
}

func (x *tagExplorer) filterStarButton() fyne.CanvasObject {
	if len(x.include) != 1 || len(x.exclude) != 0 {
		return nil
	}
	tag := x.include[0]
	starred := x.fav[tag]
	label := "☆ Favorite"
	if starred {
		label = "★ Favorite"
	}
	b := widget.NewButton(label, func() { x.setStar(tag, !x.fav[tag]) })
	b.Importance = widget.LowImportance
	return b
}

func (x *tagExplorer) albumStrip(albums []data.Album) fyne.CanvasObject {
	limit := len(albums)
	if limit > tagPreviewLimit {
		limit = tagPreviewLimit
	}
	edge := float32(112)
	if x.compact {
		edge = 96
	}
	tiles := make([]fyne.CanvasObject, 0, limit)
	for _, a := range albums[:limit] {
		album := a
		uid := album.CoverUID
		if uid == "" {
			uid = album.UID
		}
		subtitle := album.Artist
		if subtitle == "" {
			subtitle = album.Year
		}
		tiles = append(tiles, newHomeTile(x.page.covers, uid, album.Display(), subtitle, edge,
			func() { x.openAlbum(album) },
			func(obj fyne.CanvasObject) { x.page.showAlbumMenu(obj, album) }))
	}
	return container.NewHScroll(container.NewHBox(tiles...))
}

func (x *tagExplorer) refinementRow(ref data.TagRefinement) fyne.CanvasObject {
	name := ref.Name
	add := widget.NewButton(fmt.Sprintf("%s  →  %s", name, countLabel(ref.Albums, "album")), func() {
		x.includeTag(name)
	})
	add.Alignment = widget.ButtonAlignLeading
	add.Importance = widget.LowImportance
	exclude := widget.NewButtonWithIcon("", theme.ContentRemoveIcon(), func() { x.excludeTag(name) })
	exclude.Importance = widget.LowImportance
	return container.NewBorder(nil, nil, nil, exclude, add)
}

func tagSummaryLine(s data.TagSummary) string {
	parts := []string{countLabel(s.Albums, "album")}
	if s.Tracks > 0 {
		parts = append(parts, countLabel(s.Tracks, "track"))
	}
	if s.Duration > 0 {
		parts = append(parts, tagDuration(s.Duration))
	}
	if s.Years[0] > 0 {
		if s.Years[1] > s.Years[0] {
			parts = append(parts, fmt.Sprintf("%d–%d", s.Years[0], s.Years[1]))
		} else {
			parts = append(parts, fmt.Sprintf("%d", s.Years[0]))
		}
	}
	if len(s.Artists) > 0 {
		parts = append(parts, strings.Join(s.Artists, ", "))
	}
	return strings.Join(parts, " · ")
}

func tagDuration(seconds float64) string {
	mins := int(seconds / 60)
	if mins < 60 {
		return countLabel(mins, "minute")
	}
	hours := mins / 60
	mins %= 60
	if mins == 0 {
		return countLabel(hours, "hour")
	}
	return fmt.Sprintf("%dh %dm", hours, mins)
}

func wrappedLabel(text string) *widget.Label {
	l := widget.NewLabel(text)
	l.Wrapping = fyne.TextWrapWord
	return l
}

func (x *tagExplorer) updateDetailVisibility() {
	if !x.compact || x.detailBox == nil || x.bodyBox == nil {
		return
	}
	open := x.detailOpen && (len(x.include) > 0 || len(x.exclude) > 0)
	if open {
		x.bodyBox.Hide()
		x.detailBox.Show()
		if x.headerSearch != nil {
			x.headerSearch.Hide()
			x.headerControls.Hide()
		}
		if x.backBtn != nil {
			x.backBtn.Show()
		}
		if x.stats != nil {
			x.stats.Hide()
		}
	} else {
		x.detailBox.Hide()
		x.bodyBox.Show()
		if x.headerSearch != nil {
			x.headerSearch.Show()
			x.headerControls.Show()
		}
		if x.backBtn != nil {
			x.backBtn.Hide()
		}
		if x.stats != nil {
			x.stats.Show()
		}
	}
	if x.headerBox != nil {
		x.headerBox.Refresh()
	}
}

func (x *tagExplorer) setDetailOpen(open bool) {
	x.detailOpen = open
	x.updateDetailVisibility()
}

// back unwinds one explorer layer: the compact detail page first, then the
// composed filter, then (handled by browsePage.leaveTagExplorer) the view.
func (x *tagExplorer) back() bool {
	if x.compact && x.detailOpen {
		x.setDetailOpen(false)
		return true
	}
	if len(x.include) > 0 || len(x.exclude) > 0 {
		x.clearFilter()
		return true
	}
	return false
}

func (x *tagExplorer) isIncluded(tag string) bool {
	for _, t := range x.include {
		if t == tag {
			return true
		}
	}
	return false
}

func (x *tagExplorer) isExcluded(tag string) bool {
	for _, t := range x.exclude {
		if t == tag {
			return true
		}
	}
	return false
}

// toggleTag is the cloud/list tap: included tags are removed, excluded tags
// return to neutral, and a neutral tag is added to the include filter.
func (x *tagExplorer) toggleTag(tag string) {
	switch {
	case x.isIncluded(tag):
		x.include = removeTagName(x.include, tag)
	case x.isExcluded(tag):
		x.exclude = removeTagName(x.exclude, tag)
	default:
		x.include = append(x.include, tag)
	}
	if x.compact && (len(x.include) > 0 || len(x.exclude) > 0) {
		x.detailOpen = true
	}
	x.afterFilterChange()
}

// activateTag adds a tag (from a suggestion/Enter) without toggling an
// already-included one off.
func (x *tagExplorer) activateTag(tag string) {
	x.exclude = removeTagName(x.exclude, tag)
	if !x.isIncluded(tag) {
		x.include = append(x.include, tag)
	}
	if x.compact {
		x.detailOpen = true
	}
	x.afterFilterChange()
}

func (x *tagExplorer) includeTag(tag string) {
	x.exclude = removeTagName(x.exclude, tag)
	if !x.isIncluded(tag) {
		x.include = append(x.include, tag)
	}
	x.afterFilterChange()
}

func (x *tagExplorer) excludeTag(tag string) {
	x.include = removeTagName(x.include, tag)
	if !x.isExcluded(tag) {
		x.exclude = append(x.exclude, tag)
	}
	x.afterFilterChange()
}

func (x *tagExplorer) removeTag(tag string) {
	x.include = removeTagName(x.include, tag)
	x.exclude = removeTagName(x.exclude, tag)
	x.afterFilterChange()
}

func (x *tagExplorer) clearFilter() {
	x.include = nil
	x.exclude = nil
	x.actionText = ""
	x.shuffling = false
	if x.compact {
		x.detailOpen = false
	}
	x.afterFilterChange()
}

func (x *tagExplorer) afterFilterChange() {
	// A filter change makes any in-flight shuffle stale.
	x.shuffleGen++
	x.shuffling = false
	x.actionText = ""
	x.updateBodyStates()
	x.renderChips()
	x.renderDetail()
	x.updateHeader()
	if x.compact && len(x.include) == 0 && len(x.exclude) == 0 {
		x.detailOpen = false
	}
	x.updateDetailVisibility()
}

func removeTagName(tags []string, tag string) []string {
	out := tags[:0]
	for _, t := range tags {
		if t != tag {
			out = append(out, t)
		}
	}
	return out
}

func (x *tagExplorer) activateFirstMatch() {
	tags := x.visibleTags()
	if len(tags) == 0 {
		return
	}
	x.activateTag(tags[0].Name)
}

func (x *tagExplorer) setSort(sortBy string) {
	if sortBy == "" || sortBy == x.sortBy {
		return
	}
	x.sortBy = sortBy
	x.persist()
	x.renderBody()
	x.updateHeader()
}

func (x *tagExplorer) setMode(mode string) {
	if !validTagView(mode) || mode == x.mode {
		return
	}
	x.mode = mode
	x.modeChosen = true
	x.persist()
	x.renderBody()
	x.updateHeader()
}

func (x *tagExplorer) toggleFavoritesOnly() {
	x.favoritesOnly = !x.favoritesOnly
	x.renderBody()
	x.updateHeader()
}

func (x *tagExplorer) toggleUnused() {
	x.showUnused = !x.showUnused
	x.renderBody()
	x.updateHeader()
}

func (x *tagExplorer) persist() {
	if x.page == nil || x.page.sess() == nil {
		return
	}
	cfg := x.page.sess().Cfg
	cfg.TagExplorerView = x.mode
	cfg.TagExplorerSort = x.sortBy
	x.page.sess().Cfg = cfg
	if err := config.Save(cfg); err != nil {
		fmt.Println("tag explorer: could not save preferences:", err)
	}
}

// noteStar reflects a star toggled outside the explorer (the sidebar's
// ☆/★ buttons) without writing back to tie or recursively calling setStarred.
func (x *tagExplorer) noteStar(tag string, starred bool) {
	if x.fav == nil {
		x.fav = make(map[string]bool)
	}
	x.fav[tag] = starred
	if x.idx == nil {
		return
	}
	if x.favoritesOnly {
		x.renderBody()
	} else {
		x.updateBodyStates()
	}
	x.renderDetail()
	x.updateHeader()
}

func (x *tagExplorer) setStar(tag string, starred bool) {
	if x.fav == nil {
		x.fav = make(map[string]bool)
	}
	x.fav[tag] = starred
	if x.page != nil && x.page.ts != nil {
		x.page.setStarred(tag, starred)
	}
	if x.favoritesOnly {
		x.renderBody()
	} else {
		x.updateBodyStates()
	}
	x.renderDetail()
	x.updateHeader()
	if x.starFn != nil {
		x.starFn(tag, starred)
		return
	}
	if x.page == nil || x.page.sess() == nil {
		return
	}
	sess := x.page.sess()
	go func() {
		var err error
		if starred {
			err = sess.StarTag(tag)
		} else {
			err = sess.UnstarTag(tag)
		}
		if err != nil {
			fyne.Do(func() {
				x.fav[tag] = !starred
				if x.page != nil && x.page.ts != nil {
					x.page.setStarred(tag, !starred)
				}
				x.updateBodyStates()
				x.renderDetail()
				x.updateHeader()
				dialog.ShowError(fmt.Errorf("could not update favorite %q: %w", tag, err), x.win)
			})
		}
	}()
}

func (x *tagExplorer) showOnWall() {
	if len(x.include) == 0 && len(x.exclude) == 0 {
		return
	}
	if x.applyFn != nil {
		x.applyFn(append([]string(nil), x.include...), append([]string(nil), x.exclude...))
		return
	}
	if x.page != nil {
		x.page.applyTagFilter(append([]string(nil), x.include...), append([]string(nil), x.exclude...))
	}
}

func (x *tagExplorer) openAlbum(a data.Album) {
	if x.openAlbumFn != nil {
		x.openAlbumFn(a)
		return
	}
	if x.page != nil {
		x.page.explorerReturn = true
		x.page.openAlbum(a)
	}
}

func (x *tagExplorer) surprise() {
	if x.idx == nil {
		return
	}
	var candidates []string
	for _, st := range x.idx.Tags {
		if st.Count > 0 && !x.isExcluded(st.Name) {
			candidates = append(candidates, st.Name)
		}
	}
	if len(candidates) == 0 {
		return
	}
	tag := candidates[rand.Intn(len(candidates))]
	x.include = []string{tag}
	x.exclude = nil
	if x.compact {
		x.detailOpen = true
	}
	x.afterFilterChange()
}

func (x *tagExplorer) shuffle() {
	if x.idx == nil || x.shuffling || x.page == nil || x.page.sess() == nil {
		return
	}
	albums := x.idx.MatchingAlbums(x.include, x.exclude)
	if len(albums) == 0 {
		return
	}
	album := albums[rand.Intn(len(albums))]
	x.shuffleGen++
	shuffleGen := x.shuffleGen
	x.shuffling = true
	x.actionText = "Loading " + album.Display() + "…"
	if x.actionLbl != nil {
		x.actionLbl.SetText(x.actionText)
		x.actionLbl.Show()
	}
	gen := x.gen
	sess := x.page.sess()
	go func() {
		view, err := sess.LoadAlbum(album, "")
		fyne.Do(func() {
			if gen != x.gen || shuffleGen != x.shuffleGen {
				return
			}
			x.shuffling = false
			x.actionText = ""
			if x.actionLbl != nil {
				x.actionLbl.SetText("")
				x.actionLbl.Hide()
			}
			if err != nil {
				if x.actionLbl != nil {
					x.actionLbl.SetText("Could not load " + album.Display() + ": " + err.Error())
					x.actionLbl.Show()
				}
				return
			}
			if len(view.Tracks) == 0 {
				if x.actionLbl != nil {
					x.actionLbl.SetText("This album has no playable tracks.")
					x.actionLbl.Show()
				}
				return
			}
			x.page.playAlbumAndShow(view.Tracks)
		})
	}()
}

func (x *tagExplorer) showTagMenu(obj fyne.CanvasObject, tag string) {
	if x.win == nil {
		return
	}
	items := []*fyne.MenuItem{}
	if x.isIncluded(tag) {
		items = append(items, fyne.NewMenuItem("Remove from filter", func() {
			x.removeTag(tag)
		}))
	} else {
		items = append(items, fyne.NewMenuItem("Add to filter", func() {
			x.includeTag(tag)
		}))
	}
	if !x.isExcluded(tag) {
		items = append(items, fyne.NewMenuItem("Exclude tag", func() {
			x.excludeTag(tag)
		}))
	} else {
		items = append(items, fyne.NewMenuItem("Stop excluding", func() {
			x.exclude = removeTagName(x.exclude, tag)
			x.afterFilterChange()
		}))
	}
	starLabel := "Add to favorites"
	if x.fav[tag] {
		starLabel = "Remove from favorites"
	}
	items = append(items,
		fyne.NewMenuItemSeparator(),
		fyne.NewMenuItem(starLabel, func() { x.setStar(tag, !x.fav[tag]) }),
		fyne.NewMenuItem("Show albums", func() {
			x.includeTag(tag)
			x.showOnWall()
		}),
	)
	pos := fyne.CurrentApp().Driver().AbsolutePositionForObject(obj)
	widget.ShowPopUpMenuAtPosition(fyne.NewMenu("", items...), x.win.Canvas(), pos)
}

func (x *tagExplorer) showRowMenu(obj fyne.CanvasObject, tag string) {
	x.showTagMenu(obj, tag)
}

// minWidthBox keeps a split pane from collapsing below a usable width while
// still reporting the child's natural height.
type minWidthBox struct{ min float32 }

func (l minWidthBox) MinSize(objs []fyne.CanvasObject) fyne.Size {
	w, h := l.min, float32(0)
	for _, o := range objs {
		m := o.MinSize()
		w = fyne.Max(w, m.Width)
		h = fyne.Max(h, m.Height)
	}
	return fyne.NewSize(w, h)
}

func (l minWidthBox) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	for _, o := range objs {
		o.Move(fyne.NewPos(0, 0))
		o.Resize(size)
	}
}

// tagSortLabels returns the sort selector's labels; tagSortKey maps them back
// to the persisted config values.
func tagSortLabels() []string {
	return []string{"Popular", "A–Z", "Newest", "Least used"}
}

func tagSortKey(label string) string {
	switch label {
	case "A–Z":
		return config.TagSortAZ
	case "Newest":
		return config.TagSortRecent
	case "Least used":
		return config.TagSortLeast
	default:
		return config.TagSortPopular
	}
}

func tagSortLabel(sortBy string) string {
	switch sortBy {
	case config.TagSortAZ:
		return "A–Z"
	case config.TagSortRecent:
		return "Newest"
	case config.TagSortLeast:
		return "Least used"
	default:
		return "Popular"
	}
}

// --- page integration -----------------------------------------------------

// ensureTagExplorer builds the explorer page on first use.
func (b *browsePage) ensureTagExplorer() *tagExplorer {
	if b.tagExplorer == nil {
		b.tagExplorer = newTagExplorer(b)
	}
	return b.tagExplorer
}

// tagExplorerContent returns the explorer object for the page's initial Root,
// without swapping the window content (Root is about to do that).
func (b *browsePage) tagExplorerContent() fyne.CanvasObject {
	x := b.ensureTagExplorer()
	b.setExplorerOpen(true)
	return x.Object()
}

// showTagExplorer pushes the tag explorer to the window. On desktop it is a
// persistent BrowseView, so Back from an album returns here; on compact it is
// a transient full-screen page reached from the menu/Home button.
func (b *browsePage) showTagExplorer() {
	b.clearAlbumState()
	b.explorerReturn = false
	b.setViewTabsEnabled(true)
	x := b.ensureTagExplorer()
	b.win.SetContent(x.Object())
	if b.viewTabs != nil {
		b.viewTabs.setActive(config.BrowseTags)
	}
	b.setExplorerOpen(true)
}

// openTagExplorer is the menu/Home/drawer entry point. On desktop it switches
// the persisted wall view; on compact it shows the transient page without
// changing the wall's chosen view.
func (b *browsePage) openTagExplorer() {
	b.closeSidebar()
	if b.compact {
		b.showTagExplorer()
		return
	}
	b.setBrowseView(config.BrowseTags)
}

// tagExplorerOpen reports whether the explorer content is the active browse
// view. It drives the App's Back handler and the compact menu.
func (b *browsePage) tagExplorerOpen() bool { return b.explorerOpen }

func (b *browsePage) setExplorerOpen(open bool) {
	if b.explorerOpen == open {
		return
	}
	b.explorerOpen = open
	if b.onExplorerToggled != nil {
		b.onExplorerToggled(open)
	}
}

// closeTagExplorerState clears the active flag when another full-screen view
// replaces the explorer without re-entering showBrowse (compact settings/queue).
func (b *browsePage) closeTagExplorerState() { b.setExplorerOpen(false) }

// leaveTagExplorer unwinds one layer for Back/Escape: compact detail, then the
// filter, then the view. It returns false only when there was nothing to do.
func (b *browsePage) leaveTagExplorer() {
	if b.tagExplorer != nil && b.tagExplorer.back() {
		return
	}
	if b.compact {
		b.showBrowse()
		return
	}
	b.setBrowseView(config.BrowseCovers)
}

// applyTagFilter hands the explorer's composed filter to the normal wall: it
// mirrors the selection into the sidebar, persists the cover view, and runs
// the existing tag query (or the latest listing when only excludes remain).
func (b *browsePage) applyTagFilter(include, exclude []string) {
	b.explorerReturn = false
	if b.ts != nil {
		b.ts.SetSelectedFiltered(include, exclude)
	}
	b.updateFilterChips()
	b.albumOpen = false
	if b.sess() != nil {
		b.sess().Cfg.BrowseView = config.BrowseCovers
		if err := config.Save(b.sess().Cfg); err != nil {
			dialog.ShowError(err, b.win)
		}
	}
	if len(include) == 0 {
		b.refreshLatest()
	} else {
		b.refreshAlbums(include, exclude)
	}
	if b.ts != nil {
		go b.refineTags(include, exclude)
	}
}
