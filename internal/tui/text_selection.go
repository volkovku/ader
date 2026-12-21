package tui

import (
	"sort"
	"strings"

	"github.com/jroimartin/gocui"
	"github.com/rivo/uniseg"
)

type textSelection struct {
	rows          []selectionRow
	caret, anchor selectionPoint
	goalColumn    int
	width, height int
	page          int
}

type selectionRow struct {
	line, page, y int
	stops         []selectionStop
}

type selectionStop struct {
	offset, column int
}

type selectionPoint struct {
	row, stop int
}

var readingPageViews = [...]string{"left", "right"}

func selectionStops(text string, width int) []selectionStop {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	// Use the last non-space byte only to identify trailing padding clusters,
	// not to truncate a cluster that ends with a space.
	contentEnd := len(strings.TrimRight(text, " "))
	column := 0
	var stops []selectionStop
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
		next := column + paneTextWidth(cluster)
		if next > width {
			break
		}
		if len(stops) == 0 {
			stops = append(stops, selectionStop{start, column})
		}
		stops = append(stops, selectionStop{end, next})
		column = next
	}
	return stops
}

func (s *textSelection) bounds() (first, last selectionPoint) {
	first, last = s.anchor, s.caret
	if last.row < first.row || (last.row == first.row && last.stop < first.stop) {
		return last, first
	}
	return first, last
}

func (s *textSelection) move(key gocui.Key, extend bool) {
	p := s.caret
	switch key {
	case gocui.KeyArrowLeft, gocui.KeyArrowRight:
		if !extend && s.anchor != p {
			first, last := s.bounds()
			p = first
			if key == gocui.KeyArrowRight {
				p = last
			}
		} else if key == gocui.KeyArrowLeft {
			if p.stop > 0 {
				p.stop--
			} else if p.row > 0 {
				p.row--
				p.stop = len(s.rows[p.row].stops) - 1
			}
		} else if p.stop+1 < len(s.rows[p.row].stops) {
			p.stop++
		} else if p.row+1 < len(s.rows) {
			p = selectionPoint{row: p.row + 1}
		}
		s.goalColumn = s.rows[p.row].stops[p.stop].column
	case gocui.KeyArrowUp, gocui.KeyArrowDown:
		target := p.row + 1
		if key == gocui.KeyArrowUp {
			target = p.row - 1
		}
		if target >= 0 && target < len(s.rows) {
			stops := s.rows[target].stops
			stop := sort.Search(len(stops), func(i int) bool { return stops[i].column > s.goalColumn }) - 1
			p = selectionPoint{row: target, stop: max(0, stop)}
		}
	}
	s.caret = p
	if !extend {
		s.anchor = p
	}
}

func (s *textSelection) span(line int) (start, end int) {
	if s.caret == s.anchor {
		return 0, 0
	}
	first, last := s.bounds()
	if line < s.rows[first.row].line || line > s.rows[last.row].line {
		return 0, 0
	}
	i := first.row + sort.Search(last.row-first.row+1, func(i int) bool {
		return s.rows[first.row+i].line >= line
	})
	row := s.rows[i]
	if row.line != line {
		return 0, 0
	}
	from, to := 0, len(row.stops)-1
	if i == first.row {
		from = first.stop
	}
	if i == last.row {
		to = last.stop
	}
	return row.stops[from].offset, row.stops[to].offset
}

func (r *reader) startTextSelection(g *gocui.Gui, _ *gocui.View) error {
	if r.selection != nil || !r.loaded || r.currentPage < 1 {
		return nil
	}
	width, height := g.Size()
	pages, _, _ := r.readingViewport(width, height)
	if pages == 0 {
		return nil
	}
	// A layout toggle may have been handled earlier in the same event batch.
	if pages != r.visible {
		if err := r.layout(g); err != nil {
			return err
		}
	}
	s := textSelection{width: width, height: height, page: r.currentPage}
	for i := 0; i < pages && r.currentPage+i <= r.totalPages; i++ {
		v, err := g.View(readingPageViews[i])
		if err != nil {
			return err
		}
		columns, rows := v.Size()
		page := r.currentPage + i
		first, end := r.pageStarts[page-1], r.pageStarts[page]
		for n := first; n < end && n-first < rows; n++ {
			row := r.lines[n]
			if row.imageBlockRows > 0 {
				n += row.imageBlockRows - 1
				continue
			}
			if row.separator || row.text == "" {
				continue
			}
			text, _ := r.formattedPageLine(row, columns)
			if stops := selectionStops(text, columns); len(stops) > 0 {
				s.rows = append(s.rows, selectionRow{line: n, page: i, y: n - first, stops: stops})
			}
		}
	}
	if len(s.rows) == 0 {
		return nil
	}
	s.goalColumn = s.rows[0].stops[0].column
	r.selection = &s
	// Focus now so a Shift-arrow queued in the same event batch reaches the page.
	return r.drawTextCaret(g)
}

func (r *reader) stopTextSelection(g *gocui.Gui, _ *gocui.View) error {
	if r.selection == nil {
		return nil
	}
	r.selection = nil
	g.Cursor = false
	_, err := g.SetCurrentView("status")
	return err
}

func (r *reader) drawTextCaret(g *gocui.Gui) error {
	s := r.selection
	if s == nil {
		return nil
	}
	row := s.rows[s.caret.row]
	v, err := g.SetCurrentView(readingPageViews[row.page])
	if err != nil {
		return err
	}
	width, _ := v.Size()
	x := row.stops[s.caret.stop].column
	if x == width {
		x = row.stops[s.caret.stop-1].column
	}
	g.Cursor = true
	return v.SetCursor(x, row.y)
}

func (r *reader) bindTextSelection(g *gocui.Gui) error {
	if err := g.SetKeybinding("", 'v', gocui.ModNone, r.withoutNarrationModal(r.readerKey('v', r.startTextSelection))); err != nil {
		return err
	}
	for _, name := range readingPageViews {
		if err := g.SetKeybinding(name, gocui.KeyEsc, gocui.ModNone, r.stopTextSelection); err != nil {
			return err
		}
		for _, key := range [...]gocui.Key{gocui.KeyArrowUp, gocui.KeyArrowDown, gocui.KeyArrowLeft, gocui.KeyArrowRight} {
			if err := g.SetKeybinding(name, key, gocui.ModShift, r.textSelectionMove(key, true)); err != nil {
				return err
			}
			if key == gocui.KeyArrowUp || key == gocui.KeyArrowDown {
				if err := g.SetKeybinding(name, key, gocui.ModNone, r.textSelectionMove(key, false)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (r *reader) textSelectionMove(key gocui.Key, extend bool) func(*gocui.Gui, *gocui.View) error {
	return func(*gocui.Gui, *gocui.View) error {
		if s := r.selection; s != nil {
			s.move(key, extend)
		}
		return nil
	}
}

func (r *reader) withoutTextSelection(handler func(*gocui.Gui, *gocui.View) error) func(*gocui.Gui, *gocui.View) error {
	return func(g *gocui.Gui, v *gocui.View) error {
		if r.selection != nil {
			return nil
		}
		return handler(g, v)
	}
}
