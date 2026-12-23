package reader

import (
	"sort"
	"strings"
	"unicode"

	"ader/internal/tts"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
	"github.com/rivo/uniseg"
)

func wordStarts(lines []SourceLine) []int {
	offset := 0
	starts := make([]int, 0)
	for _, line := range lines {
		if line.Span() == 0 {
			continue
		}
		state, position := -1, offset
		for rest := line.LogicalText(); rest != ""; {
			var segment string
			segment, rest, state = uniseg.FirstWordInString(rest, state)
			if strings.ContainsFunc(segment, func(ch rune) bool {
				return unicode.IsLetter(ch) || unicode.IsNumber(ch)
			}) {
				starts = append(starts, position)
			}
			position += len(segment)
		}
		offset += line.Span()
	}
	return starts
}

func (r *ReaderPresenter) selectionWordPoint(offset int, theme ui.Theme) (SelectionPoint, bool) {
	end := sort.Search(len(r.Lines), func(i int) bool { return r.Lines[i].Offset > offset })
	for i := end - 1; i >= 0; i-- {
		line := r.Lines[i]
		if line.Speech == nil || len(*line.Speech) == 0 {
			continue
		}
		if (*line.Speech)[len(*line.Speech)-1].Source.End <= offset {
			break
		}
		raw := line.SpeechStyles(tts.Span{Start: offset, End: offset + 1}, gocui.AttrReverse)
		if len(raw) == 0 {
			continue
		}
		row, text, _ := r.selectionRowForStop(i, 0, theme)
		if len(row.Stops) == 0 {
			break
		}
		styled := ProjectStyles(line.Text, text, raw)
		if len(styled) == 0 {
			break
		}
		start := styled[0].Start
		stop := sort.Search(len(row.Stops), func(i int) bool { return row.Stops[i].Offset > start }) - 1
		if stop >= 0 && start < row.Stops[len(row.Stops)-1].Offset {
			return SelectionPoint{Row: i, Stop: stop}, true
		}
		break
	}
	return SelectionPoint{}, false
}

func (r *ReaderPresenter) moveSelectionWord(s *TextSelection, action SelectionAction, extend bool, theme ui.Theme) {
	if s.wordStarts == nil {
		s.wordStarts = wordStarts(r.SourceLines)
	}
	direction := 1
	start := sort.SearchInts(s.wordStarts, r.Lines[s.Caret.Row].Offset)
	if action == SelectionWordLeft {
		direction = -1
		start = len(s.wordStarts) - 1
		if s.Caret.Row+1 < len(r.Lines) {
			offset := r.Lines[s.Caret.Row+1].Offset
			start = sort.Search(len(s.wordStarts), func(i int) bool { return s.wordStarts[i] > offset }) - 1
		}
	}
	for i := start; i >= 0 && i < len(s.wordStarts); i += direction {
		point, ok := r.selectionWordPoint(s.wordStarts[i], theme)
		if !ok {
			continue
		}
		if direction == -1 && point.before(s.Caret) || direction == 1 && s.Caret.before(point) {
			s.jump(point, extend)
			return
		}
	}

	if direction == -1 {
		row, _ := s.adjacent(-1, 1)
		s.jump(SelectionPoint{Row: row}, extend)
	} else {
		row, _ := s.adjacent(s.rowCount, -1)
		s.jump(SelectionPoint{Row: row, Stop: len(s.row(row).Stops) - 1}, extend)
	}
}
