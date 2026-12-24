package reader_test

import (
	"strings"
	"testing"

	"ader/internal/book"
	"ader/internal/history"
	"ader/internal/tts"
	"ader/internal/tui/reader"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
)

func bookmarkReader(blocks ...book.Block) (*reader.ReaderPresenter, ui.Theme) {
	theme := ui.Theme{FocusColor: gocui.ColorGreen}
	r := &reader.ReaderPresenter{Width: 40, Height: 20}
	r.SetBook(&book.Book{Contents: blocks}, history.Position{})
	r.Reflow(theme)
	return r, theme
}

func TestBookmarkShortenedBook(t *testing.T) {
	r, _ := bookmarkReader(book.Block{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "abc"}}})
	r.SetBookmarks([]history.Bookmark{{Start: 5, End: 8}})
	if got := new(reader.ReaderView).PageText(r, 1, r.PageWidth, reader.Presentation{}); got != "abc" {
		t.Fatalf("shortened book = %q", got)
	}
}

func TestBookmarkFinalImage(t *testing.T) {
	r, theme := bookmarkReader(
		book.Block{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "Before"}}},
		book.Block{Kind: book.Paragraph, Inlines: []book.Inline{{Kind: book.Image, Text: "Map", ResourceID: "figure"}}},
	)
	r.SelectionInput(reader.StartSelection, false, theme)
	r.SelectionInput(reader.SelectionDown, true, theme)
	r.SelectionInput(reader.SelectionRight, true, theme)
	mark, ok := r.SelectedBookmark(theme)
	if !ok || mark != (history.Bookmark{Start: 0, End: 6}) {
		t.Fatalf("through image = %+v, %v", mark, ok)
	}
	r.AddBookmark(mark, theme)
	if got := r.Selection(theme); got != (reader.SelectionState{Active: true, Page: 1, Column: 6}) {
		t.Fatalf("saved end = %+v", got)
	}
	r.SelectionInput(reader.SelectionLeft, true, theme)
	if got := r.Selection(theme); got.Text != "e" {
		t.Fatalf("after Shift+Left = %+v", got)
	}
	r.SelectionInput(reader.SelectionDown, false, theme)
	r.SelectionInput(reader.SelectionLineStart, false, theme)
	r.SelectionInput(reader.SelectionLineEnd, true, theme)
	if _, ok := r.SelectedBookmark(theme); ok {
		t.Fatal("image label alone was bookmarkable")
	}
}

func TestBookmarkCenteredSourceSpaces(t *testing.T) {
	r, theme := bookmarkReader(book.Block{Kind: book.TitlePage, Children: []book.Block{
		{Kind: book.Preformatted, Inlines: []book.Inline{{Text: "A"}, {Kind: book.LineBreak}, {Text: "  B"}}},
	}})
	theme.BookTitle.Alignment = ui.AlignCenter
	r.Reflow(theme)
	r.SelectionInput(reader.StartSelection, false, theme)
	r.SelectionInput(reader.SelectionDown, true, theme)
	r.SelectionInput(reader.SelectionLineEnd, true, theme)
	mark, ok := r.SelectedBookmark(theme)
	if !ok || mark != (history.Bookmark{Start: 0, End: 5}) {
		t.Fatalf("selected = %+v, %v", mark, ok)
	}
	r.SetBookmarks([]history.Bookmark{mark})
	r.SelectionInput(reader.EndSelection, false, theme)
	got := new(reader.ReaderView).PageText(r, 1, r.PageWidth, reader.Presentation{})
	want := strings.Repeat(" ", 17) + ui.AnsiText("A", gocui.ColorGreen|gocui.AttrItalic) + "\n" + strings.Repeat(" ", 16) + ui.AnsiText("  B", gocui.ColorGreen|gocui.AttrItalic)
	if got != want {
		t.Fatalf("paint = %q, want %q", got, want)
	}
}

func TestBookmarkExpandedTab(t *testing.T) {
	r, theme := bookmarkReader(book.Block{Kind: book.Preformatted, Inlines: []book.Inline{
		{Text: "A\tB"}, {Kind: book.Subscript}, {Text: "2"}, {Kind: book.ScriptEnd}, {Kind: book.Image, Text: "Map"}, {Text: "Z"},
	}})
	r.SelectionInput(reader.StartSelection, false, theme)
	r.SelectionInput(reader.SelectionLineEnd, true, theme)
	mark, ok := r.SelectedBookmark(theme)
	if !ok || mark != (history.Bookmark{Start: 0, End: 5}) {
		t.Fatalf("selected = %+v, %v", mark, ok)
	}
	r.SetBookmarks([]history.Bookmark{mark})
	r.SelectionInput(reader.EndSelection, false, theme)
	got := new(reader.ReaderView).PageText(r, 1, r.PageWidth, reader.Presentation{})
	style := gocui.ColorGreen | gocui.AttrItalic
	want := "   " + ui.AnsiText("A       B", style) + "_{" + ui.AnsiText("2", style) + "}[Map]" + ui.AnsiText("Z", style)
	if got != want {
		t.Fatalf("paint = %q, want %q", got, want)
	}
}

func TestBookmarkRendering(t *testing.T) {
	r, theme := bookmarkReader(book.Block{Kind: book.Paragraph, Inlines: []book.Inline{
		{Text: "A "}, {Text: "go", Strong: true}, {Text: " se abcdefghijklmnop"},
	}})
	theme.Paragraph.Alignment = ui.AlignJustify
	r.Spread, r.Width, r.Height = true, 28, 5
	r.Reflow(theme)
	r.SelectionInput(reader.StartSelection, false, theme)
	if _, ok := r.SelectedBookmark(theme); ok {
		t.Fatal("empty selection")
	}
	r.SelectionInput(reader.SelectionRight, false, theme)
	r.SelectionInput(reader.SelectionRight, true, theme)
	if _, ok := r.SelectedBookmark(theme); ok {
		t.Fatal("whitespace selection")
	}
	r.SelectionInput(reader.SelectionParagraphEnd, true, theme)
	mark, ok := r.SelectedBookmark(theme)
	if !ok || mark != (history.Bookmark{Start: 1, End: 24}) {
		t.Fatalf("range = %v, %v", mark, ok)
	}
	r.SetBookmarks([]history.Bookmark{mark})
	view := new(reader.ReaderView)
	presentation := reader.Presentation{SpeechActive: true, Speech: tts.Span{Start: 2, End: 4}, SpeechStyle: gocui.AttrUnderline}
	style := theme.FocusColor | gocui.AttrItalic | gocui.AttrReverse
	want := "A" + ui.AnsiText("    ", style) + ui.AnsiText("go", style|gocui.AttrBold|gocui.AttrUnderline) + ui.AnsiText("   se", style)
	if got := view.PageText(r, 1, 12, presentation); got != want {
		t.Fatalf("left = %q, want %q", got, want)
	}
	if got := view.PageText(r, 2, 12, presentation); got != ui.AnsiText("abcdefghijkl", style) {
		t.Fatalf("right = %q", got)
	}

	r, theme = bookmarkReader(book.Block{Kind: book.ChapterTitle, Children: []book.Block{
		{Kind: book.Heading, Inlines: []book.Inline{{Text: "ſe\u0301 Ж"}}},
	}})
	theme.Chapter = ui.ChapterStyle{Uppercase: true, Prefix: "[", Suffix: "]", Color: gocui.ColorRed | gocui.AttrBold}
	r.Reflow(theme)
	r.SelectionInput(reader.StartSelection, false, theme)
	r.SelectionInput(reader.SelectionLineEnd, true, theme)
	mark, ok = r.SelectedBookmark(theme)
	if !ok || mark != (history.Bookmark{Start: 0, End: 8}) {
		t.Fatalf("chapter range = %v, %v", mark, ok)
	}
	r.SetBookmarks([]history.Bookmark{mark})
	r.SelectionInput(reader.EndSelection, false, theme)
	want = ui.AnsiText("[", theme.Chapter.Color) + ui.AnsiText("SE\u0301 Ж", theme.FocusColor|gocui.AttrBold|gocui.AttrItalic) + ui.AnsiText("]", theme.Chapter.Color)
	if got := view.PageText(r, 1, r.PageWidth, reader.Presentation{}); got != want {
		t.Fatalf("chapter = %q, want %q", got, want)
	}
}

func TestBookmarkRepeatedSpaces(t *testing.T) {
	r, theme := bookmarkReader(book.Block{Kind: book.Preformatted, Inlines: []book.Inline{{Text: "A   B"}}})
	r.SelectionInput(reader.StartSelection, false, theme)
	for i := 0; i < 2; i++ {
		r.SelectionInput(reader.SelectionRight, false, theme)
	}
	r.SelectionInput(reader.SelectionLineEnd, true, theme)
	mark, ok := r.SelectedBookmark(theme)
	if !ok || mark != (history.Bookmark{Start: 2, End: 5}) {
		t.Fatalf("range = %v, %v", mark, ok)
	}
	r.SetBookmarks([]history.Bookmark{mark})
	r.SelectionInput(reader.EndSelection, false, theme)
	want := "   A " + ui.AnsiText("  B", theme.FocusColor|gocui.AttrItalic)
	if got := new(reader.ReaderView).PageText(r, 1, r.PageWidth, reader.Presentation{}); got != want {
		t.Fatalf("paint = %q, want %q", got, want)
	}
}

func TestBookmarkStartPage(t *testing.T) {
	r, theme := bookmarkReader(book.Block{Kind: book.Preformatted, Inlines: []book.Inline{{Text: "A           B"}}})
	r.SetBookmarks([]history.Bookmark{{Start: 12, End: 13}})
	r.Paginate(12, 1, 1, theme)
	if entry := r.BookmarkPassages()[0]; entry.Page != 3 || entry.Position != (history.Position{Offset: 2, Row: 1}) {
		t.Fatalf("preformatted passage = %+v", entry)
	}
	r.Paginate(40, 1, 1, theme)
	if entry := r.BookmarkPassages()[0]; entry.Page != 1 || entry.Position != (history.Position{Offset: 2}) {
		t.Fatalf("reflowed passage = %+v", entry)
	}
	r, theme = bookmarkReader(book.Block{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "A"}, {Kind: book.Image, Text: "Map"}, {Text: "B"}}})
	r.SetBookmarks([]history.Bookmark{{Start: 1, End: 2}})
	r.Paginate(6, 1, 1, theme)
	if entry := r.BookmarkPassages()[0]; entry.Page != 2 || entry.Position != (history.Position{Offset: 6}) {
		t.Fatalf("passage after image = %+v", entry)
	}
}

func TestBookmarkStartAtWrap(t *testing.T) {
	for _, tc := range []struct {
		name   string
		blocks []book.Block
		prefix string
	}{
		{"omitted space", []book.Block{{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "A two"}}}}, " "},
		{"source newline", []book.Block{{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "A"}}}, {Kind: book.Paragraph, Inlines: []book.Inline{{Text: "two"}}}}, "\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, theme := bookmarkReader(tc.blocks...)
			r.SelectionInput(reader.StartSelection, false, theme)
			r.SelectionInput(reader.SelectionRight, false, theme)
			r.SelectionInput(reader.SelectionRight, true, theme)
			r.SelectionInput(reader.SelectionLineEnd, true, theme)
			mark, ok := r.SelectedBookmark(theme)
			if !ok || mark != (history.Bookmark{Start: 1, End: 5}) {
				t.Fatalf("range = %v, %v", mark, ok)
			}
			r.SelectionInput(reader.EndSelection, false, theme)
			r.SetBookmarks([]history.Bookmark{mark})
			r.Paginate(3, 1, 1, theme)
			entry := r.BookmarkPassages()[0]
			if entry.Page != 2 || entry.Position != (history.Position{Offset: 2}) || entry.Range != mark || entry.Text != tc.prefix+"two" {
				t.Fatalf("reflowed passage = %+v", entry)
			}
			if err := r.SetReadingPage(entry.Page, entry.Position); err != nil {
				t.Fatal(err)
			}
			if got := r.ReadingRows(r.CurrentPage, 3); len(got) != 1 || got[0] != "two" {
				t.Fatalf("jump = %q", got)
			}
			r.Paginate(40, 1, 1, theme)
			if got := r.BookmarkPassages()[0]; got.Range != mark || got.Text != tc.prefix+"two" {
				t.Fatalf("range after reflow = %+v", got)
			}
		})
	}
}

func TestBookmarkStartAfterWrappedImage(t *testing.T) {
	r, theme := bookmarkReader(book.Block{Kind: book.Paragraph, Inlines: []book.Inline{
		{Text: "A "}, {Kind: book.Image, Text: "Map"}, {Text: "two"},
	}})
	r.SelectionInput(reader.StartSelection, false, theme)
	r.SelectionInput(reader.SelectionRight, false, theme)
	r.SelectionInput(reader.SelectionLineEnd, true, theme)
	mark, ok := r.SelectedBookmark(theme)
	if !ok || mark != (history.Bookmark{Start: 1, End: 5}) {
		t.Fatalf("range = %v, %v", mark, ok)
	}
	r.SelectionInput(reader.EndSelection, false, theme)
	r.SetBookmarks([]history.Bookmark{mark})
	r.Paginate(5, 1, 1, theme)
	view := new(reader.ReaderView)
	if got := view.PageText(r, 2, 5, reader.Presentation{}); got != "[Map]" {
		t.Fatalf("image page = %q", got)
	}
	entry := r.BookmarkPassages()[0]
	if entry.Range != mark || entry.Text != " two" || entry.Page != 3 || entry.Position != (history.Position{Offset: 7}) {
		t.Fatalf("passage after reflow = %+v", entry)
	}
	if err := r.SetReadingPage(entry.Page, entry.Position); err != nil {
		t.Fatal(err)
	}
	if got := view.PageText(r, r.CurrentPage, 5, reader.Presentation{}); got != ui.AnsiText("two", theme.FocusColor|gocui.AttrItalic) {
		t.Fatalf("jump = %q", got)
	}
}

func TestBookmarkEndAtWrap(t *testing.T) {
	r, theme := bookmarkReader(book.Block{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "A two"}}})
	r.Width, r.Height = 7, 5
	r.Reflow(theme)
	r.SelectionInput(reader.StartSelection, false, theme)
	r.SelectionInput(reader.SelectionLineEnd, true, theme)
	r.SelectionInput(reader.SelectionRight, true, theme)
	mark, ok := r.SelectedBookmark(theme)
	if !ok || mark != (history.Bookmark{Start: 0, End: 2}) {
		t.Fatalf("saved = %v, %v", mark, ok)
	}
	r.AddBookmark(mark, theme)
	if got := r.Selection(theme); got != (reader.SelectionState{Active: true, Page: 2}) {
		t.Fatalf("caret = %+v", got)
	}
}

func TestBookmarkDecorativeEnd(t *testing.T) {
	const (
		right = reader.SelectionRight
		down  = reader.SelectionDown
		up    = reader.SelectionUp
		lock  = reader.ToggleSelectionShift
	)
	for _, tc := range []struct {
		name    string
		blocks  []book.Block
		actions []reader.SelectionAction
		column  int
		want    string
	}{
		{
			"inline label",
			[]book.Block{{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "Before"}, {Kind: book.Image, Text: "Map"}, {Text: "after"}}}},
			[]reader.SelectionAction{lock, right, right, right, right, right, right, right}, 6, "e",
		},
		{
			"heading suffix",
			[]book.Block{{Kind: book.ChapterTitle, Children: []book.Block{{Kind: book.Heading, Inlines: []book.Inline{{Text: "Before"}}}}}},
			[]reader.SelectionAction{right, lock, reader.SelectionLineEnd}, 7, "E",
		},
		{
			"reverse across pages",
			[]book.Block{{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "Before"}}}, {Kind: book.Paragraph, Inlines: []book.Inline{{Kind: book.Image, Text: "Map"}}}},
			[]reader.SelectionAction{down, right, lock, up, reader.SelectionLineStart}, 6, "e",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, theme := bookmarkReader(tc.blocks...)
			theme.Chapter = ui.ChapterStyle{Prefix: "[", Suffix: "]", Uppercase: true}
			r.Height = 5
			r.Reflow(theme)
			r.SelectionInput(reader.StartSelection, false, theme)
			for _, action := range tc.actions {
				r.SelectionInput(action, false, theme)
			}
			mark, ok := r.SelectedBookmark(theme)
			if !ok || mark != (history.Bookmark{Start: 0, End: 6}) {
				t.Fatalf("saved = %v, %v", mark, ok)
			}
			r.AddBookmark(mark, theme)
			if got := r.Selection(theme); got != (reader.SelectionState{Active: true, Page: 1, Column: tc.column}) {
				t.Fatalf("caret = %+v", got)
			}
			r.SelectionInput(reader.SelectionLeft, true, theme)
			if got := r.Selection(theme); got.Text != tc.want {
				t.Fatalf("after Shift+Left = %+v", got)
			}
		})
	}
}

func TestBookmarkEndAtMidwordWrap(t *testing.T) {
	r, theme := bookmarkReader(book.Block{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "abcd"}}})
	r.Width, r.Height = 7, 5
	r.Reflow(theme)
	r.SelectionInput(reader.StartSelection, false, theme)
	r.SelectionInput(reader.SelectionLineEnd, true, theme)
	r.SelectionInput(reader.SelectionRight, true, theme)
	mark, ok := r.SelectedBookmark(theme)
	if !ok || mark != (history.Bookmark{Start: 0, End: 3}) {
		t.Fatalf("saved = %v, %v", mark, ok)
	}
	r.AddBookmark(mark, theme)
	if got := r.Selection(theme); got != (reader.SelectionState{Active: true, Page: 2}) {
		t.Fatalf("caret = %+v", got)
	}
}
