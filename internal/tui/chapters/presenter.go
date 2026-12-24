package chapters

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"ader/internal/book"
	"ader/internal/history"
	"ader/internal/tui/reader"
	"ader/internal/tui/ui"
)

// Entry identifies a chapter heading in the reading order.
type Entry struct {
	Title          string
	Source, Offset int
}

func ChapterEntries(source []reader.SourceLine) []Entry {
	var entries []Entry
	offset := 0
	for i, row := range source {
		if row.ChapterStart {
			var title []string
			for _, heading := range source[i:] {
				if heading.Text != "" {
					title = append(title, heading.Text)
				}
				if heading.ChapterEnd {
					break
				}
			}
			label := strings.Join(title, " ")
			if label == "" {
				label = "Untitled chapter"
			}
			entries = append(entries, Entry{Title: label, Source: i, Offset: offset})
		}
		offset += row.Span()
	}
	return entries
}

func TocChapters(source []reader.SourceLine, toc []book.TOCEntry) []Entry {
	if len(toc) == 0 {
		return ChapterEntries(source)
	}
	targets := make(map[string]Entry)
	offset := 0
	for i, row := range source {
		for _, id := range row.Targets {
			if _, found := targets[id]; !found {
				targets[id] = Entry{Source: i, Offset: offset}
			}
		}
		offset += row.Span()
	}
	var chapters []Entry
	var visit func([]book.TOCEntry)
	visit = func(entries []book.TOCEntry) {
		for _, entry := range entries {
			if target, found := targets[entry.TargetID]; found && entry.Title != "" {
				target.Title = entry.Title
				chapters = append(chapters, target)
			}
			visit(entry.Children)
		}
	}
	visit(toc)
	if len(chapters) == 0 {
		return ChapterEntries(source)
	}
	sort.SliceStable(chapters, func(i, j int) bool { return chapters[i].Offset < chapters[j].Offset })
	return chapters
}

func Page(r *reader.ReaderPresenter, entry Entry) int {
	return r.PageAtPosition(Position(r, entry))
}

func Position(r *reader.ReaderPresenter, entry Entry) history.Position {
	if r.SourceLines[entry.Source].ChapterStart {
		for i := r.FirstLineAtOffset(entry.Offset); i < len(r.Lines) && r.Lines[i].Offset == entry.Offset; i++ {
			if r.Lines[i].ChapterStart {
				return r.LinePosition(i)
			}
		}
	}
	return history.Position{Offset: entry.Offset}
}

type ChapterPresenter struct {
	Selected, Top  int
	Searching      bool
	Query, Message string
	Pattern        *regexp.Regexp
}

func (d *ChapterPresenter) Find(entries []Entry, direction int) {
	if d.Pattern == nil {
		return
	}
	for step := 1; step <= len(entries); step++ {
		i := (d.Selected + direction*step + len(entries)) % len(entries)
		if d.Pattern.MatchString(entries[i].Title) {
			d.Selected = i
			d.Message = ""
			return
		}
	}
	d.Message = "Pattern not found"
}

func Initial(entries []Entry, currentPage int, pageFor func(Entry) int) ChapterPresenter {
	next := sort.Search(len(entries), func(i int) bool { return pageFor(entries[i]) >= currentPage })
	if next == len(entries) || pageFor(entries[next]) != currentPage {
		next = max(0, next-1)
	}
	return ChapterPresenter{Selected: next}
}
func (d *ChapterPresenter) ConfirmSearch(entries []Entry) bool {
	if d == nil {
		return true
	}
	if d.Searching {
		d.Searching = false
		if d.Query != "" || d.Pattern == nil {
			pattern, err := regexp.Compile("(?i)" + d.Query)
			if err != nil {
				d.Message = "Invalid search pattern"
				return true
			}
			d.Pattern = pattern
		}
		d.Find(entries, 1)
		return true
	}
	return false
}

func (d *ChapterPresenter) Fit(count, rows int) {
	list := ui.OpenList{Selected: d.Selected, Top: d.Top}
	list.Fit(count, rows)
	d.Selected, d.Top = list.Selected, list.Top
}

func (d *ChapterPresenter) MovePage(entries []Entry, rows, direction int) {
	if d == nil || d.Searching || len(entries) == 0 {
		return
	}
	list := ui.OpenList{Selected: d.Selected, Top: d.Top}
	list.MovePage(len(entries), rows, direction)
	d.Selected, d.Top, d.Message = list.Selected, list.Top, ""
}

func (d *ChapterPresenter) Move(entries []Entry, step int) {
	if d != nil && !d.Searching && len(entries) > 0 {
		d.Selected = min(max(0, d.Selected+step), len(entries)-1)
		d.Message = ""
	}
}

func (d *ChapterPresenter) EditQuery(entries []Entry, ch rune, backspace bool) {
	if d == nil {
		return
	}
	if d.Searching {
		switch {
		case backspace:
			_, size := utf8.DecodeLastRuneInString(d.Query)
			d.Query = d.Query[:len(d.Query)-size]
		case unicode.IsPrint(ch):
			d.Query += string(ch)
		}
		return
	}
	switch ch {
	case '/':
		d.Searching, d.Query, d.Message = true, "", ""
	case 'n':
		d.Find(entries, 1)
	case 'N':
		d.Find(entries, -1)
	}
}

// ChapterAction describes an operation in the chapter modal.
type ChapterAction uint8

const (
	ShowChapters ChapterAction = iota
	DismissChapters
	PreviousChapter
	NextChapter
	PreviousChapterPage
	NextChapterPage
	SelectChapter
	EditChapterQuery
	DeleteChapterQueryCharacter
)

// ChapterState describes the chapter modal selection and search.
type ChapterState struct {
	Open, Searching          bool
	Selected, Query, Message string
}

// Chapters returns the chapter modal state.
func (d *ChapterPresenter) State(entries []Entry) ChapterState {
	if d == nil {
		return ChapterState{}
	}
	state := ChapterState{Open: true, Searching: d.Searching, Query: d.Query, Message: d.Message}
	if len(entries) > 0 {
		state.Selected = entries[d.Selected].Title
	}
	return state
}

func (d *ChapterPresenter) Enter()   {}
func (d *ChapterPresenter) Suspend() {}
func (d *ChapterPresenter) Resume()  {}

func (d *ChapterPresenter) Exit() {
	d.Searching = false
	d.Pattern = nil
}
