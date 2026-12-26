package reader

import (
	"sort"
	"strings"

	"ader/internal/history"
	"ader/internal/tui/ui"

	"github.com/rivo/uniseg"
)

type TextSelection struct {
	Rows          []SelectionRow
	Caret, Anchor SelectionPoint
	GoalColumn    int
	Width, Height int
	Page          int
	wordStarts    []int
	diagnostic    string
	shiftLocked   bool
	rowCount      int
	rowAt         func(int) SelectionRow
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

func (p SelectionPoint) before(other SelectionPoint) bool {
	return p.Row < other.Row || p.Row == other.Row && p.Stop < other.Stop
}

func (s *TextSelection) jump(point SelectionPoint, extend bool) {
	s.Caret = point
	s.GoalColumn = s.row(point.Row).Stops[point.Stop].Column
	if !extend {
		s.Anchor = point
	}
}

var ReadingPageViews = [...]string{"left", "right"}

func SelectionStops(text string, width int) []SelectionStop {
	return (Line{}).selectionStops(text, width)
}

func (l Line) selectionStops(text string, width int) []SelectionStop {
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
		next := column + l.displayWidth(cluster)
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

// Keep justification spaces attached to their source space so that moving a
// page between panes cannot shift the caret to a different grapheme.
func justifiedSelectionStops(source, text string, stops []SelectionStop) []SelectionStop {
	if len(stops) < 2 {
		return stops
	}
	remaining := strings.TrimLeft(source, " ")
	projected := stops[:1]
	previous := stops[0].Offset
	for _, stop := range stops[1:] {
		cluster := text[previous:stop.Offset]
		previous = stop.Offset
		if strings.HasPrefix(remaining, cluster) {
			remaining = remaining[len(cluster):]
			projected = append(projected, stop)
		} else if cluster == " " {
			projected[len(projected)-1] = stop
		}
	}
	return projected
}

func (s *TextSelection) Bounds() (first, last SelectionPoint) {
	first, last = s.Anchor, s.Caret
	if last.before(first) {
		return last, first
	}
	return first, last
}

func (s *TextSelection) row(index int) SelectionRow {
	if s.rowAt != nil {
		return s.rowAt(index)
	}
	return s.Rows[index]
}

func (s *TextSelection) adjacent(index, direction int) (int, bool) {
	count := s.rowCount
	if s.rowAt == nil {
		count = len(s.Rows)
	}
	for i := index + direction; i >= 0 && i < count; i += direction {
		if len(s.row(i).Stops) != 0 {
			return i, true
		}
	}
	return index, false
}

func (s *TextSelection) collapse(key SelectionAction, extend bool) (SelectionPoint, bool) {
	if extend || s.Anchor == s.Caret || key != SelectionLeft && key != SelectionRight {
		return SelectionPoint{}, false
	}
	first, last := s.Bounds()
	if key == SelectionLeft {
		return first, true
	}
	return last, true
}

func (s *TextSelection) Move(key SelectionAction, extend bool) {
	p := s.Caret
	switch key {
	case SelectionLeft, SelectionRight:
		if edge, ok := s.collapse(key, extend); ok {
			p = edge
		} else if key == SelectionLeft {
			if p.Stop > 0 {
				p.Stop--
			} else if row, ok := s.adjacent(p.Row, -1); ok {
				p = SelectionPoint{Row: row, Stop: len(s.row(row).Stops) - 1}
			}
		} else if p.Stop+1 < len(s.row(p.Row).Stops) {
			p.Stop++
		} else if row, ok := s.adjacent(p.Row, 1); ok {
			p = SelectionPoint{Row: row}
		}
		s.GoalColumn = s.row(p.Row).Stops[p.Stop].Column
	case SelectionUp, SelectionDown:
		direction := 1
		if key == SelectionUp {
			direction = -1
		}
		if row, ok := s.adjacent(p.Row, direction); ok {
			stops := s.row(row).Stops
			stop := sort.Search(len(stops), func(i int) bool { return stops[i].Column > s.GoalColumn }) - 1
			p = SelectionPoint{Row: row, Stop: max(0, stop)}
		}
	case SelectionLineStart:
		p.Stop = 0
		s.jump(p, extend)
		return
	case SelectionLineEnd:
		p.Stop = len(s.row(p.Row).Stops) - 1
		s.jump(p, extend)
		return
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
	i := sort.Search(len(s.Rows), func(i int) bool { return s.Rows[i].Line >= line })
	if i < first.Row || i > last.Row || s.Rows[i].Line != line {
		return 0, 0
	}
	return selectionRowSpan(i, s.Rows[i].Stops, first, last)
}

func selectionRowSpan(index int, stops []SelectionStop, first, last SelectionPoint) (start, end int) {
	if len(stops) == 0 {
		return 0, 0
	}
	from, to := 0, len(stops)-1
	if index == first.Row {
		from = min(first.Stop, to)
	}
	if index == last.Row {
		to = min(last.Stop, to)
	}
	return stops[from].Offset, stops[to].Offset
}

// selectionViewport returns the start of the viewport reached by turning
// toward a page in the current layout. A visible page keeps its viewport.
func (r *ReaderPresenter) selectionViewport(page int) int {
	current, visible := r.CurrentPage, max(1, r.Visible)
	if page < current {
		return max(1, current-(current-page+visible-1)/visible*visible)
	}
	return current + (page-current)/visible*visible
}

func (r *ReaderPresenter) selectionPage(line int) int {
	return sort.Search(len(r.PageStarts), func(i int) bool { return r.PageStarts[i] > line })
}

func (r *ReaderPresenter) selectionRow(line int, theme ui.Theme) (SelectionRow, string) {
	page := r.selectionPage(line)
	return r.selectionRowInViewport(line, page, r.selectionViewport(page), theme)
}

func (r *ReaderPresenter) selectionRowForStop(line, stop int, theme ui.Theme) (SelectionRow, string, int) {
	page := r.selectionPage(line)
	viewport := r.selectionViewport(page)
	row, text := r.selectionRowInViewport(line, page, viewport, theme)
	if stop >= len(row.Stops) && r.Visible == 2 && r.Width%2 != 0 && viewport == page && page > 1 {
		// In an odd-width spread the right pane can render a grapheme that
		// would be clipped on the left. Keep the saved stop in that case.
		otherRow, otherText := r.selectionRowInViewport(line, page, page-1, theme)
		if len(otherRow.Stops) > len(row.Stops) {
			return otherRow, otherText, page - 1
		}
	}
	return row, text, viewport
}

func (r *ReaderPresenter) selectionRowInViewport(line, page, viewport int, theme ui.Theme) (SelectionRow, string) {
	source := r.Lines[line]
	if source.ImageBlockRows > 0 || source.Separator || source.Text == "" {
		return SelectionRow{}, ""
	}
	y := line - r.PageStarts[page-1]
	pages, pageHeight, _ := r.ReadingViewport(r.Width, r.Height)
	_, _, left, right, top, bottom, _ := r.PageGeometry(r.Width, pages, page-viewport, pageHeight, theme)
	if y >= bottom-top-1 {
		return SelectionRow{}, ""
	}
	width := right - left - 1
	text := r.ReadingRowText(source, width)
	stops := source.selectionStops(text, width)
	if source.Paragraph && source.Continues && !source.Subheading &&
		source.TitleRole == OrdinaryText && !source.Chapter && r.ParagraphStyle.Alignment == ui.AlignJustify {
		stops = justifiedSelectionStops(source.Text, text, stops)
	}
	return SelectionRow{Line: line, Page: page, Y: y, Stops: stops}, text
}

func (r *ReaderPresenter) beginSelection(theme ui.Theme) {
	if r.selection != nil || !r.Loaded || r.CurrentPage < 1 || r.Visible < 1 {
		return
	}
	first := r.PageStarts[r.CurrentPage-1]
	end := r.PageStarts[min(r.TotalPages, r.CurrentPage+r.Visible-1)]
	for line := first; line < end; line++ {
		row, _ := r.selectionRow(line, theme)
		if len(row.Stops) == 0 {
			continue
		}
		p := SelectionPoint{Row: line}
		r.selection = &TextSelection{
			Caret: p, Anchor: p, GoalColumn: row.Stops[0].Column,
			Width: r.Width, Height: r.Height, Page: r.CurrentPage, rowCount: len(r.Lines),
			rowAt: func(line int) SelectionRow {
				row, _, _ := r.selectionRowForStop(line, 0, theme)
				return row
			},
		}
		return
	}
}

// SelectionAction describes a text selection operation.
type SelectionAction uint8

const (
	StartSelection SelectionAction = iota
	EndSelection
	SelectionLeft
	SelectionRight
	SelectionUp
	SelectionDown
	SelectionWordLeft
	SelectionWordRight
	SelectionParagraphStart
	SelectionParagraphEnd
	SelectionLineStart
	SelectionLineEnd
	ToggleSelectionShift
)

// SelectionState describes the selected text and the caret on the current viewport.
type SelectionState struct {
	Active            bool
	Page, Row, Column int
	Text              string
}

// SelectionInput applies a text selection action and reports whether the range changed.
func (r *ReaderPresenter) SelectionInput(action SelectionAction, extend bool, theme ui.Theme) bool {
	return r.selectionInput(action, extend, theme, nil)
}

func (r *ReaderPresenter) selectionInput(action SelectionAction, extend bool, theme ui.Theme, saved *history.Bookmark) bool {
	switch action {
	case StartSelection:
		previous := r.selection
		r.beginSelection(theme)
		return r.selection != previous
	case ToggleSelectionShift:
		if r.selection != nil {
			r.selection.shiftLocked = !r.selection.shiftLocked
		}
		return false
	case EndSelection:
		wasSelecting := r.selection != nil
		r.selection = nil
		return wasSelecting
	default:
		if r.selection == nil {
			return false
		}
		next := *r.selection
		extend = extend || next.shiftLocked
		point, collapsing := next.collapse(action, extend)
		if collapsing {
			if saved != nil {
				point = r.bookmarkEnd(*saved, point, theme)
			}
			next.Anchor, next.Caret = point, point
		} else {
			switch action {
			case SelectionWordLeft, SelectionWordRight:
				r.moveSelectionWord(&next, action, extend, theme)
			case SelectionParagraphStart, SelectionParagraphEnd:
				r.moveSelectionParagraph(&next, action, extend)
			default:
				next.Move(action, extend)
			}
		}
		row, _, page := r.selectionRowForStop(next.Caret.Row, next.Caret.Stop, theme)
		if next.Caret.Stop >= len(row.Stops) {
			return false
		}
		if collapsing {
			next.GoalColumn = row.Stops[next.Caret.Stop].Column
		}
		if page != r.CurrentPage {
			position := r.PagePosition(page)
			if err := r.setReadingPage(page, position); err != nil {
				if saved == nil {
					return false
				}
				// The bookmark is already durable. Keep its endpoint visible even
				// when the separate reading-position write fails.
				r.showPage(page, position)
			}
		}
		next.Page = r.CurrentPage
		changed := r.selection.Anchor != next.Anchor || r.selection.Caret != next.Caret
		*r.selection = next
		return changed
	}
}

func (r *ReaderPresenter) selectionCaret() SelectionState {
	s := r.selection
	if s == nil {
		return SelectionState{}
	}
	row, _ := r.selectionRow(s.Caret.Row, r.PageTheme)
	if s.Caret.Stop >= len(row.Stops) {
		return SelectionState{}
	}
	stop := row.Stops[s.Caret.Stop]
	return SelectionState{Active: true, Page: row.Page, Row: row.Y, Column: stop.Column}
}

// Selection returns the selected text and caret location.
func (r *ReaderPresenter) Selection(theme ui.Theme) SelectionState {
	state := r.selectionCaret()
	s := r.selection
	if s == nil || s.Caret == s.Anchor {
		return state
	}
	first, last := s.Bounds()
	var text strings.Builder
	for line := first.Row; line <= last.Row; line++ {
		stop := 0
		if line == first.Row {
			stop = first.Stop
		}
		if line == last.Row {
			stop = last.Stop
		}
		row, rendered, _ := r.selectionRowForStop(line, stop, theme)
		start, end := selectionRowSpan(line, row.Stops, first, last)
		if end <= start {
			continue
		}
		if text.Len() != 0 {
			text.WriteByte('\n')
		}
		text.WriteString(rendered[start:end])
	}
	state.Text = text.String()
	return state
}

func (r *ReaderPresenter) Selecting() bool { return r.selection != nil }

func (r *ReaderPresenter) CheckSelectionGeometry() {
	if s := r.selection; s != nil && (r.Width != s.Width || r.Height != s.Height || r.CurrentPage != s.Page) {
		r.selection = nil
	}
}

func (r *ReaderPresenter) SelectionSpan(line int) (start, end int) {
	s := r.selection
	if s == nil || s.Caret == s.Anchor {
		return 0, 0
	}
	first, last := s.Bounds()
	if line < first.Row || line > last.Row {
		return 0, 0
	}
	row, _ := r.selectionRow(line, r.PageTheme)
	return selectionRowSpan(line, row.Stops, first, last)
}
