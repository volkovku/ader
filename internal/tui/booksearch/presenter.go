package booksearch

import (
	"context"
	"sort"
	"strings"
	"unicode"

	"ader/internal/history"
	"ader/internal/tui/chapters"
	"ader/internal/tui/reader"
	"ader/internal/tui/ui"

	"github.com/rivo/uniseg"
)

type Action uint8

const (
	ShowSearch Action = iota
	EditSearchQuery
	DeleteSearchCharacter
	SearchDelete
	SearchLeft
	SearchRight
	SearchHome
	SearchEnd
	SubmitSearch
	NextMatch
	PreviousMatch
	NewSearch
	DismissSearch
)

// State describes an open search and its temporary preview.
type State struct {
	Open, Searching, Preview bool
	Submitted                bool
	Number, Total            int
	Query, Chapter, Excerpt  string
	Caret                    int
	Message                  string
	Page                     int
	Position                 history.Position
	Match                    history.Bookmark
}

// Result holds the confirmed query and its source index for this book.
type Result struct {
	query   string
	source  reader.SearchSource
	matches matches
}

func (result Result) Empty() bool { return result.matches.count == 0 }

type SearchPresenter struct {
	OnConfirmed             func(Result)
	reader                  *reader.ReaderPresenter
	chapters                []chapters.Entry
	label                   string
	post                    func(func())
	cancel                  context.CancelFunc
	requests                chan scan
	diagnostic              string
	state                   State
	source                  reader.SearchSource
	origin                  history.Position
	matches                 matches
	index                   int
	before, selected, after string
}

func New(r *reader.ReaderPresenter, chapters []chapters.Entry, label string, post func(func())) *SearchPresenter {
	return &SearchPresenter{reader: r, chapters: chapters, label: label, post: post, origin: r.Position}
}

func (s *SearchPresenter) Enter() {
	s.state.Open = true
	s.requests = make(chan scan, 1)
	go s.run(s.reader.SourceLines, s.requests, s.source)
}

func (s *SearchPresenter) Suspend() {}
func (s *SearchPresenter) Resume()  {}
func (s *SearchPresenter) Exit() {
	if s.cancel != nil {
		s.cancel()
	}
	if s.requests != nil {
		close(s.requests)
		s.requests = nil
	}
	s.state = State{}
	s.source = reader.SearchSource{}
	s.matches = matches{}
	s.before, s.selected, s.after = "", "", ""
}

func (s *SearchPresenter) State() State {
	state := s.state
	if state.Preview {
		state.Number, state.Total = s.index+1, s.matches.count
	}
	return state
}

// OpenResult selects a confirmed occurrence relative to the visible pages.
func (s *SearchPresenter) OpenResult(result Result, action Action) {
	if result.Empty() {
		return
	}
	s.source, s.matches = result.source, result.matches
	s.state = State{Open: s.state.Open, Preview: true, Query: result.query}
	// Match starts follow page order. Use the spread's left edge for
	// forward search and the first page beyond its right edge for reverse.
	page := s.reader.CurrentPage
	if action == PreviousMatch {
		page += s.reader.Visible
	}
	index := sort.Search(s.matches.count, func(i int) bool {
		position := s.reader.ResolveMatch(s.source, s.matches.at(i))
		return s.reader.PageAtPosition(position) >= page
	})
	if action == PreviousMatch {
		index += s.matches.count - 1
	}
	s.show(index % s.matches.count)
}

// SaveFailed keeps the current preview available for retry.
func (s *SearchPresenter) SaveFailed() {
	s.state.Message = "Could not save position · Enter Retry"
}

func (s *SearchPresenter) Preview() reader.Presentation {
	return reader.Presentation{PreviewPage: s.state.Page, Match: s.state.Match, Matches: s.matches.visible}
}

// Reflow resolves the selected start against the new page boundaries.
func (s *SearchPresenter) Reflow() {
	if s.state.Match.End > 0 {
		s.state.Position = s.reader.ResolveMatch(s.source, s.state.Match)
		s.state.Page = s.reader.PageAtPosition(s.state.Position)
	}
}

func (s *SearchPresenter) Input(action Action, ch rune) {
	if !s.state.Open || s.state.Submitted {
		return
	}
	if s.state.Preview {
		switch action {
		case NextMatch:
			s.show((s.index + 1) % s.matches.count)
		case PreviousMatch:
			s.show((s.index + s.matches.count - 1) % s.matches.count)
		case NewSearch:
			s.state = State{Open: true}
			s.before, s.selected, s.after = "", "", ""
			s.matches = matches{}
		}
		return
	}
	switch action {
	case SubmitSearch:
		s.submit()
	default:
		s.edit(action, ch)
	}
}

func (s *SearchPresenter) edit(action Action, ch rune) {
	query, caret := s.state.Query, s.state.Caret
	switch action {
	case EditSearchQuery:
		if !unicode.IsGraphic(ch) && ch != '\u200c' && ch != '\u200d' {
			return
		}
		query = query[:caret] + string(ch) + query[caret:]
		caret += len(string(ch))
	case DeleteSearchCharacter:
		left, _ := ui.GraphemeNeighbors(query, caret)
		query = query[:left] + query[caret:]
		caret = left
	case SearchDelete:
		_, right := ui.GraphemeNeighbors(query, caret)
		query = query[:caret] + query[right:]
	case SearchLeft:
		caret, _ = ui.GraphemeNeighbors(query, caret)
	case SearchRight:
		_, caret = ui.GraphemeNeighbors(query, caret)
	case SearchHome:
		caret = 0
	case SearchEnd:
		caret = len(query)
	}
	changed := query != s.state.Query
	if changed {
		// Inserting a base character can merge it with a following mark.
		clusters := uniseg.NewGraphemes(query)
		for caret > 0 && caret < len(query) && clusters.Next() {
			_, end := clusters.Positions()
			if end >= caret {
				caret = end
				break
			}
		}
	}
	s.state.Query, s.state.Caret = query, caret
	if changed {
		s.search()
	}
}

func (s *SearchPresenter) submit() {
	if s.state.Searching {
		s.state.Submitted = true
		return
	}
	s.state.Submitted = false
	if s.state.Match.End == 0 {
		s.state.Message = s.diagnostic
		if s.state.Message == "" {
			s.state.Message = "Empty query"
		}
		return
	}
	s.state.Preview = true
	s.excerpt(s.source.Text, s.state.Match)
	if s.OnConfirmed != nil {
		s.OnConfirmed(Result{query: s.state.Query, source: s.source, matches: s.matches})
	}
}

func (s *SearchPresenter) search() {
	if s.cancel != nil {
		s.cancel()
	}
	s.state = State{Open: true, Query: s.state.Query, Caret: s.state.Caret}
	s.diagnostic = ""
	s.matches = matches{}
	if strings.TrimSpace(s.state.Query) == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.state.Searching = true
	// Only the latest draft needs a scan. The worker may still be inside a
	// regexp call, so replace any pending request without waiting for it.
	select {
	case <-s.requests:
	default:
	}
	s.requests <- scan{ctx: ctx, query: s.state.Query}
}

type scan struct {
	ctx   context.Context
	query string
}

func (s *SearchPresenter) run(lines []reader.SourceLine, requests <-chan scan, source reader.SearchSource) {
	for request := range requests {
		ctx := request.ctx
		if ctx.Err() != nil {
			continue
		}
		expression, err := compile(request.query)
		var results matches
		if err == nil {
			if source.Text == "" {
				source = reader.BuildSearchSource(lines)
			}
			results = findMatches(ctx, expression, source.Text)
		}
		if ctx.Err() != nil {
			continue
		}
		s.post(func() {
			if ctx.Err() != nil {
				return
			}
			s.state.Searching = false
			switch {
			case err != nil:
				s.diagnostic = "Invalid pattern"
			case results.count == 0:
				s.diagnostic = "No matches"
			default:
				s.source, s.matches = source, results
				s.show(results.firstAt(s.reader.SourceOffset(source, s.origin)))
			}
			if s.state.Submitted {
				s.submit()
			}
		})
	}
}

func (s *SearchPresenter) show(index int) {
	s.index = index
	s.state.Message = ""
	source, match := s.source, s.matches.at(index)
	s.state.Match = match
	s.Reflow()
	s.state.Chapter = s.label
	i := sort.Search(len(s.chapters), func(i int) bool {
		return s.chapters[i].Offset > s.state.Position.Offset
	})
	if i > 0 {
		s.state.Chapter = s.chapters[i-1].Title
	}
	if s.state.Preview {
		s.excerpt(source.Text, match)
	}
}
