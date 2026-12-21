package tui

import (
	"slices"
	"testing"

	"github.com/jroimartin/gocui"
)

func TestTC01_TextSelectionCaretGeometry(t *testing.T) {
	const padded = "  e\u0301界z  "
	for _, tc := range []struct {
		text  string
		width int
		want  []selectionStop
	}{
		{padded, 9, []selectionStop{{2, 2}, {5, 4}, {8, 6}, {9, 7}}},
		{padded, 5, []selectionStop{{2, 2}, {5, 4}}},
		{padded, 3, nil},
		{"    ", 3, nil},
		{" \u00a0\u3000 ", 8, nil},
		{"a b", 3, []selectionStop{{0, 0}, {1, 1}, {2, 2}, {3, 3}}},
		{"a\u00a0b", 3, []selectionStop{{0, 0}, {1, 1}, {3, 2}, {4, 3}}},
		{" \u0301a", 3, []selectionStop{{0, 0}, {3, 2}, {4, 3}}},
	} {
		if got := selectionStops(tc.text, tc.width); !slices.Equal(got, tc.want) {
			t.Errorf("selectable stops for %q at width %d = %v, want %v", tc.text, tc.width, got, tc.want)
		}
	}
}

func TestTC02_TextSelectionEditorMovement(t *testing.T) {
	s := textSelection{rows: []selectionRow{
		{line: 8, page: 1, stops: selectionStops("abcd", 10)},
		{line: 10, page: 1, stops: selectionStops("x", 10)},
		{line: 12, page: 2, stops: selectionStops("uvwxyz", 10)},
	}}
	const (
		left  = gocui.KeyArrowLeft
		right = gocui.KeyArrowRight
		up    = gocui.KeyArrowUp
		down  = gocui.KeyArrowDown
	)
	for _, step := range []struct {
		key     gocui.Key
		shift   bool
		caret   selectionPoint
		spans   [3][2]int
		comment string
	}{
		{left, false, selectionPoint{0, 0}, [3][2]int{}, "clamp at first stop"},
		{right, false, selectionPoint{0, 1}, [3][2]int{}, "position caret"},
		{right, false, selectionPoint{0, 2}, [3][2]int{}, "set desired column"},
		{down, true, selectionPoint{1, 1}, [3][2]int{{2, 4}, {0, 1}}, "extend onto short row"},
		{down, true, selectionPoint{2, 2}, [3][2]int{{2, 4}, {0, 1}, {0, 2}}, "retain desired column into right page"},
		{up, true, selectionPoint{1, 1}, [3][2]int{{2, 4}, {0, 1}}, "shrink across page boundary"},
		{up, true, selectionPoint{0, 2}, [3][2]int{}, "return to anchor"},
		{left, true, selectionPoint{0, 1}, [3][2]int{{1, 2}}, "extend backward past anchor"},
		{right, false, selectionPoint{0, 2}, [3][2]int{}, "collapse to right boundary"},
		{right, false, selectionPoint{0, 3}, [3][2]int{}, "move along row"},
		{right, false, selectionPoint{0, 4}, [3][2]int{}, "reach row end"},
		{right, true, selectionPoint{1, 0}, [3][2]int{}, "wrap to next selectable row"},
		{right, true, selectionPoint{1, 1}, [3][2]int{{0, 0}, {0, 1}}, "select after wrap"},
		{right, true, selectionPoint{2, 0}, [3][2]int{{0, 0}, {0, 1}}, "wrap into right page"},
		{left, false, selectionPoint{0, 4}, [3][2]int{}, "collapse to left boundary"},
		{down, true, selectionPoint{1, 1}, [3][2]int{{0, 0}, {0, 1}}, "select from row end"},
		{down, false, selectionPoint{2, 4}, [3][2]int{}, "move vertically and clear selection"},
		{right, false, selectionPoint{2, 5}, [3][2]int{}, "move in final row"},
		{right, false, selectionPoint{2, 6}, [3][2]int{}, "reach final stop"},
		{right, true, selectionPoint{2, 6}, [3][2]int{}, "clamp at final stop"},
	} {
		s.move(step.key, step.shift)
		if s.caret != step.caret {
			t.Fatalf("%s: caret = %+v, want %+v", step.comment, s.caret, step.caret)
		}
		var spans [3][2]int
		for i, row := range s.rows {
			start, end := s.span(row.line)
			if start != end {
				spans[i] = [2]int{start, end}
			}
		}
		if spans != step.spans {
			t.Fatalf("%s: selected spans = %v, want %v", step.comment, spans, step.spans)
		}
		if start, end := s.span(9); start != end {
			t.Fatalf("%s: interval %d:%d selected on a skipped row", step.comment, start, end)
		}
	}
}
