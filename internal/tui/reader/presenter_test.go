package reader_test

import (
	"testing"

	"ader/internal/book"
	"ader/internal/history"
	"ader/internal/tui/reader"
)

func TestOpeningRestoresPositionBeforeFirstLayout(t *testing.T) {
	var presenter reader.ReaderPresenter
	position := history.Position{Offset: 12, Row: 2}

	presenter.SetBook(&book.Book{Title: "The Wind"}, position)

	if state := presenter.Reading(); !state.Loaded || state.Position != position || state.CurrentPage != 0 {
		t.Fatalf("reading state after opening = %+v, want the restored position and no pagination yet", state)
	}
}
