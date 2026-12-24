package reader_test

import (
	"errors"
	"slices"
	"testing"

	"ader/internal/book"
	"ader/internal/history"
	"ader/internal/tui/reader"
	"ader/internal/tui/ui"
)

func TestSelectionCrossesPagesAndSelectionTurnsAreAtomic(t *testing.T) {
	theme := ui.Theme{}
	reject := false
	var saved []history.Position
	r := reader.ReaderPresenter{
		Loaded: true, Width: 24, Height: 5,
		SourceLines: []reader.SourceLine{{Text: "abcd"}, {Text: "x"}, {Text: " "}, {Text: " "}, {Text: "wxyz"}},
		SavePosition: func(p history.Position, _ float64) error {
			if reject {
				return errors.New("save unavailable")
			}
			saved = append(saved, p)
			return nil
		},
	}
	r.Reflow(theme)
	step := func(action reader.SelectionAction, shift bool, page, column int, text string) {
		t.Helper()
		r.SelectionInput(action, shift, theme)
		r.Reflow(theme)
		want := reader.SelectionState{Active: true, Page: page, Column: column, Text: text}
		if got := r.Selection(theme); got != want || r.Reading().CurrentPage != page {
			t.Fatalf("movement %d (Shift %t) gave %+v on page %d, want %+v", action, shift, got, r.Reading().CurrentPage, want)
		}
	}
	step(reader.StartSelection, false, 1, 0, "")
	step(reader.SelectionLeft, false, 1, 0, "")
	step(reader.SelectionRight, false, 1, 1, "")
	step(reader.SelectionRight, true, 1, 2, "b")
	original := r.Reading()
	reject = true
	step(reader.SelectionDown, true, 1, 2, "b")
	if r.Reading() != original || len(saved) != 0 {
		t.Fatalf("failed save changed the reading state or journal: %+v, %v", r.Reading(), saved)
	}
	reject = false
	step(reader.SelectionDown, true, 2, 1, "bcd\nx")
	step(reader.SelectionDown, true, 5, 2, "bcd\nx\nwx")
	step(reader.SelectionRight, true, 5, 3, "bcd\nx\nwxy")
	step(reader.SelectionRight, true, 5, 4, "bcd\nx\nwxyz")
	step(reader.SelectionRight, true, 5, 4, "bcd\nx\nwxyz")
	step(reader.SelectionUp, true, 2, 1, "bcd\nx")
	step(reader.SelectionUp, true, 1, 4, "bcd")
	step(reader.SelectionUp, true, 1, 4, "bcd")
	step(reader.SelectionDown, true, 2, 1, "bcd\nx")
	step(reader.SelectionLeft, false, 1, 1, "")
	if want := []history.Position{{Offset: 5}, {Offset: 11}, {Offset: 5}, {}, {Offset: 5}, {}}; !slices.Equal(saved, want) {
		t.Fatalf("saved positions = %+v, want %+v", saved, want)
	}
	if err := r.SetReadingPage(3, r.PagePosition(3)); err != nil {
		t.Fatal(err)
	}
	r.Reflow(theme)
	r.SelectionInput(reader.StartSelection, false, theme)
	if r.Selection(theme).Active {
		t.Fatal("entered selection on an empty page")
	}
}

func TestSelectionAnchorSurvivesAChangeOfPaneInAnOddWidthSpread(t *testing.T) {
	theme := ui.Theme{Paragraph: ui.ParagraphStyle{Alignment: ui.AlignJustify}}
	r := reader.ReaderPresenter{
		Loaded: true, Spread: true, Width: 25, Height: 5,
		SourceLines: []reader.SourceLine{{Text: "opening"}, {Text: "go on after", Paragraph: true}},
		Position:    history.Position{Offset: 8},
	}
	r.Reflow(theme)
	r.SelectionInput(reader.StartSelection, false, theme)
	for i := 0; i < 3; i++ {
		r.SelectionInput(reader.SelectionRight, false, theme)
	}
	if got := r.Selection(theme); got.Page != 2 || got.Column != 8 {
		t.Fatalf("caret before the word on the left pane = %+v, want page 2 column 8", got)
	}
	r.SelectionInput(reader.SelectionUp, true, theme)
	if got := r.Reading().CurrentPage; got != 1 {
		t.Fatalf("turn moved to page %d, want the clamped first spread", got)
	}
	r.SelectionInput(reader.SelectionRight, false, theme)
	if got := r.Selection(theme); got.Page != 2 || got.Column != 9 || got.Text != "" {
		t.Fatalf("selection collapsed to %+v, want the same word on the wider right pane", got)
	}
}

func TestSelectionWordMovementUsesUnicodeAcrossWrappedPages(t *testing.T) {
	theme := ui.Theme{}
	r := reader.ReaderPresenter{
		Loaded: true, Width: 11, Height: 5,
		SourceLines: []reader.SourceLine{{Text: "e\u0301cho naïveперо 42!"}},
	}
	r.Reflow(theme)
	step := func(action reader.SelectionAction, shift bool, page, column int, text string) {
		t.Helper()
		r.SelectionInput(action, shift, theme)
		want := reader.SelectionState{Active: true, Page: page, Column: column, Text: text}
		if got := r.Selection(theme); got != want || r.Reading().CurrentPage != page {
			t.Fatalf("movement %d (Shift %t) gave %+v on page %d, want %+v", action, shift, got, r.Reading().CurrentPage, want)
		}
	}
	step(reader.StartSelection, false, 1, 0, "")
	step(reader.SelectionWordLeft, false, 1, 0, "")
	step(reader.SelectionRight, false, 1, 2, "")
	step(reader.SelectionWordLeft, true, 1, 0, "e\u0301")
	step(reader.SelectionWordRight, false, 2, 0, "")
	step(reader.SelectionWordRight, true, 3, 3, "naïveпе\nро ")
	step(reader.SelectionWordLeft, true, 2, 0, "")
	step(reader.SelectionWordLeft, false, 1, 0, "")
	step(reader.SelectionWordRight, false, 2, 0, "")
	step(reader.SelectionWordRight, false, 3, 3, "")
	step(reader.SelectionWordRight, false, 3, 6, "")
	step(reader.SelectionWordRight, false, 3, 6, "")
}

func TestSelectionParagraphJumpsFollowLogicalBlocksAcrossPages(t *testing.T) {
	theme := ui.Theme{}
	b := &book.Book{Contents: []book.Block{
		{Kind: book.Paragraph, Inlines: []book.Inline{
			{Text: "one two three"}, {Kind: book.LineBreak}, {Text: "four five"},
		}},
		{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "six"}}},
		{Kind: book.Heading, Inlines: []book.Inline{{Text: "Title"}}},
		{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "end"}}},
	}}
	r := reader.ReaderPresenter{Width: 12, Height: 5}
	r.SetBook(b, history.Position{})
	r.Reflow(theme)
	step := func(action reader.SelectionAction, shift bool, page, column int, text string) {
		t.Helper()
		r.SelectionInput(action, shift, theme)
		want := reader.SelectionState{Active: true, Page: page, Column: column, Text: text}
		if got := r.Selection(theme); got != want || r.Reading().CurrentPage != page {
			t.Fatalf("movement %d (Shift %t) gave %+v on page %d, want %+v", action, shift, got, r.Reading().CurrentPage, want)
		}
	}
	step(reader.StartSelection, false, 1, 0, "")
	step(reader.SelectionParagraphStart, false, 1, 0, "")
	step(reader.SelectionRight, false, 1, 1, "")
	step(reader.SelectionParagraphStart, false, 1, 0, "")
	step(reader.SelectionParagraphEnd, false, 4, 4, "")
	step(reader.SelectionParagraphEnd, false, 5, 3, "")
	step(reader.SelectionParagraphStart, false, 5, 0, "")
	step(reader.SelectionParagraphEnd, false, 5, 3, "")
	step(reader.SelectionLeft, false, 5, 2, "")
	step(reader.SelectionParagraphStart, false, 5, 0, "")
	step(reader.SelectionParagraphEnd, true, 5, 3, "six")
	step(reader.SelectionParagraphEnd, true, 6, 5, "six\nTitle")
	step(reader.SelectionParagraphStart, true, 6, 0, "six")
	step(reader.SelectionParagraphStart, true, 5, 0, "")
	step(reader.SelectionParagraphStart, true, 1, 0, "one two\nthree\nfour\nfive")
	step(reader.SelectionParagraphEnd, false, 4, 4, "")
	step(reader.SelectionParagraphEnd, false, 5, 3, "")
	step(reader.SelectionParagraphEnd, false, 6, 5, "")
	step(reader.SelectionParagraphEnd, false, 7, 3, "")
	step(reader.SelectionLeft, false, 7, 2, "")
	step(reader.SelectionParagraphStart, false, 7, 0, "")
	step(reader.SelectionParagraphEnd, false, 7, 3, "")
	step(reader.SelectionParagraphEnd, false, 7, 3, "")
	step(reader.SelectionParagraphStart, false, 7, 0, "")
	step(reader.SelectionParagraphStart, false, 6, 0, "")
}

func TestSelectionLineEdgesUseGraphemeStopsOnTheCurrentWrappedRow(t *testing.T) {
	theme := ui.Theme{}
	saves := 0
	r := reader.ReaderPresenter{
		Loaded: true, Width: 11, Height: 6,
		SourceLines: []reader.SourceLine{{Text: "opening 界e\u0301nd closing", Paragraph: true}},
		SavePosition: func(history.Position, float64) error {
			saves++
			return nil
		},
	}
	r.Reflow(theme)
	before := r.Reading()
	step := func(action reader.SelectionAction, shift bool, column int, text string) {
		t.Helper()
		r.SelectionInput(action, shift, theme)
		want := reader.SelectionState{Active: true, Page: 1, Row: 1, Column: column, Text: text}
		if got := r.Selection(theme); got != want {
			t.Fatalf("movement %d (Shift %t) gave %+v, want %+v", action, shift, got, want)
		}
		if r.Reading() != before || saves != 0 {
			t.Fatalf("movement changed the reading state to %+v or recorded %d saves", r.Reading(), saves)
		}
	}
	r.SelectionInput(reader.StartSelection, false, theme)
	step(reader.SelectionDown, false, 0, "")
	step(reader.SelectionRight, false, 2, "")
	step(reader.SelectionLineEnd, true, 6, "e\u0301nd")
	step(reader.SelectionLineStart, true, 0, "界")
	step(reader.SelectionLineEnd, false, 6, "")
	step(reader.SelectionLineStart, false, 0, "")
}

func TestSelectionCollapsesToAGraphemeOnlyFittingTheWiderPane(t *testing.T) {
	theme := ui.Theme{PagePadding: ui.Padding{Left: 2, Right: 1}}
	reject := false
	var saved []history.Position
	r := reader.ReaderPresenter{
		Loaded: true, Spread: true, Width: 13, Height: 5,
		SourceLines: []reader.SourceLine{{Text: "a"}, {Text: "b"}, {Text: "界"}},
		Position:    history.Position{Offset: 2},
		SavePosition: func(p history.Position, _ float64) error {
			if reject {
				return errors.New("save unavailable")
			}
			saved = append(saved, p)
			return nil
		},
	}
	r.Reflow(theme)
	r.SelectionInput(reader.StartSelection, false, theme)
	r.SelectionInput(reader.SelectionDown, false, theme)
	r.SelectionInput(reader.SelectionRight, false, theme)
	if got := r.Selection(theme); got.Page != 3 || got.Column != 2 {
		t.Fatalf("anchor = %+v, want the end of the wide grapheme on page 3", got)
	}
	r.SelectionInput(reader.SelectionUp, true, theme)
	r.SelectionInput(reader.SelectionUp, true, theme)
	reading := r.Reading()
	selection := r.Selection(theme)
	if reading.CurrentPage != 1 || selection.Page != 1 || selection.Text != "b\n界" {
		t.Fatalf("reading = %+v and selection = %+v, want page 1 with the off-screen grapheme included", reading, selection)
	}
	reject = true
	r.SelectionInput(reader.SelectionRight, false, theme)
	if r.Reading() != reading || r.Selection(theme) != selection || len(saved) != 1 {
		t.Fatalf("rejected collapse changed reading state to %+v, selection to %+v, or journal to %v", r.Reading(), r.Selection(theme), saved)
	}
	reject = false
	r.SelectionInput(reader.SelectionRight, false, theme)
	if got := r.Selection(theme); r.Reading().CurrentPage != 2 || got.Page != 3 || got.Column != 2 || got.Text != "" {
		t.Fatalf("collapsed to %+v on spread %d, want the wide grapheme on the right of spread 2", got, r.Reading().CurrentPage)
	}
	if want := []history.Position{{}, {Offset: 2}}; !slices.Equal(saved, want) {
		t.Fatalf("saved positions = %+v, want %+v", saved, want)
	}
}

func TestSelectionMovementFindsGraphemesOnlyFittingTheWiderPane(t *testing.T) {
	theme := ui.Theme{PagePadding: ui.Padding{Left: 2, Right: 1}}
	newReader := func(position history.Position) *reader.ReaderPresenter {
		r := &reader.ReaderPresenter{
			Loaded: true, Spread: true, Width: 13, Height: 5,
			SourceLines: []reader.SourceLine{{Text: "a"}, {Text: "b"}, {Text: "界"}},
			Position:    position,
		}
		r.Reflow(theme)
		r.SelectionInput(reader.StartSelection, false, theme)
		return r
	}
	t.Run("vertical reversal", func(t *testing.T) {
		r := newReader(history.Position{Offset: 2})
		r.SelectionInput(reader.SelectionDown, false, theme)
		r.SelectionInput(reader.SelectionRight, false, theme)
		r.SelectionInput(reader.SelectionUp, true, theme)
		r.SelectionInput(reader.SelectionUp, true, theme)
		if got := r.Selection(theme); got.Page != 1 || got.Text != "b\n界" {
			t.Fatalf("reversed selection = %+v, want the full selection from page 1", got)
		}
		r.SelectionInput(reader.SelectionDown, true, theme)
		r.SelectionInput(reader.SelectionDown, true, theme)
		if got := r.Selection(theme); got.Page != 3 || got.Column != 2 || got.Text != "" || r.Reading().CurrentPage != 2 {
			t.Fatalf("return to anchor gave %+v on spread %d, want the end of the grapheme on the wider pane", got, r.Reading().CurrentPage)
		}
		if start, end := r.SelectionSpan(2); start != end {
			t.Fatalf("return to anchor left a highlight at %d:%d", start, end)
		}
	})
	for _, test := range []struct {
		name   string
		action reader.SelectionAction
		count  int
		column int
	}{
		{"horizontal arrow", reader.SelectionRight, 4, 0},
		{"word jump", reader.SelectionWordRight, 2, 0},
		{"paragraph jump", reader.SelectionParagraphEnd, 3, 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := newReader(history.Position{})
			for i := 0; i < test.count; i++ {
				r.SelectionInput(test.action, false, theme)
			}
			if got := r.Selection(theme); got.Page != 3 || got.Column != test.column || got.Text != "" || r.Reading().CurrentPage != 2 {
				t.Fatalf("movement gave %+v on spread %d, want column %d on the wider pane", got, r.Reading().CurrentPage, test.column)
			}
		})
	}
}

func TestSelectionShiftToggle(t *testing.T) {
	theme := ui.Theme{}
	r := reader.ReaderPresenter{
		Loaded: true, Width: 24, Height: 5,
		SourceLines: []reader.SourceLine{{Text: "abc def"}, {Text: "xyz"}},
	}
	r.Reflow(theme)
	step := func(action reader.SelectionAction, shift, changed bool, page, column int, text string) {
		t.Helper()
		gotChanged := r.SelectionInput(action, shift, theme)
		want := reader.SelectionState{Active: true, Page: page, Column: column, Text: text}
		if got := r.Selection(theme); got != want || gotChanged != changed || r.Reading().CurrentPage != page {
			t.Fatalf("action %d (Shift %t) gave %+v, changed %t on page %d, want %+v, changed %t", action, shift, got, gotChanged, r.Reading().CurrentPage, want, changed)
		}
	}
	step(reader.StartSelection, false, true, 1, 0, "")
	step(reader.SelectionRight, false, true, 1, 1, "")
	step(reader.ToggleSelectionShift, false, false, 1, 1, "")
	step(reader.SelectionRight, false, true, 1, 2, "b")
	step(reader.StartSelection, false, false, 1, 2, "b")
	step(reader.SelectionWordRight, true, true, 1, 4, "bc ")
	step(reader.SelectionDown, false, true, 2, 3, "bc def\nxyz")
	step(reader.ToggleSelectionShift, false, false, 2, 3, "bc def\nxyz")
	step(reader.SelectionUp, true, true, 1, 4, "bc ")
	step(reader.SelectionLeft, false, true, 1, 1, "")
	step(reader.ToggleSelectionShift, false, false, 1, 1, "")
	step(reader.SelectionLineStart, false, true, 1, 0, "a")
	step(reader.SelectionLineEnd, false, true, 1, 7, "bc def")
	r.SelectionInput(reader.EndSelection, false, theme)
	step(reader.StartSelection, false, true, 1, 0, "")
	step(reader.SelectionRight, false, true, 1, 1, "")
}
