package tui

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"ader/internal/book"
	"ader/internal/library"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

const (
	librarySearchView      = "library-search"
	libraryResultsView     = "library-results"
	librarySearchDelay     = 180 * time.Millisecond
	libraryScreenMinWidth  = 12
	libraryScreenMinHeight = 7
)

const (
	libraryLoadingFrames   = "|/-\\"
	libraryLoadingInterval = 120 * time.Millisecond
)

type librarySearchMode int

const (
	librarySearchAll librarySearchMode = iota
	librarySearchAuthors
	librarySearchSeries
	librarySearchTitles
	librarySearchModeCount
)

type libraryScreenSource interface {
	FindBooks(ctx context.Context, text string, scope library.BookScope, order library.BookOrder) ([]library.Entry, int, error)
	FindGroupBooks(ctx context.Context, query, name string, scope library.BookScope, order library.BookOrder) ([]library.Entry, int, error)
	SearchAuthors(ctx context.Context, query string) ([]string, error)
	SearchSeries(ctx context.Context, query string) ([]string, error)
	OpenWithLocation(ctx context.Context, id library.EntryID) (*book.Book, book.Location, error)
	Status() library.IndexStatus
}

type librarySearchResult struct {
	books      []library.Entry
	names      []string
	total      int
	err        error
	status     library.IndexStatus
	bookLabels []library.BookLabel
}

type libraryGroupView struct {
	name                 string
	scope                library.BookScope
	parentGroup          *libraryGroupView
	parentOpenErr        error
	parentMode           librarySearchMode
	parentQuery          string
	parentResults        librarySearchResult
	parentSelection      openList
	parentOrder          library.BookOrder
	parentResultsFocused bool
}

type libraryLoading struct {
	cancel   context.CancelFunc
	timer    *time.Timer
	frame    int
	progress atomic.Uint32
	sweep    uint64
}

type libraryScreen struct {
	source         libraryScreenSource
	entry          library.RegistryEntry
	mode           librarySearchMode
	query          string
	results        librarySearchResult
	openErr        error
	selection      openList
	group          *libraryGroupView
	pending        bool
	timer          *time.Timer
	cancel         context.CancelFunc
	loading        *libraryLoading
	indexStatus    library.IndexStatus
	indexErr       error
	order          library.BookOrder
	resultsFocused bool
	sortMenu       *librarySortMenu
	bookMenu       *libraryBookMenu
	resultScroll   *libraryResultScroll
}

func (s *libraryScreen) startIndex(reindex func(context.Context, func(library.IndexProgress)) error, enqueue func(func())) {
	if enqueue == nil {
		enqueue = func(func()) {}
	}
	ctx, cancel := context.WithCancel(context.Background())
	loading := &libraryLoading{cancel: cancel}
	s.loading = loading
	s.indexErr = nil
	s.indexStatus = library.IndexStatus{}
	s.scheduleLoadingFrame(ctx, loading, enqueue)
	report := func(progress library.IndexProgress) {
		loading.progress.Store(uint32(progress.Stage)<<8 | uint32(progress.Percent))
	}
	go func() {
		err := reindex(ctx, report)
		if ctx.Err() != nil {
			return
		}
		enqueue(func() {
			if s.loading != loading || ctx.Err() != nil {
				return
			}
			s.cancelIndex()
			if err != nil {
				s.indexErr = err
				return
			}
			if s.source != nil {
				s.indexStatus = s.source.Status()
			}
			s.scheduleSearch(enqueue)
		})
	}()
}

func (s *libraryScreen) scheduleLoadingFrame(ctx context.Context, loading *libraryLoading, enqueue func(func())) {
	if enqueue == nil {
		enqueue = func(func()) {}
	}
	loading.timer = time.AfterFunc(libraryLoadingInterval, func() {
		if ctx.Err() != nil {
			return
		}
		enqueue(func() {
			if s.loading != loading || ctx.Err() != nil {
				return
			}
			loading.frame = (loading.frame + 1) % len(libraryLoadingFrames)
			loading.sweep++
			s.scheduleLoadingFrame(ctx, loading, enqueue)
		})
	})
}

func (s *libraryScreen) cancelIndex() {
	loading := s.loading
	if loading == nil {
		return
	}
	if loading.timer != nil {
		loading.timer.Stop()
		loading.timer = nil
	}
	if loading.cancel != nil {
		loading.cancel()
		loading.cancel = nil
	}
	s.loading = nil
}

func searchLibrary(ctx context.Context, source libraryScreenSource, mode librarySearchMode, query string, order library.BookOrder) librarySearchResult {
	if source == nil {
		return librarySearchResult{}
	}
	var result librarySearchResult
	switch mode {
	case librarySearchAuthors:
		names, err := source.SearchAuthors(ctx, query)
		result = librarySearchResult{names: names, err: err}
	case librarySearchSeries:
		names, err := source.SearchSeries(ctx, query)
		result = librarySearchResult{names: names, err: err}
	case librarySearchTitles:
		books, total, err := source.FindBooks(ctx, query, library.BookScopeTitle, order)
		result = librarySearchResult{books: books, total: total, err: err}
	default:
		books, total, err := source.FindBooks(ctx, query, library.BookScopeAll, order)
		result = librarySearchResult{books: books, total: total, err: err}
	}
	if result.err == nil && ctx.Err() == nil {
		result.status = source.Status()
	}
	return result
}

func (mode librarySearchMode) sectionTitle() string {
	switch mode {
	case librarySearchAuthors:
		return "Authors"
	case librarySearchSeries:
		return "Series"
	case librarySearchTitles:
		return "Books"
	default:
		return "Books"
	}
}

func librarySearchModeName(mode librarySearchMode) string {
	switch mode {
	case librarySearchAuthors:
		return "Authors"
	case librarySearchSeries:
		return "Series"
	case librarySearchTitles:
		return "Title"
	default:
		return "All"
	}
}

func (s *libraryScreen) edit(key gocui.Key, ch rune) bool {
	switch {
	case key == gocui.KeyBackspace || key == gocui.KeyBackspace2:
		if s.query == "" {
			return false
		}
		_, size := utf8.DecodeLastRuneInString(s.query)
		s.query = s.query[:len(s.query)-size]
	case key == gocui.KeySpace:
		s.query += " "
	case unicode.IsPrint(ch):
		s.query += string(ch)
	default:
		return false
	}
	s.clearResults()
	return true
}

func (s *libraryScreen) switchMode(step int) {
	if s.group != nil {
		return
	}
	count := int(librarySearchModeCount)
	mode := ((int(s.mode)+step)%count + count) % count
	s.mode = librarySearchMode(mode)
	s.resultsFocused = false
	s.clearResults()
}

func (s *libraryScreen) scheduleSearch(enqueue func(func())) {
	if s.loading != nil || s.indexErr != nil {
		return
	}
	if s.group == nil && strings.TrimSpace(s.query) == "" {
		return
	}
	s.requestSearch(librarySearchDelay, library.EntryID{}, enqueue)
}

func (s *libraryScreen) requestSearch(delay time.Duration, keep library.EntryID, enqueue func(func())) {
	if s == nil || s.loading != nil || s.indexErr != nil {
		return
	}
	s.clearResults()
	group := s.group
	query := s.query
	blank := strings.TrimSpace(query) == ""
	if group == nil && blank {
		return
	}
	filtered := group != nil && !blank
	if enqueue == nil {
		enqueue = func(func()) {}
	}
	mode, source, order := s.mode, s.source, s.order
	s.pending = true
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	run := func() {
		var result librarySearchResult
		if group != nil {
			if source != nil && ctx.Err() == nil {
				var books []library.Entry
				var total int
				var err error
				if filtered {
					books, total, err = source.FindGroupBooks(ctx, query, group.name, group.scope, order)
				} else {
					books, total, err = source.FindBooks(ctx, group.name, group.scope, order)
				}
				result = librarySearchResult{books: books, total: total, err: err}
				if err == nil && ctx.Err() == nil {
					result.status = source.Status()
					if filtered {
						matcher, matcherErr := library.NewBookLabelMatcher(ctx, query, library.BookScopeAll, "")
						if matcherErr != nil {
							result.err = matcherErr
							result.bookLabels = nil
						} else if labels, labelErr := matcher.Labels(ctx, result.books); labelErr != nil {
							result.err = labelErr
							result.bookLabels = nil
						} else {
							result.bookLabels = labels
						}
					}
				}
			}
		} else {
			result = searchLibrary(ctx, source, mode, query, order)
			if result.err == nil && ctx.Err() == nil && (mode == librarySearchAll || mode == librarySearchTitles) {
				scope := library.BookScopeAll
				if mode == librarySearchTitles {
					scope = library.BookScopeTitle
				}
				matcher, matcherErr := library.NewBookLabelMatcher(ctx, query, scope, "")
				if matcherErr != nil {
					result.err = matcherErr
					result.bookLabels = nil
				} else if labels, labelErr := matcher.Labels(ctx, result.books); labelErr != nil {
					result.err = labelErr
					result.bookLabels = nil
				} else {
					result.bookLabels = labels
				}
			}
		}
		if ctx.Err() != nil {
			return
		}
		enqueue(func() {
			if ctx.Err() != nil {
				return
			}
			s.results = result
			s.pending = false
			s.timer = nil
			s.cancel = nil
			cancel()
			if keep.Key != "" {
				found := -1
				for index, entry := range result.books {
					if entry.ID == keep {
						found = index
						break
					}
				}
				if found >= 0 {
					s.selection = openList{selected: found}
				} else {
					s.selection = openList{}
				}
			}
		})
	}
	if delay > 0 {
		s.timer = time.AfterFunc(delay, run)
	} else {
		go run()
	}
}

func (s *libraryScreen) cancelSearch() {
	s.stopResultScroll()
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.pending = false
}

func (s *libraryScreen) clearResults() {
	s.cancelSearch()
	s.results = librarySearchResult{}
	s.openErr = nil
	s.selection = openList{}
	s.pending = false
}

func (s *libraryScreen) move(step int) {
	count := s.resultCount()
	selected := max(0, min(s.selection.selected+step, count-1))
	if selected == s.selection.selected {
		return
	}
	s.selection.selected = selected
	s.stopResultScroll()
}

func (s *libraryScreen) bookMode() bool {
	return s.group != nil || s.mode == librarySearchAll || s.mode == librarySearchTitles
}

func (s *libraryScreen) resultCount() int {
	if s.loading != nil || s.indexErr != nil || s.pending || s.results.err != nil {
		return 0
	}
	if s.bookMode() {
		return len(s.results.books)
	}
	return len(s.results.names)
}

func (s *libraryScreen) selectedBook() (library.Entry, bool) {
	if s.loading != nil || s.indexErr != nil || s.pending || s.results.err != nil || !s.bookMode() {
		return library.Entry{}, false
	}
	if s.selection.selected < 0 || s.selection.selected >= len(s.results.books) {
		return library.Entry{}, false
	}
	return s.results.books[s.selection.selected], true
}

func (s *libraryScreen) enterGroup(name string, scope library.BookScope, enqueue func(func())) {
	if s == nil || s.source == nil {
		return
	}
	parentOpenErr := error(nil)
	if s.bookMode() {
		parentOpenErr = s.openErr
	}
	group := &libraryGroupView{
		name:                 name,
		scope:                scope,
		parentGroup:          s.group,
		parentOpenErr:        parentOpenErr,
		parentMode:           s.mode,
		parentQuery:          s.query,
		parentResults:        s.results,
		parentSelection:      s.selection,
		parentOrder:          s.order,
		parentResultsFocused: s.resultsFocused,
	}
	s.cancelSearch()
	s.group = group
	s.mode = librarySearchAll
	s.query = ""
	s.openErr = nil
	s.resultsFocused = false
	s.selection = openList{}
	s.requestSearch(0, library.EntryID{}, enqueue)
}

func (s *libraryScreen) openGroup(enqueue func(func())) {
	if s == nil || s.group != nil || s.loading != nil || s.indexErr != nil || s.pending || s.results.err != nil ||
		(s.mode != librarySearchAuthors && s.mode != librarySearchSeries) {
		return
	}
	index := s.selection.selected
	if index < 0 || index >= len(s.results.names) {
		return
	}
	name := s.results.names[index]
	if s.source == nil {
		return
	}
	scope := library.BookScopeAuthor
	if s.mode == librarySearchSeries {
		scope = library.BookScopeSeries
	}
	s.enterGroup(name, scope, enqueue)
}

func (s *libraryScreen) closeGroup() bool {
	if s == nil || s.group == nil {
		return false
	}
	group := s.group
	s.cancelSearch()
	s.group = group.parentGroup
	s.mode = group.parentMode
	s.query = group.parentQuery
	s.results = group.parentResults
	s.selection = group.parentSelection
	s.openErr = group.parentOpenErr
	s.order = group.parentOrder
	s.resultsFocused = group.parentResultsFocused
	return true
}

func libraryResultLabel(entry library.Entry) string {
	if strings.TrimSpace(entry.Metadata.Title) == "" {
		entry.Metadata.Title = entry.Filename()
	}
	return displayOpenText(entry.SearchText())
}

func (r *reader) openLibraryScreen(g *gocui.Gui) error {
	d := &r.opener
	count := len(d.libraries)
	if count == 0 {
		return nil
	}
	selected := max(0, min(d.librariesList.selected, count-1))
	entry := d.libraries[selected]
	directory := r.libraryDirectories[entry.Path]
	if directory == nil {
		var err error
		directory, err = library.NewDirectory(entry.Path)
		if err != nil {
			d.message = err.Error()
			return nil
		}
	}
	if g != nil {
		w, h := g.Size()
		if w < libraryScreenMinWidth || h < libraryScreenMinHeight {
			d.message = "Enlarge the terminal"
			return nil
		}
	}
	d.message = ""
	s := &libraryScreen{source: directory, entry: entry, order: libraryDefaultOrder}
	r.libraryScreen = s
	if g == nil {
		return nil
	}
	s.startIndex(directory.PrepareWithProgress, libraryEnqueue(g))
	if err := r.drawLibraryScreen(g, r.activeTheme()); err != nil {
		s.cancelIndex()
		r.libraryScreen = nil
		return err
	}
	return nil
}

func (r *reader) closeLibraryScreen(g *gocui.Gui) error {
	s := r.libraryScreen
	if s == nil {
		return nil
	}
	s.stopResultScroll()
	s.cancelSearch()
	s.cancelIndex()
	s.sortMenu = nil
	s.bookMenu = nil
	if directory, ok := s.source.(*library.Directory); ok && s.entry.Path != "" {
		if directory.Status().INPX {
			if r.libraryDirectories == nil {
				r.libraryDirectories = make(map[string]*library.Directory)
			}
			r.libraryDirectories[s.entry.Path] = directory
		} else if r.libraryDirectories != nil {
			delete(r.libraryDirectories, s.entry.Path)
		}
	}
	r.libraryScreen = nil
	if g == nil {
		return nil
	}
	g.Cursor = false
	if err := deleteDialogPane(g, librarySearchView); err != nil {
		return err
	}
	if err := deleteDialogPane(g, libraryResultsView); err != nil {
		return err
	}
	if err := deleteDialogPane(g, librarySortView); err != nil {
		return err
	}
	if err := deleteDialogPane(g, libraryBookMenuView); err != nil {
		return err
	}
	target := "status"
	if r.opener.active {
		target = openView
	}
	if _, err := g.SetCurrentView(target); err != nil {
		if err != gocui.ErrUnknownView {
			return err
		}
		if target != "status" {
			if _, fallback := g.SetCurrentView("status"); fallback != nil && fallback != gocui.ErrUnknownView {
				return fallback
			}
		}
	}
	return nil
}

func (r *reader) escapeLibraryScreen(g *gocui.Gui) error {
	s := r.libraryScreen
	if s == nil {
		return nil
	}
	if s.bookMenu != nil {
		return r.finishLibraryBookMenu(g, false)
	}
	if s.sortMenu != nil {
		return r.closeLibrarySort(g, false)
	}
	if s.closeGroup() {
		if g != nil {
			g.Cursor = !s.resultsFocused && s.sortMenu == nil
		}
		return nil
	}
	return r.closeLibraryScreen(g)
}

func (r *reader) bindLibraryScreen(g *gocui.Gui) error {
	if err := r.bindLibrarySort(g); err != nil {
		return err
	}
	if err := r.bindLibraryBookMenu(g); err != nil {
		return err
	}
	for _, binding := range []struct {
		key     gocui.Key
		handler func(*gocui.Gui) error
	}{
		{gocui.KeyTab, func(g *gocui.Gui) error {
			if s := r.libraryScreen; s != nil && s.group == nil && s.sortMenu == nil && s.bookMenu == nil {
				s.switchMode(1)
				if g != nil {
					g.Cursor = true
				}
				s.scheduleSearch(libraryEnqueue(g))
			}
			return nil
		}},
		{gocui.KeyBacktab, func(g *gocui.Gui) error {
			if s := r.libraryScreen; s != nil && s.group == nil && s.sortMenu == nil && s.bookMenu == nil {
				s.switchMode(-1)
				if g != nil {
					g.Cursor = true
				}
				s.scheduleSearch(libraryEnqueue(g))
			}
			return nil
		}},
		{gocui.KeyArrowUp, func(g *gocui.Gui) error {
			if s := r.libraryScreen; s != nil && s.sortMenu == nil && s.bookMenu == nil {
				if !(s.bookMode() && !s.resultsFocused) {
					s.move(-1)
				}
				if g != nil {
					g.Cursor = !s.resultsFocused
				}
			}
			return nil
		}},
		{gocui.KeyArrowDown, func(g *gocui.Gui) error {
			if s := r.libraryScreen; s != nil && s.sortMenu == nil && s.bookMenu == nil {
				if s.bookMode() && !s.resultsFocused {
					if s.resultCount() > 0 {
						s.resultsFocused = true
					}
				} else {
					s.move(1)
				}
				if g != nil {
					g.Cursor = !s.resultsFocused
				}
			}
			return nil
		}},
		{gocui.KeyEnter, func(g *gocui.Gui) error {
			return r.openLibraryResult(g)
		}},
		{gocui.KeyEsc, func(g *gocui.Gui) error {
			return r.escapeLibraryScreen(g)
		}},
		{gocui.KeyBackspace, func(g *gocui.Gui) error {
			r.editLibraryScreen(gocui.KeyBackspace, 0, g)
			return nil
		}},
		{gocui.KeyBackspace2, func(g *gocui.Gui) error {
			r.editLibraryScreen(gocui.KeyBackspace2, 0, g)
			return nil
		}},
	} {
		binding := binding
		if err := g.SetKeybinding(librarySearchView, binding.key, gocui.ModNone, func(g *gocui.Gui, _ *gocui.View) error {
			return binding.handler(g)
		}); err != nil {
			return err
		}
	}
	return nil
}

func libraryEnqueue(g *gocui.Gui) func(func()) {
	return func(apply func()) {
		if g == nil {
			return
		}
		g.Update(func(*gocui.Gui) error {
			apply()
			return nil
		})
	}
}

func (r *reader) editLibraryScreen(key gocui.Key, ch rune, g *gocui.Gui) {
	s := r.libraryScreen
	if s == nil || s.sortMenu != nil || s.bookMenu != nil {
		return
	}
	editing := key == gocui.KeyBackspace || key == gocui.KeyBackspace2 || key == gocui.KeySpace || unicode.IsPrint(ch)
	if !editing {
		return
	}
	if s.resultsFocused {
		if !s.bookMode() {
			return
		}
		s.resultsFocused = false
		if g != nil {
			g.Cursor = true
		}
	}
	if !s.edit(key, ch) {
		return
	}
	if g == nil {
		return
	}
	s.scheduleSearch(libraryEnqueue(g))
}

func libraryScreenRect(w, h int) (x, y, width, height int, ok bool) {
	if w < libraryScreenMinWidth || h < libraryScreenMinHeight {
		return 0, 0, 0, 0, false
	}
	width = min(w, max(libraryScreenMinWidth, w*3/4))
	height = min(h, max(libraryScreenMinHeight, h*3/4))
	return (w - width) / 2, (h - height) / 2, width, height, true
}

func (r *reader) drawLibraryScreen(g *gocui.Gui, theme Theme) error {
	s := r.libraryScreen
	if s == nil || g == nil {
		return nil
	}
	w, h := g.Size()
	x, y, width, height, ok := libraryScreenRect(w, h)
	if !ok {
		return r.closeLibraryScreen(g)
	}
	if err := r.drawLibrarySearchPane(g, theme, s, x, y, width); err != nil {
		return err
	}
	if err := drawLibraryResultsPane(g, theme, s, x, y+3, width, height-3); err != nil {
		return err
	}
	if s.bookMenu != nil {
		return r.drawLibraryBookMenu(g, theme)
	}
	if s.sortMenu == nil {
		if _, err := g.SetCurrentView(librarySearchView); err != nil {
			return err
		}
		g.Cursor = !s.resultsFocused
	} else {
		g.Cursor = false
	}
	s.scheduleResultScroll(libraryEnqueue(g))
	return nil
}

func (r *reader) drawLibrarySearchPane(g *gocui.Gui, theme Theme, s *libraryScreen, x, y, width int) error {
	frameName := librarySearchView + "-frame"
	frame, err := g.SetView(frameName, x-1, y-1, x+width, y+3)
	if err != nil && err != gocui.ErrUnknownView {
		return err
	}
	frame.Frame = false
	frame.ClipWideUnderlay = true
	frame.FgColor, frame.BgColor = theme.FocusColor, theme.FooterBackground
	frame.Clear()
	inner := max(0, width-2)
	top := librarySearchBorder(width, s.mode, s.entry, theme.FocusColor, s.group)
	middle := "│" + strings.Repeat(" ", inner) + "│"
	bottom := "╰" + strings.Repeat("─", inner) + "╯"
	fmt.Fprint(frame, top+"\n"+middle+"\n"+bottom)
	if _, err := g.SetViewOnTop(frameName); err != nil {
		return err
	}

	view, err := g.SetView(librarySearchView, x, y, x+width-1, y+2)
	if err != nil && err != gocui.ErrUnknownView {
		return err
	}
	view.Frame = false
	view.FgColor, view.BgColor = theme.FooterText, theme.FooterBackground
	view.Editable = true
	view.Editor = gocui.EditorFunc(func(_ *gocui.View, key gocui.Key, ch rune, _ gocui.Modifier) {
		r.editLibraryScreen(key, ch, g)
	})
	view.Clear()
	drawLibrarySearchLine(view, s)
	_, err = g.SetViewOnTop(librarySearchView)
	return err
}

func librarySearchBorder(width int, mode librarySearchMode, entry library.RegistryEntry, highlight gocui.Attribute, group *libraryGroupView) string {
	inner := max(0, width-2)
	var border strings.Builder
	border.WriteRune('╭')
	total := 0
	if group != nil {
		prefix := "Author: "
		if group.scope == library.BookScopeSeries {
			prefix = "Series: "
		}
		label := "[" + prefix + libraryDisplayText(displayOpenText(group.name)) + "]"
		if runewidth.StringWidth(label) > inner {
			label = runewidth.Truncate(label, inner, "")
		}
		total = runewidth.StringWidth(label)
		border.WriteString(highlightOpenRow(paneCells(label), highlight))
	} else {
		var labels [librarySearchModeCount]string
		total = len(labels) - 1
		for value := librarySearchMode(0); value < librarySearchModeCount; value++ {
			label := "[" + librarySearchModeName(value) + "]"
			labels[value] = label
			total += runewidth.StringWidth(label)
		}
		if mode < 0 || mode >= librarySearchModeCount {
			mode = librarySearchAll
		}
		if total <= inner {
			for value, label := range labels {
				if value > 0 {
					border.WriteByte(' ')
				}
				if librarySearchMode(value) == mode {
					border.WriteString(highlightOpenRow(label, highlight))
				} else {
					border.WriteString(label)
				}
			}
		} else {
			active := runewidth.Truncate(labels[mode], inner, "")
			border.WriteString(highlightOpenRow(active, highlight))
			total = runewidth.StringWidth(active)
		}
	}
	room := inner - total
	right := ""
	if room >= 4 {
		name := libraryDisplayText(libraryLabel(entry))
		right = "[" + runewidth.Truncate(name, room-3, "…") + "]"
	}
	border.WriteString(strings.Repeat("─", room-runewidth.StringWidth(right)))
	border.WriteString(paneCells(right))
	border.WriteRune('╮')
	return border.String()
}

func drawLibrarySearchLine(view *gocui.View, s *libraryScreen) {
	columns, rows := view.Size()
	if columns <= 0 || rows <= 0 {
		return
	}
	const fullPrefix = " Search: "
	prefix := fullPrefix
	if columns-runewidth.StringWidth(prefix) < 3 {
		room := columns - 5
		label := ""
		if room > 0 {
			label = runewidth.Truncate("Find:", room, "")
		}
		if label != "" {
			prefix = " " + label + " "
		} else {
			prefix = " "
		}
		if runewidth.StringWidth(prefix) > columns {
			prefix = runewidth.Truncate(prefix, columns, "")
		}
	}
	prefixWidth := runewidth.StringWidth(prefix)
	fieldWidth := max(0, columns-prefixWidth)
	visible, cells := libraryNameLine(s.query, max(0, fieldWidth-1))
	field := paneCells(visible) + strings.Repeat(" ", max(0, fieldWidth-cells))
	background := libraryInputBackground(view.FgColor, view.BgColor) - 1
	fmt.Fprintf(view, "%s\x1b[48;5;%dm%s\x1b[0m", prefix, background, field)
	x := prefixWidth + cells
	x = max(0, min(x, columns-1))
	if !s.resultsFocused && s.sortMenu == nil && s.bookMenu == nil {
		_ = view.SetCursor(x, 0)
	}
}

func libraryResultsTitle(s *libraryScreen, cells int) string {
	title := "[" + s.mode.sectionTitle() + "]"
	if s.group != nil {
		title = "[Books: " + libraryDisplayText(displayOpenText(s.group.name)) + "]"
	}
	prefix := ""
	suffix := ""
	status := s.results.status
	if status.SkippedINPXFiles > 0 || status.SkippedINPXRows > 0 {
		prefix = "[!] "
		suffix = fmt.Sprintf(" INPX: %d files, %d rows skipped", status.SkippedINPXFiles, status.SkippedINPXRows)
	}
	extra := ""
	if s.group == nil && (s.mode == librarySearchAuthors || s.mode == librarySearchSeries) {
		if libraryResultsCapped(s) {
			extra = fmt.Sprintf(" Limit: %d", library.SearchResultLimit)
		}
	} else if len(s.results.books) > 0 && !s.pending && s.loading == nil && s.indexErr == nil && s.results.err == nil {
		extra = fmt.Sprintf(" %d", s.results.total)
		if s.results.total > len(s.results.books) {
			extra += fmt.Sprintf(" · %d shown", len(s.results.books))
		}
	}
	if extra != "" && runewidth.StringWidth(prefix+title+extra+suffix) > cells {
		extra = ""
	}
	return prefix + title + extra + suffix
}

func libraryResultsCapped(s *libraryScreen) bool {
	if s.group != nil || s.pending || s.loading != nil || s.indexErr != nil || s.results.err != nil {
		return false
	}
	if s.mode == librarySearchAuthors || s.mode == librarySearchSeries {
		return len(s.results.names) >= library.SearchResultLimit
	}
	return len(s.results.books) >= library.SearchResultLimit
}

func libraryResultsFooter(s *libraryScreen) string {
	if s.group != nil {
		if s.resultsFocused {
			if s.resultCount() > 0 {
				return " s Sort  Up/Down  Esc  Enter "
			}
			return " Up/Down  Esc  Enter "
		}
		if s.resultCount() > 0 {
			return " Down List  Up/Down  Esc  Enter "
		}
		return " Esc  Enter "
	}
	if s.mode == librarySearchAuthors || s.mode == librarySearchSeries {
		return " Tab/Shift+Tab  Up/Down  Esc  Enter "
	}
	if s.resultsFocused {
		if s.resultCount() > 0 {
			return " s Sort  Up/Down  Tab/Shift+Tab  Esc  Enter "
		}
		return " Up/Down  Tab/Shift+Tab  Esc  Enter "
	}
	if s.resultCount() > 0 {
		return " Down List  Up/Down  Tab/Shift+Tab  Esc  Enter "
	}
	return " Tab/Shift+Tab  Esc  Enter "
}

func drawLibraryResultsPane(g *gocui.Gui, theme Theme, s *libraryScreen, x, y, width, height int) error {
	title := libraryResultsTitle(s, width-2)
	footer := libraryResultsFooter(s)
	view, err := dialogPane(g, libraryResultsView, title, footer, x, y, width, height,
		theme.FooterText, theme.FooterBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	frame, err := g.View(libraryResultsView + "-frame")
	if err != nil {
		return err
	}
	frame.ClipWideUnderlay = true
	drawLibraryResults(view, s, theme.FocusColor)
	return nil
}

func libraryLoadingLine(columns, frame int, sweep uint64, progress library.IndexProgress, accent gocui.Attribute) (text string, cells int) {
	frames := []rune(libraryLoadingFrames)
	glyph := frames[frame%len(frames)]
	label := "Loading"
	fits := func(candidate string) bool {
		return 2+utf8.RuneCountInString(candidate) <= columns
	}
	switch progress.Stage {
	case library.IndexReadingINPX:
		percent := int(progress.Percent)
		full := fmt.Sprintf("Reading INPX %d%%", percent)
		medium := fmt.Sprintf("Read %d%%", percent)
		switch {
		case fits(full):
			label = full
		case fits(medium):
			label = medium
		default:
			label = fmt.Sprintf("Read%d%%", percent)
		}
	case library.IndexBuilding:
		label = libraryIndexBuildingLabel(columns, progress.Percent)
	}
	labelRunes := []rune(label)
	labelCells := len(labelRunes)
	start := int(sweep%uint64(labelCells+1)) - 1
	var styled strings.Builder
	accentActive := false
	for index, ch := range labelRunes {
		wantAccent := index >= start && index < start+2
		if wantAccent && !accentActive {
			fmt.Fprintf(&styled, "\x1b[38;5;%dm", accent-1)
			accentActive = true
		} else if !wantAccent && accentActive {
			styled.WriteString("\x1b[39m")
			accentActive = false
		}
		styled.WriteRune(ch)
	}
	if accentActive {
		styled.WriteString("\x1b[39m")
	}
	prefix := string(glyph) + " "
	return prefix + styled.String(), utf8.RuneCountInString(prefix) + labelCells
}

func libraryIndexBuildingLabel(columns int, percent uint8) string {
	fits := func(label string) bool {
		return 2+utf8.RuneCountInString(label) <= columns
	}
	if label := fmt.Sprintf("Indexing %d%%", percent); fits(label) {
		return label
	}
	if label := fmt.Sprintf("Index %d%%", percent); fits(label) {
		return label
	}
	return fmt.Sprintf("Idx %d%%", percent)
}

func drawLibraryResultsScrollbar(rows, top, count int) []string {
	if rows <= 0 {
		return nil
	}
	bar := make([]string, rows)
	if count <= rows {
		return bar
	}
	thumbHeight := max(1, rows*rows/count)
	maxTop := count - rows
	thumbTop := 0
	if maxTop > 0 {
		thumbTop = top * (rows - thumbHeight) / maxTop
	}
	for row := 0; row < rows; row++ {
		if row >= thumbTop && row < thumbTop+thumbHeight {
			bar[row] = "▓"
		} else {
			bar[row] = "░"
		}
	}
	return bar
}

func libraryStyledCellCount(text string) int {
	cells := 0
	for i := 0; i < len(text); {
		if text[i] == '\x1b' && i+1 < len(text) && text[i+1] == '[' {
			end := i + 2
			for end < len(text) && text[end] != 'm' {
				end++
			}
			if end < len(text) {
				i = end + 1
				continue
			}
		}
		_, size := utf8.DecodeRuneInString(text[i:])
		cells++
		i += size
	}
	return cells
}

func libraryScrollbarRow(line, cell string, columns int, fg gocui.Attribute) string {
	if cell == "" {
		return line
	}
	if pad := columns - 1 - libraryStyledCellCount(line); pad > 0 {
		line += strings.Repeat(" ", pad)
	}
	return line + fmt.Sprintf("\x1b[0m\x1b[38;5;%dm%s\x1b[0m", int(fg)-1, cell)
}

func drawLibraryResults(view *gocui.View, s *libraryScreen, accent gocui.Attribute) {
	columns, rows := view.Size()
	if columns <= 0 || rows <= 0 {
		s.stopResultScroll()
		return
	}
	if s.loading != nil {
		s.stopResultScroll()
		value := s.loading.progress.Load()
		progress := library.IndexProgress{
			Stage:   library.IndexStage(value >> 8),
			Percent: uint8(value & 0xff),
		}
		line, cells := libraryLoadingLine(columns, s.loading.frame, s.loading.sweep, progress, accent)
		column := max(0, (columns-cells)/2)
		row := max(0, (rows-1)/2)
		if row > 0 {
			fmt.Fprint(view, strings.Repeat(" \n", row))
		}
		fmt.Fprintln(view, strings.Repeat(" ", column)+line)
		return
	}
	contentWidth := max(0, columns-2)
	var lines []string
	errorText := ""
	if s.indexErr != nil {
		errorText = s.indexErr.Error()
	} else if s.results.err != nil {
		errorText = s.results.err.Error()
	} else if s.openErr != nil {
		errorText = s.openErr.Error()
	}
	count := s.resultCount()
	scrollKept := false
	switch {
	case s.pending:
		lines = append(lines, libraryDisplayRow("Searching…", contentWidth, false, view.FgColor))
	case count > 0:
		listRows := rows
		if errorText != "" && listRows > 0 {
			listRows--
		}
		visible := min(count, listRows)
		if visible > 0 {
			selected := max(0, min(s.selection.selected, count-1))
			maxTop := max(0, count-visible)
			top := max(0, min(s.selection.top, selected, maxTop))
			top = max(top, selected-visible+1)
			top = max(0, min(top, maxTop))
			s.selection.top = top
			bodyWidth, _ := libraryBookBodyWidth(contentWidth)
			if bodyWidth < 0 {
				bodyWidth = 0
			}
			eligible := s.bookMode() && s.bookMenu == nil && s.sortMenu == nil &&
				s.selection.selected >= 0 && s.selection.selected < count &&
				s.selection.selected >= top && s.selection.selected < top+visible
			if eligible {
				scrollKept = true
			}
			for row := 0; row < visible; row++ {
				index := top + row
				selectedRow := index == s.selection.selected
				if s.bookMode() {
					entry := s.results.books[index]
					var label library.BookLabel
					if len(s.results.bookLabels) == len(s.results.books) {
						label = s.results.bookLabels[index]
					} else {
						label = library.BookLabel{Text: libraryResultLabel(entry)}
					}
					var scroll *libraryResultScroll
					if selectedRow && eligible {
						s.resetResultScroll(entry.ID, label, bodyWidth)
						scroll = s.resultScroll
					}
					lines = append(lines, libraryBookResultRowWindow(entry, label, contentWidth, selectedRow, scroll, view.FgColor, accent))
				} else {
					label := displayOpenText(s.results.names[index])
					lines = append(lines, libraryDisplayRow(label, contentWidth, selectedRow, view.FgColor))
				}
			}
			if errorText == "" && count > visible {
				bar := drawLibraryResultsScrollbar(visible, top, count)
				for row := 0; row < visible; row++ {
					if row < len(lines) && row < len(bar) {
						lines[row] = libraryScrollbarRow(lines[row], bar[row], columns, view.FgColor)
					}
				}
			}
		}
		if errorText != "" {
			lines = append(lines, libraryDisplayRow(errorText, contentWidth, false, view.FgColor))
		}
	case errorText != "":
		lines = append(lines, libraryDisplayRow(errorText, contentWidth, false, view.FgColor))
	case s.group != nil || strings.TrimSpace(s.query) != "":
		lines = append(lines, libraryDisplayRow("No results", contentWidth, false, view.FgColor))
	case s.indexStatus.Indexed:
		s.stopResultScroll()
		drawLibrarySearchGuide(view, columns, rows, s.indexStatus.BookCount)
		return
	}
	if !scrollKept {
		s.stopResultScroll()
	}
	for _, line := range lines {
		fmt.Fprintln(view, line)
	}
}

func drawLibrarySearchGuide(view *gocui.View, columns, rows, bookCount int) {
	if columns <= 0 || rows <= 0 {
		return
	}
	unit := "books"
	if bookCount == 1 {
		unit = "book"
	}
	var countLine string
	for _, candidate := range [...]string{
		fmt.Sprintf("%d %s in this library", bookCount, unit),
		fmt.Sprintf("%d %s", bookCount, unit),
		fmt.Sprintf("%d", bookCount),
	} {
		if len(candidate) <= columns {
			countLine = candidate
			break
		}
	}
	const (
		fullPrompt    = "Type in the field above to search."
		compactPrompt = "Type above"
	)
	prompt := fullPrompt
	if len(prompt) > columns {
		prompt = compactPrompt
		if len(prompt) > columns {
			prompt = prompt[:columns]
		}
	}
	var block [10]string
	height := 0
	if countLine != "" && rows > 1 {
		block[height] = countLine
		height++
	}
	block[height] = prompt
	height++
	remaining := rows - height

	var fitting [6]string
	fittingCount := 0
	for _, hint := range [...]string{
		"Tab / Shift+Tab: Switch search tabs",
		"Up / Down: Move through results",
		"Enter: Open a group or the book menu",
		"Esc: Go back",
		"/: Return to search from the book list",
		"s: Sort books when the list is focused",
	} {
		if len(hint) <= columns {
			fitting[fittingCount] = hint
			fittingCount++
		}
	}
	if fittingCount > 0 {
		if fittingCount+1 <= remaining {
			block[height] = ""
			height++
			for index := 0; index < fittingCount; index++ {
				block[height] = fitting[index]
				height++
			}
		} else if remaining > 0 {
			take := min(remaining, fittingCount)
			for index := 0; index < take; index++ {
				block[height] = fitting[index]
				height++
			}
		}
	}

	top := (rows - height) / 2
	if top > 0 {
		fmt.Fprint(view, strings.Repeat(" \n", top))
	}
	for index := 0; index < height; index++ {
		line := block[index]
		if line == "" {
			fmt.Fprintln(view, " ")
			continue
		}
		column := (columns - len(line)) / 2
		fmt.Fprintln(view, strings.Repeat(" ", column)+line)
	}
}

func libraryDisplayRow(text string, width int, selected bool, highlight gocui.Attribute) string {
	return " " + paneCells(libraryDisplayRowContent(text, width, selected, highlight))
}

func libraryDisplayRowContent(text string, width int, selected bool, highlight gocui.Attribute) string {
	text = runewidth.Truncate(libraryDisplayText(displayOpenText(text)), width, "…")
	if selected {
		text = highlightOpenRow(runewidth.FillRight(text, width), highlight)
	}
	return text
}

func (r *reader) openLibraryResult(g *gocui.Gui) error {
	s := r.libraryScreen
	if s == nil || s.source == nil || s.sortMenu != nil || s.bookMenu != nil {
		return nil
	}
	if s.group == nil && (s.mode == librarySearchAuthors || s.mode == librarySearchSeries) {
		s.openGroup(libraryEnqueue(g))
		if g != nil && s.group != nil {
			g.Cursor = !s.resultsFocused && s.sortMenu == nil && s.bookMenu == nil
		}
		return nil
	}
	entry, ok := s.selectedBook()
	if !ok {
		return nil
	}
	s.stopResultScroll()
	s.bookMenu = newLibraryBookMenu(entry)
	if g == nil {
		return nil
	}
	if err := r.drawLibraryBookMenu(g, r.activeTheme()); err != nil {
		s.bookMenu = nil
		_ = deleteDialogPane(g, libraryBookMenuView)
		return err
	}
	return nil
}
