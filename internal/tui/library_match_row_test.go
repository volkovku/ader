package tui

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"ader/internal/book"
	"ader/internal/library"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

type libraryRowCell struct {
	ch rune
	fg gocui.Attribute
	bg gocui.Attribute
}

type libraryANSIParser struct {
	normal gocui.Attribute
	fg     gocui.Attribute
	bg     gocui.Attribute
}

func newLibraryANSIParser(normal gocui.Attribute) *libraryANSIParser {
	return &libraryANSIParser{normal: normal, fg: gocui.ColorDefault, bg: gocui.ColorDefault}
}

func (parser *libraryANSIParser) currentCell(ch rune) libraryRowCell {
	fg := parser.fg
	if fg == gocui.ColorDefault {
		fg = parser.normal
	}
	return libraryRowCell{ch: ch, fg: fg, bg: parser.bg}
}

func (parser *libraryANSIParser) applyNormal(t *testing.T, params []int) {
	t.Helper()
	for _, p := range params {
		switch {
		case p >= 30 && p <= 37:
			parser.fg = gocui.Attribute(p - 29)
		case p == 39:
			parser.fg = gocui.ColorDefault
		case p >= 40 && p <= 47:
			parser.bg = gocui.Attribute(p - 39)
		case p == 49:
			parser.bg = gocui.ColorDefault
		case p == 1:
			parser.fg |= gocui.AttrBold
		case p == 3:
			parser.fg |= gocui.AttrItalic
		case p == 23:
			parser.fg &^= gocui.AttrItalic
		case p == 4:
			parser.fg |= gocui.AttrUnderline
		case p == 7:
			parser.fg |= gocui.AttrReverse
		case p == 0:
			parser.fg = gocui.ColorDefault
			parser.bg = gocui.ColorDefault
		}
	}
}

func (parser *libraryANSIParser) applySGR(t *testing.T, params []int) {
	t.Helper()
	if len(params) >= 3 && params[1] == 5 {
		switch params[0] {
		case 38:
			parser.fg = gocui.Attribute(params[2] + 1)
			for _, p := range params[3:] {
				switch p {
				case 1:
					parser.fg |= gocui.AttrBold
				case 3:
					parser.fg |= gocui.AttrItalic
				case 23:
					parser.fg &^= gocui.AttrItalic
				case 4:
					parser.fg |= gocui.AttrUnderline
				case 7:
					parser.fg |= gocui.AttrReverse
				}
			}
			return
		case 48:
			parser.bg = gocui.Attribute(params[2] + 1)
			return
		}
	}
	parser.applyNormal(t, params)
}

func (parser *libraryANSIParser) write(t *testing.T, raw string) []libraryRowCell {
	t.Helper()
	runes := []rune(raw)
	cells := make([]libraryRowCell, 0, len(runes))
	for index := 0; index < len(runes); {
		if runes[index] != '\x1b' {
			cells = append(cells, parser.currentCell(runes[index]))
			index++
			continue
		}
		if index+1 >= len(runes) || runes[index+1] != '[' {
			t.Fatalf("row contains malformed escape at rune %d: %q", index, raw)
		}
		start := index + 2
		end := start
		for end < len(runes) && runes[end] != 'm' {
			if (runes[end] < '0' || runes[end] > '9') && runes[end] != ';' {
				t.Fatalf("row contains unsupported escape sequence in %q", raw)
			}
			end++
		}
		if end >= len(runes) {
			t.Fatalf("row contains unterminated escape sequence: %q", raw)
		}
		var params []int
		if end == start {
			params = []int{0}
		} else {
			for _, part := range strings.Split(string(runes[start:end]), ";") {
				if part == "" {
					params = append(params, 0)
					continue
				}
				value, err := strconv.Atoi(part)
				if err != nil {
					t.Fatalf("row contains invalid SGR parameter %q: %v", part, err)
				}
				params = append(params, value)
			}
		}
		parser.applySGR(t, params)
		index = end + 1
	}
	return cells
}

func parseLibraryRow(t *testing.T, raw string, normal gocui.Attribute) ([]libraryRowCell, *libraryANSIParser) {
	t.Helper()
	parser := newLibraryANSIParser(normal)
	cells := parser.write(t, raw)
	return cells, parser
}

func libraryBaseColor(attr gocui.Attribute) gocui.Attribute {
	return attr &^ (gocui.AttrBold | gocui.AttrItalic | gocui.AttrUnderline | gocui.AttrReverse)
}

func libraryCellReverse(cell libraryRowCell) bool {
	return cell.fg&gocui.AttrReverse != 0
}

func expectedLibraryRowText(text string, width int, selected bool) string {
	text = runewidth.Truncate(LibraryDisplayText(DisplayOpenText(text)), width, "…")
	if selected {
		text = runewidth.FillRight(text, width)
	}
	return text
}

func libraryAccentIndices(indices ...int) map[int]bool {
	result := make(map[int]bool, len(indices))
	for _, index := range indices {
		result[index] = true
	}
	return result
}

func requireLibraryMatchedRowStyle(
	t *testing.T,
	label library.BookLabel,
	width int,
	selected bool,
	normal, accent gocui.Attribute,
	wantAccent map[int]bool,
) string {
	t.Helper()
	matchesBefore := slices.Clone(label.Matches)
	oldRaw := LibraryDisplayRow(label.Text, width, selected, normal)
	newRaw := LibraryMatchedBookRow(label, width, selected, normal, accent)
	if !slices.Equal(label.Matches, matchesBefore) {
		t.Errorf("libraryMatchedBookRow changed label spans: got %v, want %v", label.Matches, matchesBefore)
	}

	oldCells, _ := parseLibraryRow(t, oldRaw, normal)
	newCells, finalState := parseLibraryRow(t, newRaw, normal)
	if len(newCells) != len(oldCells) {
		t.Fatalf("row %q width %d selected=%t rendered %d cells, old label rendered %d; overlap=%q",
			label.Text, width, selected, len(newCells), len(oldCells), newRaw)
	}
	for index := range newCells {
		if newCells[index].ch != oldCells[index].ch {
			t.Errorf("row %q width %d selected=%t cell %d rune = %q, old label cell = %q",
				label.Text, width, selected, index, newCells[index].ch, oldCells[index].ch)
		}
		if newCells[index].bg != oldCells[index].bg {
			t.Errorf("row %q width %d selected=%t cell %d background = %d, want %d",
				label.Text, width, selected, index, newCells[index].bg, oldCells[index].bg)
		}
		if libraryCellReverse(newCells[index]) != libraryCellReverse(oldCells[index]) {
			t.Errorf("row %q width %d selected=%t cell %d reverse = %t, want %t",
				label.Text, width, selected, index, libraryCellReverse(newCells[index]), libraryCellReverse(oldCells[index]))
		}
	}

	if len(newCells) == 0 || newCells[0].ch != ' ' {
		t.Fatalf("row %q width %d selected=%t missing one-cell margin: %q", label.Text, width, selected, newRaw)
	}
	if libraryBaseColor(newCells[0].fg) != libraryBaseColor(normal) || libraryCellReverse(newCells[0]) {
		t.Errorf("row %q margin style = %v reverse=%t, want normal %d without reverse",
			label.Text, newCells[0].fg, libraryCellReverse(newCells[0]), normal)
	}

	logical := expectedLibraryRowText(label.Text, width, selected)
	cellIndex := 1
	for logicalIndex, ch := range []rune(logical) {
		if cellIndex >= len(newCells) {
			t.Fatalf("row %q width %d selected=%t truncated before logical rune %d; cells=%q",
				label.Text, width, selected, logicalIndex, newRaw)
		}
		cell := newCells[cellIndex]
		if cell.ch != ch {
			t.Errorf("row %q width %d selected=%t cell %d rune = %q, want logical rune %q",
				label.Text, width, selected, cellIndex, cell.ch, ch)
		}
		wantFg := normal
		if wantAccent[logicalIndex] {
			wantFg = accent
		}
		if got, want := libraryBaseColor(cell.fg), libraryBaseColor(wantFg); got != want {
			t.Errorf("row %q width %d selected=%t logical rune %d (%q) foreground = %d, want %d",
				label.Text, width, selected, logicalIndex, ch, got, want)
		}
		wantReverse := selected
		if got := libraryCellReverse(cell); got != wantReverse {
			t.Errorf("row %q width %d selected=%t logical rune %d (%q) reverse = %t, want %t",
				label.Text, width, selected, logicalIndex, ch, got, wantReverse)
		}
		cellIndex++
		if runewidth.RuneWidth(ch) == 2 {
			if cellIndex >= len(newCells) || newCells[cellIndex].ch != ' ' {
				t.Fatalf("row %q width %d selected=%t missing wide-glyph continuation cell after %q: %q",
					label.Text, width, selected, ch, newRaw)
			}
			cellIndex++
		}
	}
	if cellIndex != len(newCells) {
		t.Errorf("row %q width %d selected=%t consumed %d cells, rendered %d: %q",
			label.Text, width, selected, cellIndex, len(newCells), newRaw)
	}

	if finalState.fg&gocui.AttrReverse != 0 {
		t.Errorf("row %q width %d selected=%t left reverse active: %q", label.Text, width, selected, newRaw)
	}
	if libraryBaseColor(finalState.fg) == libraryBaseColor(accent) && libraryBaseColor(accent) != libraryBaseColor(normal) {
		t.Errorf("row %q width %d selected=%t left accent foreground active: %q", label.Text, width, selected, newRaw)
	}
	if finalState.bg != gocui.ColorDefault {
		t.Errorf("row %q width %d selected=%t left background %d active: %q",
			label.Text, width, selected, finalState.bg, newRaw)
	}
	return newRaw
}

func TestTC03_LibraryMatchedBookRowPreservesCellsAndStyle(t *testing.T) {
	theme := libraryLoadingTheme()
	normal, accent := theme.FooterText, theme.FocusColor
	if normal == gocui.ColorDefault || accent == gocui.ColorDefault || normal == accent {
		t.Fatalf("theme colors are not distinct: normal=%d accent=%d", normal, accent)
	}

	for _, selected := range []bool{false, true} {
		selectedName := "unselected"
		if selected {
			selectedName = "selected"
		}
		t.Run("ANSI-like metadata/"+selectedName, func(t *testing.T) {
			label := library.BookLabel{
				Text:    "A\x1b[31mB C",
				Matches: []library.MatchSpan{{Start: 6, End: 7}},
			}
			requireLibraryMatchedRowStyle(t, label, 20, selected, normal, accent, libraryAccentIndices(6))
		})

		t.Run("combining accent/"+selectedName, func(t *testing.T) {
			label := library.BookLabel{
				Text:    "Cafe\u0301 Wind",
				Matches: []library.MatchSpan{{Start: 0, End: 6}},
			}
			requireLibraryMatchedRowStyle(t, label, 20, selected, normal, accent,
				libraryAccentIndices(0, 1, 2, 3))
			requireLibraryMatchedRowStyle(t, label, 4, selected, normal, accent,
				libraryAccentIndices(0, 1, 2))
			requireLibraryMatchedRowStyle(t, label, 5, selected, normal, accent,
				libraryAccentIndices(0, 1, 2, 3))
		})

		t.Run("wide glyphs/"+selectedName, func(t *testing.T) {
			label := library.BookLabel{Text: "漢界 Wind", Matches: []library.MatchSpan{{Start: 0, End: 6}}}
			requireLibraryMatchedRowStyle(t, label, 20, selected, normal, accent,
				libraryAccentIndices(0, 1))
			requireLibraryMatchedRowStyle(t, label, 4, selected, normal, accent,
				libraryAccentIndices(0))
			requireLibraryMatchedRowStyle(t, label, 5, selected, normal, accent,
				libraryAccentIndices(0, 1))
		})

		t.Run("zero-width expansion clip/"+selectedName, func(t *testing.T) {
			label := library.BookLabel{
				Text:    "q\u0301 alpha",
				Matches: []library.MatchSpan{{Start: 0, End: len("q\u0301")}},
			}
			for _, tc := range []struct {
				name   string
				width  int
				accent map[int]bool
				plain  bool
			}{
				{name: "first expansion cell", width: 2, plain: true},
				{name: "inside expansion", width: 4, plain: true},
				{name: "last expansion rune clipped", width: 9, plain: true},
				{name: "complete expansion before ellipsis", width: 10, accent: libraryAccentIndices(0, 1, 2, 3, 4, 5, 6, 7, 8)},
				{name: "unclipped", width: 20, accent: libraryAccentIndices(0, 1, 2, 3, 4, 5, 6, 7, 8)},
			} {
				t.Run(tc.name, func(t *testing.T) {
					newRaw := requireLibraryMatchedRowStyle(t, label, tc.width, selected, normal, accent, tc.accent)
					if tc.plain {
						oldRaw := LibraryDisplayRow(label.Text, tc.width, selected, normal)
						if newRaw != oldRaw {
							t.Errorf("partial expansion clip row = %q, want plain clip %q", newRaw, oldRaw)
						}
					}
				})
			}
		})

		t.Run("clipped matches/"+selectedName, func(t *testing.T) {
			label := library.BookLabel{
				Text: "Cafe\u0301 漢界 alpha beta",
				Matches: []library.MatchSpan{
					{Start: 0, End: 6},
					{Start: 7, End: 13},
					{Start: 14, End: 19},
					{Start: 20, End: 24},
				},
			}
			for _, tc := range []struct {
				name   string
				width  int
				accent map[int]bool
			}{
				{name: "grapheme boundary", width: 4, accent: libraryAccentIndices(0, 1, 2)},
				{name: "wide crossing", width: 8, accent: libraryAccentIndices(0, 1, 2, 3, 5)},
				{name: "padding after ellipsis", width: 9, accent: libraryAccentIndices(0, 1, 2, 3, 5)},
				{name: "word crossing", width: 13, accent: libraryAccentIndices(0, 1, 2, 3, 5, 6, 8, 9)},
				{name: "wide", width: 40, accent: libraryAccentIndices(0, 1, 2, 3, 5, 6, 8, 9, 10, 11, 12, 14, 15, 16, 17)},
			} {
				t.Run(tc.name, func(t *testing.T) {
					requireLibraryMatchedRowStyle(t, label, tc.width, selected, normal, accent, tc.accent)
				})
			}
		})

		t.Run("unmatched remains plain/"+selectedName, func(t *testing.T) {
			label := library.BookLabel{Text: "Cafe\u0301 漢界 Wind"}
			oldRaw := LibraryDisplayRow(label.Text, 20, selected, normal)
			newRaw := LibraryMatchedBookRow(label, 20, selected, normal, accent)
			if newRaw != oldRaw {
				t.Errorf("unmatched row = %q, want old plain path %q", newRaw, oldRaw)
			}
			requireLibraryMatchedRowStyle(t, label, 20, selected, normal, accent, nil)
		})

		t.Run("invisible matches remain plain/"+selectedName, func(t *testing.T) {
			label := library.BookLabel{Text: "Visible Tail", Matches: []library.MatchSpan{{Start: 8, End: 12}}}
			oldRaw := LibraryDisplayRow(label.Text, 8, selected, normal)
			newRaw := LibraryMatchedBookRow(label, 8, selected, normal, accent)
			if newRaw != oldRaw {
				t.Errorf("row with only clipped match = %q, want old plain path %q", newRaw, oldRaw)
			}
		})
	}

	t.Run("no accent or reverse leaks into the next row", func(t *testing.T) {
		for _, selected := range []bool{false, true} {
			parser := newLibraryANSIParser(normal)
			row := LibraryMatchedBookRow(
				library.BookLabel{Text: "Book Atlas", Matches: []library.MatchSpan{{Start: 5, End: 10}}},
				16, selected, normal, accent,
			)
			_ = parser.write(t, row)
			nextLabel := library.BookLabel{Text: "Plain Next Row"}
			nextRow := LibraryMatchedBookRow(nextLabel, 16, false, normal, accent)
			cells := parser.write(t, nextRow)
			oldCells, _ := parseLibraryRow(t, LibraryDisplayRow(nextLabel.Text, 16, false, normal), normal)
			if len(cells) != len(oldCells) {
				t.Fatalf("after selected=%t row, next row cells = %q, want plain %q", selected, nextRow, LibraryDisplayRow(nextLabel.Text, 16, false, normal))
			}
			for index := range cells {
				if cells[index].ch != oldCells[index].ch {
					t.Errorf("after selected=%t row, next row cell %d rune = %q, want %q",
						selected, index, cells[index].ch, oldCells[index].ch)
				}
				if got, want := libraryBaseColor(cells[index].fg), libraryBaseColor(normal); got != want {
					t.Errorf("after selected=%t row, next row cell %d foreground = %d, want normal %d",
						selected, index, got, want)
				}
				if libraryCellReverse(cells[index]) {
					t.Errorf("after selected=%t row, next row cell %d inherited reverse", selected, index)
				}
			}
		}
	})
}

type matchWorkflowCall struct {
	kind  string
	ctx   context.Context
	text  string
	name  string
	scope library.BookScope
	order library.BookOrder
}

type matchWorkflowReply struct {
	books []library.Entry
	total int
	names []string
	err   error
}

func matchWorkflowTotal(reply matchWorkflowReply) int {
	if reply.total != 0 {
		return reply.total
	}
	return len(reply.books)
}

type matchWorkflowSource struct {
	calls   chan matchWorkflowCall
	replies chan matchWorkflowReply
}

func newMatchWorkflowSource() (*matchWorkflowSource, libraryScreenSourceStub) {
	source := &matchWorkflowSource{
		calls:   make(chan matchWorkflowCall, 16),
		replies: make(chan matchWorkflowReply, 16),
	}
	request := func(call matchWorkflowCall) matchWorkflowReply {
		source.calls <- call
		select {
		case reply := <-source.replies:
			if err := call.ctx.Err(); err != nil {
				return matchWorkflowReply{err: err}
			}
			return reply
		case <-call.ctx.Done():
			return matchWorkflowReply{err: call.ctx.Err()}
		}
	}
	stub := libraryScreenSourceStub{
		findBooks: func(ctx context.Context, text string, scope library.BookScope, order library.BookOrder) ([]library.Entry, int, error) {
			reply := request(matchWorkflowCall{kind: "books", ctx: ctx, text: text, scope: scope, order: order})
			return reply.books, matchWorkflowTotal(reply), reply.err
		},
		findGroupBooks: func(ctx context.Context, query, name string, scope library.BookScope, order library.BookOrder) ([]library.Entry, int, error) {
			reply := request(matchWorkflowCall{kind: "group-books", ctx: ctx, text: query, name: name, scope: scope, order: order})
			return reply.books, matchWorkflowTotal(reply), reply.err
		},
		author: func(ctx context.Context, query string) ([]string, error) {
			reply := request(matchWorkflowCall{kind: "authors", ctx: ctx, text: query})
			return reply.names, reply.err
		},
		series: func(ctx context.Context, query string) ([]string, error) {
			reply := request(matchWorkflowCall{kind: "series", ctx: ctx, text: query})
			return reply.names, reply.err
		},
		open: func(context.Context, library.EntryID) (*book.Book, book.Location, error) {
			return nil, book.Location{}, errors.New("unexpected OpenWithLocation")
		},
	}
	return source, stub
}

func (source *matchWorkflowSource) expectCall(
	t *testing.T,
	kind, text string,
	scope library.BookScope,
	order library.BookOrder,
) matchWorkflowCall {
	t.Helper()
	call := receiveLibraryScreenEvent(t, source.calls)
	if call.kind != kind || call.text != text || call.scope != scope || call.order != order || call.ctx == nil {
		t.Fatalf("source call = %s text=%q scope=%d order=%d ctx nil=%t, want %s text=%q scope=%d order=%d with context",
			call.kind, call.text, call.scope, call.order, call.ctx == nil, kind, text, scope, order)
	}
	return call
}

func (source *matchWorkflowSource) expectGroupCall(
	t *testing.T,
	query, name string,
	scope library.BookScope,
	order library.BookOrder,
) matchWorkflowCall {
	t.Helper()
	call := receiveLibraryScreenEvent(t, source.calls)
	if call.kind != "group-books" || call.text != query || call.name != name ||
		call.scope != scope || call.order != order || call.ctx == nil {
		t.Fatalf("group source call = %s query=%q name=%q scope=%d order=%d ctx nil=%t, want group-books query=%q name=%q scope=%d order=%d with context",
			call.kind, call.text, call.name, call.scope, call.order, call.ctx == nil, query, name, scope, order)
	}
	return call
}

func (source *matchWorkflowSource) reply(t *testing.T, reply matchWorkflowReply) {
	t.Helper()
	source.replies <- reply
}

func replaceWorkflowQuery(t *testing.T, screen *LibrarySearchPresenter, query string) {
	t.Helper()
	for screen.Edit(gocui.KeyBackspace2, 0) {
	}
	if screen.Query != "" {
		t.Fatalf("clearing query left %q", screen.Query)
	}
	for _, ch := range query {
		if !screen.Edit(0, ch) {
			t.Fatalf("editor rejected %q", ch)
		}
	}
	if screen.Query != query {
		t.Fatalf("query = %q, want %q", screen.Query, query)
	}
}

func expectedBookLabels(t *testing.T, query string, scope library.BookScope, entries []library.Entry) []library.BookLabel {
	t.Helper()
	matcher, err := library.NewBookLabelMatcher(context.Background(), query, scope, "")
	if err != nil {
		t.Fatalf("NewBookLabelMatcher(%q, %d): %v", query, scope, err)
	}
	labels, err := matcher.Labels(context.Background(), entries)
	if err != nil {
		t.Fatalf("Labels(%q, %d): %v", query, scope, err)
	}
	return labels
}

func requireWorkflowLabels(t *testing.T, got, want []library.BookLabel, label string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s labels = %d, want %d", label, len(got), len(want))
	}
	for index := range want {
		if got[index].Text != want[index].Text || !slices.Equal(got[index].Matches, want[index].Matches) {
			t.Errorf("%s label %d = %+v, want %+v", label, index, got[index], want[index])
		}
	}
}

func bookLabelHighlightTexts(label library.BookLabel) []string {
	texts := make([]string, 0, len(label.Matches))
	for _, span := range label.Matches {
		if span.Start >= 0 && span.End >= span.Start && span.End <= len(label.Text) {
			texts = append(texts, label.Text[span.Start:span.End])
		}
	}
	return texts
}

func requireWorkflowHighlightTexts(t *testing.T, label library.BookLabel, want ...string) {
	t.Helper()
	got := bookLabelHighlightTexts(label)
	if !slices.Equal(got, want) {
		t.Errorf("label %q highlights = %q, want %q", label.Text, got, want)
	}
}

func requireWorkflowBooks(t *testing.T, got, want []library.Entry, label string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s books = %d, want %d", label, len(got), len(want))
	}
	for index := range want {
		if got[index].ID != want[index].ID {
			t.Errorf("%s book %d = %v, want %v", label, index, got[index].ID, want[index].ID)
		}
	}
}

func TestTC04_LibraryMatchAnnotationsFollowSearchWorkflow(t *testing.T) {
	atlasEntries := []library.Entry{
		{
			ID:       library.EntryID{Source: "stub", Key: "atlas-author.fb2"},
			Metadata: book.Metadata{Authors: []string{"Atlas Writer"}, Title: "Short Book"},
		},
		{
			ID:       library.EntryID{Source: "stub", Key: "atlas-title.fb2"},
			Metadata: book.Metadata{Authors: []string{"Other Writer"}, Title: "Atlas Story"},
		},
	}
	windEntries := []library.Entry{
		{
			ID:       library.EntryID{Source: "stub", Key: "wind-author.fb2"},
			Metadata: book.Metadata{Authors: []string{"Wind Author"}, Title: "Breeze"},
		},
		{
			ID:       library.EntryID{Source: "stub", Key: "wind-title.fb2"},
			Metadata: book.Metadata{Authors: []string{"Other Writer"}, Title: "Windward Gale"},
		},
	}

	t.Run("top-level query order and stale callbacks", func(t *testing.T) {
		source, stub := newMatchWorkflowSource()
		enqueue, callbacks := librarySortCallbacks()
		screen := &LibrarySearchPresenter{
			Source: stub,
			Mode:   LibrarySearchAll,
			Order:  LibraryDefaultOrder,
			Query:  "atlas",
		}
		defer screen.CancelSearch()

		screen.RequestSearch(0, library.EntryID{}, enqueue)
		source.expectCall(t, "books", "atlas", library.BookScopeAll, LibraryDefaultOrder)
		source.reply(t, matchWorkflowReply{books: atlasEntries})
		applyAtlas := receiveLibraryScreenEvent(t, callbacks)
		if !screen.Pending || len(screen.Results.Books) != 0 || len(screen.Results.BookLabels) != 0 {
			t.Fatalf("before callback: pending=%t results=%+v", screen.Pending, screen.Results)
		}
		applyAtlas()
		if screen.Pending || screen.Results.Err != nil {
			t.Fatalf("after atlas callback: pending=%t err=%v", screen.Pending, screen.Results.Err)
		}
		requireWorkflowBooks(t, screen.Results.Books, atlasEntries, "atlas")
		wantAtlas := expectedBookLabels(t, "atlas", library.BookScopeAll, atlasEntries)
		requireWorkflowLabels(t, screen.Results.BookLabels, wantAtlas, "atlas")
		requireWorkflowHighlightTexts(t, screen.Results.BookLabels[0], "Atlas")
		requireWorkflowHighlightTexts(t, screen.Results.BookLabels[1], "Atlas")

		// An order change starts another request; its queued callback becomes stale after a query edit.
		screen.ApplySortOrder(library.BookOrderTitle, enqueue)
		source.expectCall(t, "books", "atlas", library.BookScopeAll, library.BookOrderTitle)
		source.reply(t, matchWorkflowReply{books: []library.Entry{atlasEntries[1], atlasEntries[0]}})
		applyOrder := receiveLibraryScreenEvent(t, callbacks)

		replaceWorkflowQuery(t, screen, "wind")
		if len(screen.Results.Books) != 0 || len(screen.Results.BookLabels) != 0 || screen.Results.Err != nil {
			t.Fatalf("query edit left results=%+v", screen.Results)
		}
		screen.RequestSearch(0, library.EntryID{}, enqueue)
		source.expectCall(t, "books", "wind", library.BookScopeAll, library.BookOrderTitle)
		source.reply(t, matchWorkflowReply{books: windEntries})
		applyWind := receiveLibraryScreenEvent(t, callbacks)

		applyOrder()
		if !screen.Pending || len(screen.Results.Books) != 0 || len(screen.Results.BookLabels) != 0 {
			t.Fatalf("stale order callback changed pending=%t results=%+v", screen.Pending, screen.Results)
		}
		applyWind()
		requireWorkflowBooks(t, screen.Results.Books, windEntries, "wind")
		wantWind := expectedBookLabels(t, "wind", library.BookScopeAll, windEntries)
		requireWorkflowLabels(t, screen.Results.BookLabels, wantWind, "wind")
		requireWorkflowHighlightTexts(t, screen.Results.BookLabels[0], "Wind")
		requireWorkflowHighlightTexts(t, screen.Results.BookLabels[1], "Wind")

		applyAtlas()
		requireWorkflowBooks(t, screen.Results.Books, windEntries, "after reapplied atlas callback")
		requireWorkflowLabels(t, screen.Results.BookLabels, wantWind, "after reapplied atlas callback")

		screen.ApplySortOrder(library.BookOrderSeries, enqueue)
		source.expectCall(t, "books", "wind", library.BookScopeAll, library.BookOrderSeries)
		source.reply(t, matchWorkflowReply{books: []library.Entry{windEntries[1], windEntries[0]}})
		applySeries := receiveLibraryScreenEvent(t, callbacks)

		screen.ApplySortOrder(library.BookOrderTitle, enqueue)
		source.expectCall(t, "books", "wind", library.BookScopeAll, library.BookOrderTitle)
		source.reply(t, matchWorkflowReply{books: windEntries})
		applyTitle := receiveLibraryScreenEvent(t, callbacks)

		applySeries()
		if !screen.Pending || len(screen.Results.Books) != 0 || len(screen.Results.BookLabels) != 0 {
			t.Fatalf("stale series callback changed pending=%t results=%+v", screen.Pending, screen.Results)
		}
		applyTitle()
		requireWorkflowBooks(t, screen.Results.Books, windEntries, "title order")
		requireWorkflowLabels(t, screen.Results.BookLabels, wantWind, "title order")

		screen.ApplySortOrder(library.BookOrderAuthor, enqueue)
		source.expectCall(t, "books", "wind", library.BookScopeAll, library.BookOrderAuthor)
		source.reply(t, matchWorkflowReply{books: []library.Entry{windEntries[1], windEntries[0]}})
		applyCanceled := receiveLibraryScreenEvent(t, callbacks)
		screen.CancelSearch()

		screen.RequestSearch(0, library.EntryID{}, enqueue)
		source.expectCall(t, "books", "wind", library.BookScopeAll, library.BookOrderAuthor)
		source.reply(t, matchWorkflowReply{books: windEntries})
		applyNew := receiveLibraryScreenEvent(t, callbacks)
		applyCanceled()
		if !screen.Pending || len(screen.Results.Books) != 0 || len(screen.Results.BookLabels) != 0 {
			t.Fatalf("cancelled callback changed pending=%t results=%+v", screen.Pending, screen.Results)
		}
		applyNew()
		requireWorkflowBooks(t, screen.Results.Books, windEntries, "replacement request")
		requireWorkflowLabels(t, screen.Results.BookLabels, wantWind, "replacement request")
	})

	t.Run("title scope uses title-only annotations", func(t *testing.T) {
		source, stub := newMatchWorkflowSource()
		enqueue, callbacks := librarySortCallbacks()
		screen := &LibrarySearchPresenter{
			Source: stub,
			Mode:   LibrarySearchTitles,
			Order:  LibraryDefaultOrder,
			Query:  "atlas",
		}
		defer screen.CancelSearch()
		entries := []library.Entry{
			atlasEntries[0],
			atlasEntries[1],
		}

		screen.RequestSearch(0, library.EntryID{}, enqueue)
		source.expectCall(t, "books", "atlas", library.BookScopeTitle, LibraryDefaultOrder)
		source.reply(t, matchWorkflowReply{books: entries})
		apply := receiveLibraryScreenEvent(t, callbacks)
		apply()

		requireWorkflowBooks(t, screen.Results.Books, entries, "title scope")
		want := expectedBookLabels(t, "atlas", library.BookScopeTitle, entries)
		requireWorkflowLabels(t, screen.Results.BookLabels, want, "title scope")
		requireWorkflowHighlightTexts(t, screen.Results.BookLabels[0])
		requireWorkflowHighlightTexts(t, screen.Results.BookLabels[1], "Atlas")
	})

	t.Run("name rows stay plain and stale book callbacks cannot color them", func(t *testing.T) {
		source, stub := newMatchWorkflowSource()
		enqueue, callbacks := librarySortCallbacks()
		screen := &LibrarySearchPresenter{
			Source: stub,
			Mode:   LibrarySearchAll,
			Order:  LibraryDefaultOrder,
			Query:  "atlas",
		}
		defer screen.CancelSearch()

		screen.RequestSearch(0, library.EntryID{}, enqueue)
		source.expectCall(t, "books", "atlas", library.BookScopeAll, LibraryDefaultOrder)
		source.reply(t, matchWorkflowReply{books: atlasEntries})
		applyBook := receiveLibraryScreenEvent(t, callbacks)

		screen.SwitchMode(1)
		if screen.Mode != LibrarySearchAuthors || len(screen.Results.Books) != 0 || len(screen.Results.BookLabels) != 0 {
			t.Fatalf("mode switch to authors left mode=%v results=%+v", screen.Mode, screen.Results)
		}
		screen.RequestSearch(0, library.EntryID{}, enqueue)
		source.expectCall(t, "authors", "atlas", library.BookScopeAll, library.BookOrderSource)
		source.reply(t, matchWorkflowReply{names: []string{"Atlas Writer", "Other Author"}})
		applyNames := receiveLibraryScreenEvent(t, callbacks)

		applyBook()
		if !screen.Pending || len(screen.Results.Names) != 0 || len(screen.Results.Books) != 0 ||
			len(screen.Results.BookLabels) != 0 {
			t.Fatalf("stale book callback colored name results: pending=%t results=%+v", screen.Pending, screen.Results)
		}
		applyNames()
		if screen.Pending || !slices.Equal(screen.Results.Names, []string{"Atlas Writer", "Other Author"}) ||
			len(screen.Results.Books) != 0 || len(screen.Results.BookLabels) != 0 {
			t.Fatalf("author names result = %+v pending=%t, want plain names and no annotations", screen.Results, screen.Pending)
		}

		g := newLibraryScreenGUI(t)
		if err := DrawLibraryResultsPane(g, libraryLoadingTheme(), screen, 2, 4, 40, 8); err != nil {
			t.Fatalf("draw author names pane: %v", err)
		}
		view, err := g.View(LibraryResultsView)
		if err != nil {
			t.Fatal(err)
		}
		var rows []string
		for _, line := range view.BufferLines() {
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				rows = append(rows, trimmed)
			}
		}
		if !slices.Equal(rows, []string{"Atlas Writer", "Other Author"}) {
			t.Errorf("rendered author name rows = %q, want plain names", rows)
		}

		screen.SwitchMode(1)
		if screen.Mode != LibrarySearchSeries {
			t.Fatalf("mode after second switch = %v, want series", screen.Mode)
		}
		screen.RequestSearch(0, library.EntryID{}, enqueue)
		source.expectCall(t, "series", "atlas", library.BookScopeAll, library.BookOrderSource)
		source.reply(t, matchWorkflowReply{names: []string{"Atlas Series"}})
		applySeriesNames := receiveLibraryScreenEvent(t, callbacks)
		applySeriesNames()
		if !slices.Equal(screen.Results.Names, []string{"Atlas Series"}) ||
			len(screen.Results.Books) != 0 || len(screen.Results.BookLabels) != 0 {
			t.Fatalf("series names result = %+v, want plain names and no annotations", screen.Results)
		}
	})

	t.Run("group drill-down filters with All-field highlights and preserves them across resorts", func(t *testing.T) {
		source, stub := newMatchWorkflowSource()
		enqueue, callbacks := librarySortCallbacks()
		groupEntries := []library.Entry{
			{
				ID: library.EntryID{Source: "stub", Key: "group-b.fb2"},
				Metadata: book.Metadata{
					Authors: []string{"Atlas Writer", "Другой Автор"},
					Series:  "Atlas Series",
					Title:   "Atlas Title B",
				},
			},
			{
				ID: library.EntryID{Source: "stub", Key: "group-a.fb2"},
				Metadata: book.Metadata{
					Authors: []string{"Other Author", "Atlas Writer"},
					Title:   "Other Title A",
				},
			},
		}
		screen := &LibrarySearchPresenter{
			Source:    stub,
			Mode:      LibrarySearchAuthors,
			Order:     LibraryDefaultOrder,
			Query:     "atlas",
			Results:   LibrarySearchResult{Names: []string{"Atlas Writer", "Other Author"}},
			Selection: OpenList{Selected: 0},
		}
		defer screen.CancelSearch()

		screen.OpenGroup(enqueue)
		source.expectCall(t, "books", "Atlas Writer", library.BookScopeAuthor, LibraryDefaultOrder)
		source.reply(t, matchWorkflowReply{books: groupEntries})
		applyGroup := receiveLibraryScreenEvent(t, callbacks)
		if screen.Group == nil || screen.Group.Name != "Atlas Writer" || screen.Group.Scope != library.BookScopeAuthor ||
			screen.Mode != LibrarySearchAll || screen.Query != "" || screen.ResultsFocused || !screen.Pending ||
			len(screen.Results.Books) != 0 || len(screen.Results.BookLabels) != 0 {
			t.Fatalf("group request state: group=%+v mode=%v query=%q focused=%t pending=%t results=%+v",
				screen.Group, screen.Mode, screen.Query, screen.ResultsFocused, screen.Pending, screen.Results)
		}
		applyGroup()
		if screen.Pending || screen.Results.Err != nil {
			t.Fatalf("group applied pending=%t err=%v", screen.Pending, screen.Results.Err)
		}
		requireWorkflowBooks(t, screen.Results.Books, groupEntries, "group")
		if len(screen.Results.BookLabels) != 0 {
			t.Fatalf("unfiltered group carries %d match labels, want plain rows", len(screen.Results.BookLabels))
		}

		replaceWorkflowQuery(t, screen, "title")
		screen.RequestSearch(0, library.EntryID{}, enqueue)
		source.expectGroupCall(t, "title", "Atlas Writer", library.BookScopeAuthor, LibraryDefaultOrder)
		source.reply(t, matchWorkflowReply{books: groupEntries})
		applyFilter := receiveLibraryScreenEvent(t, callbacks)
		applyFilter()
		requireWorkflowBooks(t, screen.Results.Books, groupEntries, "group filter")
		wantGroup := expectedBookLabels(t, "title", library.BookScopeAll, groupEntries)
		requireWorkflowLabels(t, screen.Results.BookLabels, wantGroup, "group filter")
		for index, label := range screen.Results.BookLabels {
			if len(label.Matches) == 0 {
				t.Errorf("group all-field label %d = %+v, want title match across searchable fields", index, label)
			}
			for _, text := range bookLabelHighlightTexts(label) {
				if text != "Title" {
					t.Errorf("group label %q highlight = %q, want Title", label.Text, text)
				}
			}
		}

		screen.ApplySortOrder(library.BookOrderTitle, enqueue)
		source.expectGroupCall(t, "title", "Atlas Writer", library.BookScopeAuthor, library.BookOrderTitle)
		source.reply(t, matchWorkflowReply{books: groupEntries})
		applyTitleOrder := receiveLibraryScreenEvent(t, callbacks)

		screen.ApplySortOrder(library.BookOrderSeries, enqueue)
		source.expectGroupCall(t, "title", "Atlas Writer", library.BookScopeAuthor, library.BookOrderSeries)
		source.reply(t, matchWorkflowReply{books: []library.Entry{groupEntries[1], groupEntries[0]}})
		applySeriesOrder := receiveLibraryScreenEvent(t, callbacks)

		applyTitleOrder()
		if !screen.Pending || len(screen.Results.Books) != 0 || len(screen.Results.BookLabels) != 0 {
			t.Fatalf("stale group sort changed pending=%t results=%+v", screen.Pending, screen.Results)
		}
		applySeriesOrder()
		finalEntries := []library.Entry{groupEntries[1], groupEntries[0]}
		requireWorkflowBooks(t, screen.Results.Books, finalEntries, "group resort")
		wantFinal := expectedBookLabels(t, "title", library.BookScopeAll, finalEntries)
		requireWorkflowLabels(t, screen.Results.BookLabels, wantFinal, "group resort")
		for index, label := range wantFinal {
			if len(label.Matches) == 0 {
				t.Errorf("resorted group label %d = %+v, want match highlights", index, label)
			}
			for _, text := range bookLabelHighlightTexts(label) {
				if text != "Title" {
					t.Errorf("resorted group label %q highlight = %q, want Title", label.Text, text)
				}
			}
		}

		applyTitleOrder()
		requireWorkflowBooks(t, screen.Results.Books, finalEntries, "group after stale title callback")
		if screen.Group == nil || screen.Group.Name != "Atlas Writer" ||
			screen.Group.Scope != library.BookScopeAuthor || screen.Mode != LibrarySearchAll || screen.Query != "title" {
			t.Fatalf("group state after resort: group=%+v mode=%v query=%q", screen.Group, screen.Mode, screen.Query)
		}
		requireWorkflowLabels(t, screen.Results.BookLabels, wantFinal, "group after stale title callback")

		if !reflect.DeepEqual(finalEntries, screen.Results.Books) {
			t.Errorf("final group books = %+v, want %+v", screen.Results.Books, finalEntries)
		}
	})
}
