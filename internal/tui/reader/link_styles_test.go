package reader_test

import (
	"fmt"
	"image"
	"slices"
	"strings"
	"testing"

	"ader/internal/book"
	"ader/internal/history"
	"ader/internal/tts"
	"ader/internal/tui/reader"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
)

func TestLinkAppearance(t *testing.T) {
	var r reader.ReaderPresenter
	r.SetBook(&book.Book{Contents: []book.Block{
		{Kind: book.Paragraph, Inlines: []book.Inline{
			{Text: "See "}, {Text: "[1]", Link: "#one"}, {Text: " or "},
			{Text: "here", Link: "#two", Strong: true}, {Text: ". "},
			{Text: "Web", Link: "https://example.org/"}, {Text: " [3]"},
		}},
		{ID: "one", Inlines: []book.Inline{{Text: "Note."}}},
	}}, history.Position{})
	var view reader.ReaderView
	for _, tc := range []struct {
		id   string
		blue uint8
	}{{"gruvbox-dark", 75}, {"gruvbox-light", 25}} {
		theme := ui.Themes[ui.ThemeIndexForID(tc.id)]
		r.Paginate(42, 8, 1, theme)
		style := ui.Xterm(tc.blue) | gocui.AttrUnderline
		want := "  See " + ui.AnsiText("[1]", style) + " or " +
			ui.AnsiText("here", style|gocui.AttrBold) + ". Web [3]"
		got := view.PageText(&r, 1, 42, reader.Presentation{})
		if !strings.HasPrefix(got, want+"\n") {
			t.Errorf("%s page = %q, want first row %q", tc.id, got, want)
		}
	}
	if got := reader.BuildSearchSource(r.SourceLines).Text; got != "See [1] or here. Web [3]\nNote." {
		t.Fatalf("source = %q", got)
	}
}

func TestLinkActiveAppearance(t *testing.T) {
	r := reader.ReaderPresenter{Width: 80, Height: 24, Spread: true}
	r.SetBook(&book.Book{Contents: []book.Block{
		{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "[1]", Link: "#one", Strong: true}, {Text: "[2]", Link: "#two", Strong: true}}},
	}}, history.Position{})
	var view reader.ReaderView
	for _, tc := range []struct {
		id   string
		blue uint8
	}{{"gruvbox-dark", 75}, {"gruvbox-light", 25}} {
		theme := ui.Themes[ui.ThemeIndexForID(tc.id)]
		r.Reflow(theme)
		visible := r.VisibleLinks()
		if len(visible) != 2 {
			t.Fatalf("links = %+v", visible)
		}
		p := reader.Presentation{Link: visible[0].Range}
		style := gocui.AttrBold | gocui.AttrUnderline
		second := ui.AnsiText("[2]", ui.Xterm(tc.blue)|style)
		want := "  " + fmt.Sprintf("\x1b[48;5;%dm", tc.blue) + ui.AnsiText("[1]", theme.PageBackground|style) + "\x1b[0m" + second
		if got := view.PageText(&r, 1, 36, p); got != want {
			t.Errorf("%s selected = %q, want %q", tc.id, got, want)
		}
		r.SetBookmarks([]history.Bookmark{{Start: 0, End: 3}})
		want = "  " + fmt.Sprintf("\x1b[48;5;%dm", tc.blue) + ui.AnsiText("[1]", theme.PageBackground|style|gocui.AttrItalic) + "\x1b[0m" + second
		if got := view.PageText(&r, 1, 36, p); got != want {
			t.Errorf("%s bookmarked = %q, want %q", tc.id, got, want)
		}
		r.SetBookmarks(nil)
	}
}

func TestLinkGeometry(t *testing.T) {
	r := reader.ReaderPresenter{Width: 28, Height: 7, Spread: true}
	r.SetBook(&book.Book{Contents: []book.Block{
		{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "A "}, {Text: "go se", Link: "#one"}, {Text: " abcdefghijklmnop"}}},
		{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "界"}, {Text: "next", Link: "#two"}}},
	}}, history.Position{})
	theme := ui.Theme{Paragraph: ui.ParagraphStyle{Alignment: ui.AlignJustify}}
	r.Reflow(theme)
	visible := r.VisibleLinks()
	if len(visible) != 2 {
		t.Fatalf("links = %+v", visible)
	}
	for i, want := range []image.Rectangle{image.Rect(6, 1, 13, 2), image.Rect(17, 1, 21, 2)} {
		if got := r.LinkCells(visible[i].Range); !slices.Equal(got, []image.Rectangle{want}) {
			t.Errorf("link %d = %v, want %v", i, got, want)
		}
	}
}

func TestLinkClippedLabel(t *testing.T) {
	r := reader.ReaderPresenter{Width: 20, Height: 7, Spread: true}
	r.SetBook(&book.Book{Contents: []book.Block{
		{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "a" + strings.Repeat("\u0301", 12), Link: "#one"}, {Text: " "}, {Text: "next", Link: "#two"}}},
	}}, history.Position{})
	r.Reflow(ui.Themes[ui.ThemeIndexForID("gruvbox-dark")])
	if got := r.ReadingRows(1, 6); len(got) == 0 || got[0] != "" {
		t.Fatalf("overwide row = %q", got)
	}
	if got := r.VisibleLinks(); len(got) != 1 || got[0].Label != "next" {
		t.Fatalf("visible links = %+v", got)
	}
}

func TestLinkJustifiedSpacing(t *testing.T) {
	var r reader.ReaderPresenter
	r.SetBook(&book.Book{Contents: []book.Block{
		{Kind: book.Paragraph, Inlines: []book.Inline{
			{Text: "A "}, {Text: "go se", Link: "#one"}, {Text: " abcdefghijklmnop"},
		}},
	}}, history.Position{})
	theme := ui.Theme{Paragraph: ui.ParagraphStyle{Alignment: ui.AlignJustify}}
	r.Paginate(12, 1, 1, theme)
	var view reader.ReaderView
	want := "A    " + ui.AnsiText("go   se", ui.Xterm(75)|gocui.AttrUnderline)
	if got := view.PageText(&r, 1, 12, reader.Presentation{}); got != want {
		t.Fatalf("justified link = %q, want %q", got, want)
	}
}

func TestLinkOverlappingHighlights(t *testing.T) {
	var r reader.ReaderPresenter
	r.SetBook(&book.Book{Contents: []book.Block{
		{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "go", Link: "#note", Emphasis: true}, {Text: " now"}}},
	}}, history.Position{})
	theme := ui.Themes[ui.ThemeIndexForID("gruvbox-dark")]
	r.Paginate(30, 8, 1, theme)
	var view reader.ReaderView
	style := ui.Xterm(75) | gocui.AttrUnderline | gocui.AttrItalic
	mark := history.Bookmark{Start: 0, End: 2}
	r.SetBookmarks([]history.Bookmark{mark})
	if got, want := view.PageText(&r, 1, 30, reader.Presentation{}), "  "+ui.AnsiText("go", theme.FocusColor|gocui.AttrItalic|gocui.AttrUnderline)+" now"; got != want {
		t.Fatalf("bookmarked link = %q, want %q", got, want)
	}
	r.SetBookmarks(nil)
	for _, p := range []reader.Presentation{
		{SpeechActive: true, Speech: tts.Span{Start: 0, End: 2}},
		{PreviewPage: 1, Match: mark},
	} {
		if got, want := view.PageText(&r, 1, 30, p), "  "+ui.AnsiText("go", style|gocui.AttrReverse)+" now"; got != want {
			t.Fatalf("highlighted link = %q, want %q", got, want)
		}
	}
}
