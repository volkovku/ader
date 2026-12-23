package reader

import (
	"sort"
	"strings"

	"ader/internal/tui/ui"

	"github.com/rivo/uniseg"
)

type TextSelection struct {
	Rows          []SelectionRow
	Caret, Anchor SelectionPoint
	GoalColumn    int
	Width, Height int
	Page          int
}

type SelectionRow struct {
	Line, Page, Y int
	Stops         []SelectionStop
}

type SelectionStop struct {
	Offset, Column int
}

type SelectionPoint struct {
	Row, Stop int
}

var ReadingPageViews = [...]string{"left", "right"}

func SelectionStops(text string, width int) []SelectionStop {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	// Use the last non-space byte only to identify trailing padding clusters,
	// not to truncate a cluster that ends with a space.
	contentEnd := len(strings.TrimRight(text, " "))
	column := 0
	var stops []SelectionStop
	clusters := uniseg.NewGraphemes(text)
	for clusters.Next() {
		start, end := clusters.Positions()
		if start >= contentEnd {
			break
		}
		cluster := text[start:end]
		if len(stops) == 0 && cluster == " " {
			column++
			continue
		}
		next := column + ui.PaneTextWidth(cluster)
		if next > width {
			break
		}
		if len(stops) == 0 {
			stops = append(stops, SelectionStop{start, column})
		}
		stops = append(stops, SelectionStop{end, next})
		column = next
	}
	return stops
}

func (s *TextSelection) Bounds() (first, last SelectionPoint) {
	first, last = s.Anchor, s.Caret
	if last.Row < first.Row || (last.Row == first.Row && last.Stop < first.Stop) {
		return last, first
	}
	return first, last
}

func (s *TextSelection) Move(key SelectionAction, extend bool) {
	p := s.Caret
	switch key {
	case SelectionLeft, SelectionRight:
		if !extend && s.Anchor != p {
			first, last := s.Bounds()
			p = first
			if key == SelectionRight {
				p = last
			}
		} else if key == SelectionLeft {
			if p.Stop > 0 {
				p.Stop--
			} else if p.Row > 0 {
				p.Row--
				p.Stop = len(s.Rows[p.Row].Stops) - 1
			}
		} else if p.Stop+1 < len(s.Rows[p.Row].Stops) {
			p.Stop++
		} else if p.Row+1 < len(s.Rows) {
			p = SelectionPoint{Row: p.Row + 1}
		}
		s.GoalColumn = s.Rows[p.Row].Stops[p.Stop].Column
	case SelectionUp, SelectionDown:
		target := p.Row + 1
		if key == SelectionUp {
			target = p.Row - 1
		}
		if target >= 0 && target < len(s.Rows) {
			stops := s.Rows[target].Stops
			stop := sort.Search(len(stops), func(i int) bool { return stops[i].Column > s.GoalColumn }) - 1
			p = SelectionPoint{Row: target, Stop: max(0, stop)}
		}
	}
	s.Caret = p
	if !extend {
		s.Anchor = p
	}
}

func (s *TextSelection) Span(line int) (start, end int) {
	if s.Caret == s.Anchor {
		return 0, 0
	}
	first, last := s.Bounds()
	if line < s.Rows[first.Row].Line || line > s.Rows[last.Row].Line {
		return 0, 0
	}
	i := first.Row + sort.Search(last.Row-first.Row+1, func(i int) bool {
		return s.Rows[first.Row+i].Line >= line
	})
	row := s.Rows[i]
	if row.Line != line {
		return 0, 0
	}
	from, to := 0, len(row.Stops)-1
	if i == first.Row {
		from = first.Stop
	}
	if i == last.Row {
		to = last.Stop
	}
	return row.Stops[from].Offset, row.Stops[to].Offset
}

func (r *ReaderPresenter) beginSelection(theme ui.Theme) {
	if r.selection != nil || !r.Loaded || r.CurrentPage < 1 {
		return
	}
	width, height := r.Width, r.Height
	pages, pageHeight, _ := r.ReadingViewport(width, height)
	s := TextSelection{Width: width, Height: height, Page: r.CurrentPage}
	for i := 0; i < pages && r.CurrentPage+i <= r.TotalPages; i++ {
		_, _, left, right, top, bottom, _ := r.PageGeometry(width, pages, i, pageHeight, theme)
		columns, rows := right-left-1, bottom-top-1
		page := r.CurrentPage + i
		first, end := r.PageStarts[page-1], r.PageStarts[page]
		for n := first; n < end && n-first < rows; n++ {
			row := r.Lines[n]
			if row.ImageBlockRows > 0 {
				n += row.ImageBlockRows - 1
				continue
			}
			if row.Separator || row.Text == "" {
				continue
			}
			text := r.ReadingRowText(row, columns)
			if stops := SelectionStops(text, columns); len(stops) > 0 {
				s.Rows = append(s.Rows, SelectionRow{Line: n, Page: i, Y: n - first, Stops: stops})
			}
		}
	}
	if len(s.Rows) == 0 {
		return
	}
	s.GoalColumn = s.Rows[0].Stops[0].Column
	r.selection = &s
}

// SelectionAction describes a visible text selection operation.
type SelectionAction uint8

const (
	StartSelection SelectionAction = iota
	EndSelection
	SelectionLeft
	SelectionRight
	SelectionUp
	SelectionDown
)

// SelectionState describes the visible text selection and its caret.
type SelectionState struct {
	Active            bool
	Page, Row, Column int
	Text              string
}

// SelectionInput applies a visible text selection action.
func (r *ReaderPresenter) SelectionInput(action SelectionAction, extend bool, theme ui.Theme) {
	switch action {
	case StartSelection:
		r.beginSelection(theme)
	case EndSelection:
		r.selection = nil
	default:
		if r.selection != nil {
			r.selection.Move(action, extend)
		}
	}
}

// Selection returns the selected text and caret location.
func (r *ReaderPresenter) Selection(theme ui.Theme) SelectionState {
	s := r.selection
	if s == nil {
		return SelectionState{}
	}
	caretRow := s.Rows[s.Caret.Row]
	state := SelectionState{
		Active: true, Page: r.CurrentPage + caretRow.Page, Row: caretRow.Y,
		Column: caretRow.Stops[s.Caret.Stop].Column,
	}
	first, last := s.Bounds()
	var parts []string
	pages, pageHeight, _ := r.ReadingViewport(r.Width, r.Height)
	for _, row := range s.Rows[first.Row : last.Row+1] {
		start, end := s.Span(row.Line)
		if end <= start {
			continue
		}
		_, _, left, right, _, _, _ := r.PageGeometry(r.Width, pages, row.Page, pageHeight, theme)
		text := r.ReadingRowText(r.Lines[row.Line], right-left-1)
		parts = append(parts, text[start:end])
	}
	state.Text = strings.Join(parts, "\n")
	return state
}

func (r *ReaderPresenter) Selecting() bool { return r.selection != nil }

func (r *ReaderPresenter) CheckSelectionGeometry() {
	if s := r.selection; s != nil && (r.Width != s.Width || r.Height != s.Height || r.CurrentPage != s.Page) {
		r.selection = nil
	}
}

func (r *ReaderPresenter) SelectionSpan(line int) (start, end int) {
	if r.selection == nil {
		return 0, 0
	}
	return r.selection.Span(line)
}
