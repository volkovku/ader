package libraryui

import (
	"ader/internal/book"
	"ader/internal/library"
	"ader/internal/tui/bookdialog"
	"ader/internal/tui/ui"
	"context"
	"github.com/jroimartin/gocui"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	LibrarySearchPane      = "library-search"
	LibraryResultsView     = "library-results"
	LibrarySearchDelay     = 180 * time.Millisecond
	LibraryScreenMinWidth  = 12
	LibraryScreenMinHeight = 7
)

const (
	LibraryLoadingFrames   = "|/-\\"
	LibraryLoadingInterval = 120 * time.Millisecond
)

type LibrarySearchMode int

const (
	LibrarySearchAll LibrarySearchMode = iota
	LibrarySearchAuthors
	LibrarySearchSeries
	LibrarySearchTitles
	LibrarySearchModeCount
)

type LibraryScreenSource interface {
	FindBooks(ctx context.Context, text string, scope library.BookScope, order library.BookOrder) ([]library.Entry, int, error)
	FindGroupBooks(ctx context.Context, query, name string, scope library.BookScope, order library.BookOrder) ([]library.Entry, int, error)
	SearchAuthors(ctx context.Context, query string) ([]string, error)
	SearchSeries(ctx context.Context, query string) ([]string, error)
	OpenWithLocation(ctx context.Context, id library.EntryID) (*book.Book, book.Location, error)
	Status() library.IndexStatus
}

type LibrarySearchResult struct {
	Books      []library.Entry
	Names      []string
	Total      int
	Err        error
	Status     library.IndexStatus
	BookLabels []library.BookLabel
}

type LibraryGroupPresenter struct {
	screenLifecycle
	Name                 string
	Scope                library.BookScope
	ParentGroup          *LibraryGroupPresenter
	ParentOpenErr        error
	ParentMode           LibrarySearchMode
	ParentQuery          string
	ParentResults        LibrarySearchResult
	ParentSelection      ui.OpenList
	ParentOrder          library.BookOrder
	ParentResultsFocused bool
}

type LibraryLoading struct {
	Cancel   context.CancelFunc
	Timer    *time.Timer
	Frame    int
	Progress atomic.Uint32
	Sweep    uint64
}

func (loading *LibraryLoading) IndexProgress() library.IndexProgress {
	value := loading.Progress.Load()
	return library.IndexProgress{
		Stage: library.IndexStage(value >> 8), Percent: uint8(value & 0xff),
	}
}

type LibrarySearchPresenter struct {
	exportNotice   string
	exportTimer    *time.Timer
	catalog        *catalogSession
	parent         *LibrarySearchPresenter
	active         bool
	Source         LibraryScreenSource
	Entry          library.RegistryEntry
	Mode           LibrarySearchMode
	Query          string
	Results        LibrarySearchResult
	OpenErr        error
	Selection      ui.OpenList
	Group          *LibraryGroupPresenter
	Pending        bool
	Timer          *time.Timer
	Cancel         context.CancelFunc
	Loading        *LibraryLoading
	IndexStatus    library.IndexStatus
	IndexErr       error
	Order          library.BookOrder
	ResultsFocused bool
	SortMenu       *LibrarySortPresenter
	BookMenu       *LibraryBookMenuPresenter
	ResultScroll   *LibraryResultScroll
}

func (s *LibrarySearchPresenter) ShowExportNotice(filename string, post func(func())) {
	if s.exportTimer != nil {
		s.exportTimer.Stop()
	}
	s.exportNotice = "Saved " + filename
	var timer *time.Timer
	timer = time.AfterFunc(3*time.Second, func() {
		post(func() {
			if s.exportTimer == timer {
				s.exportNotice = ""
				s.exportTimer = nil
			}
		})
	})
	s.exportTimer = timer
}

func (s *LibrarySearchPresenter) StartIndex(reindex func(context.Context, func(library.IndexProgress)) error, enqueue func(func())) {
	if s.catalog != nil && s.catalog.index != s {
		s.catalog.index.StartIndex(reindex, enqueue)
		return
	}
	if enqueue == nil {
		enqueue = func(func()) {}
	}
	ctx, cancel := context.WithCancel(context.Background())
	loading := &LibraryLoading{Cancel: cancel}
	s.Loading = loading
	s.IndexErr = nil
	s.IndexStatus = library.IndexStatus{}
	if s.catalog != nil {
		s.catalog.visitScreens(func(screen *LibrarySearchPresenter) {
			screen.ClearResults()
			screen.Loading, screen.IndexErr, screen.IndexStatus = loading, nil, library.IndexStatus{}
		})
	}
	s.ScheduleLoadingFrame(ctx, loading, enqueue)
	report := func(progress library.IndexProgress) {
		loading.Progress.Store(uint32(progress.Stage)<<8 | uint32(progress.Percent))
	}
	go func() {
		err := reindex(ctx, report)
		if ctx.Err() != nil {
			return
		}
		enqueue(func() {
			if s.Loading != loading || ctx.Err() != nil {
				return
			}
			s.CancelIndex()
			s.IndexErr = err
			if err == nil && s.Source != nil {
				s.IndexStatus = s.Source.Status()
			}
			if s.catalog == nil {
				s.ScheduleSearch(enqueue)
				return
			}
			s.catalog.visitScreens(func(screen *LibrarySearchPresenter) {
				screen.IndexErr, screen.IndexStatus = s.IndexErr, s.IndexStatus
				screen.ScheduleSearch(enqueue)
			})
		})
	}()
}

func (s *LibrarySearchPresenter) ScheduleLoadingFrame(ctx context.Context, loading *LibraryLoading, enqueue func(func())) {
	if enqueue == nil {
		enqueue = func(func()) {}
	}
	loading.Timer = time.AfterFunc(LibraryLoadingInterval, func() {
		if ctx.Err() != nil {
			return
		}
		enqueue(func() {
			if s.Loading != loading || ctx.Err() != nil {
				return
			}
			loading.Frame = (loading.Frame + 1) % len(LibraryLoadingFrames)
			loading.Sweep++
			s.ScheduleLoadingFrame(ctx, loading, enqueue)
		})
	})
}

func (s *LibrarySearchPresenter) CancelIndex() {
	if s.catalog != nil && s.catalog.index != s {
		s.catalog.index.CancelIndex()
		return
	}
	loading := s.Loading
	if loading == nil {
		return
	}
	if loading.Timer != nil {
		loading.Timer.Stop()
		loading.Timer = nil
	}
	if loading.Cancel != nil {
		loading.Cancel()
		loading.Cancel = nil
	}
	s.Loading = nil
	if s.catalog != nil {
		s.catalog.visitScreens(func(screen *LibrarySearchPresenter) { screen.Loading = nil })
	}
}

func SearchLibrary(ctx context.Context, source LibraryScreenSource, mode LibrarySearchMode, query string, order library.BookOrder) LibrarySearchResult {
	if source == nil {
		return LibrarySearchResult{}
	}
	var result LibrarySearchResult
	switch mode {
	case LibrarySearchAuthors:
		names, err := source.SearchAuthors(ctx, query)
		result = LibrarySearchResult{Names: names, Err: err}
	case LibrarySearchSeries:
		names, err := source.SearchSeries(ctx, query)
		result = LibrarySearchResult{Names: names, Err: err}
	case LibrarySearchTitles:
		books, total, err := source.FindBooks(ctx, query, library.BookScopeTitle, order)
		result = LibrarySearchResult{Books: books, Total: total, Err: err}
	default:
		books, total, err := source.FindBooks(ctx, query, library.BookScopeAll, order)
		result = LibrarySearchResult{Books: books, Total: total, Err: err}
	}
	if result.Err == nil && ctx.Err() == nil {
		result.Status = source.Status()
	}
	return result
}

func (mode LibrarySearchMode) SectionTitle() string {
	switch mode {
	case LibrarySearchAuthors:
		return "Authors"
	case LibrarySearchSeries:
		return "Series"
	case LibrarySearchTitles:
		return "Books"
	default:
		return "Books"
	}
}

func LibrarySearchModeName(mode LibrarySearchMode) string {
	switch mode {
	case LibrarySearchAuthors:
		return "Authors"
	case LibrarySearchSeries:
		return "Series"
	case LibrarySearchTitles:
		return "Title"
	default:
		return "All"
	}
}

func (s *LibrarySearchPresenter) Edit(key gocui.Key, ch rune) bool {
	if key == gocui.KeySpace {
		ch = ' '
	}
	return s.EditText(ch, key == gocui.KeyBackspace || key == gocui.KeyBackspace2)
}

func (s *LibrarySearchPresenter) EditText(ch rune, backspace bool) bool {
	switch {
	case backspace:
		if s.Query == "" {
			return false
		}
		_, size := utf8.DecodeLastRuneInString(s.Query)
		s.Query = s.Query[:len(s.Query)-size]
	case unicode.IsPrint(ch):
		s.Query += string(ch)
	default:
		return false
	}
	s.ClearResults()
	return true
}

func (s *LibrarySearchPresenter) SwitchMode(step int) bool {
	if s.Group != nil {
		return false
	}
	count := int(LibrarySearchModeCount)
	next := LibrarySearchMode(((int(s.Mode)+step)%count + count) % count)
	if next == s.Mode {
		return false
	}
	s.ClearResults()
	s.Mode = next
	s.ResultsFocused = false
	return true
}

func (s *LibrarySearchPresenter) ScheduleSearch(enqueue func(func())) {
	if s.Loading != nil || s.IndexErr != nil {
		return
	}
	if s.Group == nil && strings.TrimSpace(s.Query) == "" {
		return
	}
	s.RequestSearch(LibrarySearchDelay, library.EntryID{}, enqueue)
}

func (s *LibrarySearchPresenter) RequestSearch(delay time.Duration, keep library.EntryID, enqueue func(func())) {
	if s == nil || s.Loading != nil || s.IndexErr != nil {
		return
	}
	s.ClearResults()
	group := s.Group
	query := s.Query
	blank := strings.TrimSpace(query) == ""
	if group == nil && blank {
		return
	}
	filtered := group != nil && !blank
	if enqueue == nil {
		enqueue = func(func()) {}
	}
	mode, source, order := s.Mode, s.Source, s.Order
	s.Pending = true
	ctx, cancel := context.WithCancel(context.Background())
	s.Cancel = cancel
	run := func() {
		var result LibrarySearchResult
		if group != nil {
			if source != nil && ctx.Err() == nil {
				var books []library.Entry
				var total int
				var err error
				if filtered {
					books, total, err = source.FindGroupBooks(ctx, query, group.Name, group.Scope, order)
				} else {
					books, total, err = source.FindBooks(ctx, group.Name, group.Scope, order)
				}
				result = LibrarySearchResult{Books: books, Total: total, Err: err}
				if err == nil && ctx.Err() == nil {
					result.Status = source.Status()
					if filtered {
						matcher, matcherErr := library.NewBookLabelMatcher(ctx, query, library.BookScopeAll, "")
						if matcherErr != nil {
							result.Err = matcherErr
							result.BookLabels = nil
						} else if labels, labelErr := matcher.Labels(ctx, result.Books); labelErr != nil {
							result.Err = labelErr
							result.BookLabels = nil
						} else {
							result.BookLabels = labels
						}
					}
				}
			}
		} else {
			result = SearchLibrary(ctx, source, mode, query, order)
			if result.Err == nil && ctx.Err() == nil && (mode == LibrarySearchAll || mode == LibrarySearchTitles) {
				scope := library.BookScopeAll
				if mode == LibrarySearchTitles {
					scope = library.BookScopeTitle
				}
				matcher, matcherErr := library.NewBookLabelMatcher(ctx, query, scope, "")
				if matcherErr != nil {
					result.Err = matcherErr
					result.BookLabels = nil
				} else if labels, labelErr := matcher.Labels(ctx, result.Books); labelErr != nil {
					result.Err = labelErr
					result.BookLabels = nil
				} else {
					result.BookLabels = labels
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
			s.Results = result
			s.Pending = false
			s.Timer = nil
			s.Cancel = nil
			cancel()
			if keep.Key != "" {
				found := -1
				for index, entry := range result.Books {
					if entry.ID == keep {
						found = index
						break
					}
				}
				if found >= 0 {
					s.Selection = ui.OpenList{Selected: found}
				} else {
					s.Selection = ui.OpenList{}
				}
			}
		})
	}
	if delay > 0 {
		s.Timer = time.AfterFunc(delay, run)
	} else {
		go run()
	}
}

func (s *LibrarySearchPresenter) CancelSearch() {
	s.StopResultScroll()
	if s.Timer != nil {
		s.Timer.Stop()
		s.Timer = nil
	}
	if s.Cancel != nil {
		s.Cancel()
		s.Cancel = nil
	}
	s.Pending = false
}

func (s *LibrarySearchPresenter) ClearResults() {
	s.CancelSearch()
	s.Results = LibrarySearchResult{}
	s.OpenErr = nil
	s.Selection = ui.OpenList{}
	s.Pending = false
}

func (s *LibrarySearchPresenter) Move(step int) {
	count := s.ResultCount()
	selected := max(0, min(s.Selection.Selected+step, count-1))
	if selected == s.Selection.Selected {
		return
	}
	s.Selection.Selected = selected
	s.StopResultScroll()
}

func (s *LibrarySearchPresenter) BookMode() bool {
	return s.Group != nil || s.Mode == LibrarySearchAll || s.Mode == LibrarySearchTitles
}

func (s *LibrarySearchPresenter) ResultCount() int {
	if s.Loading != nil || s.IndexErr != nil || s.Pending || s.Results.Err != nil {
		return 0
	}
	if s.BookMode() {
		return len(s.Results.Books)
	}
	return len(s.Results.Names)
}

func (s *LibrarySearchPresenter) SelectedBook() (library.Entry, bool) {
	if s.Loading != nil || s.IndexErr != nil || s.Pending || s.Results.Err != nil || !s.BookMode() {
		return library.Entry{}, false
	}
	if s.Selection.Selected < 0 || s.Selection.Selected >= len(s.Results.Books) {
		return library.Entry{}, false
	}
	return s.Results.Books[s.Selection.Selected], true
}

func (s *LibrarySearchPresenter) EnterGroup(name string, scope library.BookScope, enqueue func(func())) {
	if s == nil || s.Source == nil {
		return
	}
	if s.openChild(name, scope, enqueue) {
		return
	}
	parentOpenErr := error(nil)
	if s.BookMode() {
		parentOpenErr = s.OpenErr
	}
	group := &LibraryGroupPresenter{
		Name:                 name,
		Scope:                scope,
		ParentGroup:          s.Group,
		ParentOpenErr:        parentOpenErr,
		ParentMode:           s.Mode,
		ParentQuery:          s.Query,
		ParentResults:        s.Results,
		ParentSelection:      s.Selection,
		ParentOrder:          s.Order,
		ParentResultsFocused: s.ResultsFocused,
	}
	s.CancelSearch()
	s.Group = group
	s.Mode = LibrarySearchAll
	s.Query = ""
	s.OpenErr = nil
	s.ResultsFocused = false
	s.Selection = ui.OpenList{}
	s.RequestSearch(0, library.EntryID{}, enqueue)
}

func (s *LibrarySearchPresenter) OpenGroup(enqueue func(func())) {
	if s == nil || s.Group != nil || s.Loading != nil || s.IndexErr != nil || s.Pending || s.Results.Err != nil ||
		(s.Mode != LibrarySearchAuthors && s.Mode != LibrarySearchSeries) {
		return
	}
	index := s.Selection.Selected
	if index < 0 || index >= len(s.Results.Names) {
		return
	}
	name := s.Results.Names[index]
	if s.Source == nil {
		return
	}
	scope := library.BookScopeAuthor
	if s.Mode == LibrarySearchSeries {
		scope = library.BookScopeSeries
	}
	s.EnterGroup(name, scope, enqueue)
}

func (s *LibrarySearchPresenter) CloseGroup() bool {
	if s == nil || s.Group == nil {
		return false
	}
	if s.parent != nil {
		s.catalog.navigation.PopGroup(s.parent)
		return true
	}
	group := s.Group
	s.CancelSearch()
	s.Group = group.ParentGroup
	s.Mode = group.ParentMode
	s.Query = group.ParentQuery
	s.Results = group.ParentResults
	s.Selection = group.ParentSelection
	s.OpenErr = group.ParentOpenErr
	s.Order = group.ParentOrder
	s.ResultsFocused = group.ParentResultsFocused
	return true
}

func LibraryResultLabel(entry library.Entry) string {
	if strings.TrimSpace(entry.Metadata.Title) == "" {
		entry.Metadata.Title = entry.Filename()
	}
	return bookdialog.DisplayOpenText(entry.SearchText())
}
