package reader

func (r *ReaderPresenter) selectionParagraphEdge(s *TextSelection, row, direction int) SelectionPoint {
	block := r.Lines[row].selectionBlock
	edge := row
	for i := row + direction; i >= 0 && i < len(r.Lines); i += direction {
		next := r.Lines[i].selectionBlock
		if next != 0 && next != block {
			break
		}
		edge = i
	}
	// The boundary may be followed by nonselectable rows belonging to no block.
	row, _ = s.adjacent(edge+direction, -direction)
	point := SelectionPoint{Row: row}
	if direction > 0 {
		point.Stop = len(s.row(row).Stops) - 1
	}
	return point
}

func (r *ReaderPresenter) moveSelectionParagraph(s *TextSelection, action SelectionAction, extend bool) {
	direction := 1
	if action == SelectionParagraphStart {
		direction = -1
	}
	edge := r.selectionParagraphEdge(s, s.Caret.Row, direction)
	if edge == s.Caret {
		if row, ok := s.adjacent(edge.Row, direction); ok {
			edge = r.selectionParagraphEdge(s, row, direction)
		}
	}
	s.jump(edge, extend)
}
