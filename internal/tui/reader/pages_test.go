package reader

import (
	"ader/internal/tui/ui"
	"strings"
	"testing"

	"ader/internal/book"
	"ader/internal/history"

	"github.com/jroimartin/gocui"
)

func TestPaginateAndResize(t *testing.T) {
	r := ReaderPresenter{SourceLines: []SourceLine{{Text: "раз два"}, {Text: "три четыре"}, {}, {Text: "пять"}}}
	r.Paginate(4, 2, 2, ui.Theme{})
	if testPageText(&r, 1, r.PageWidth) != "раз\nдва" || testPageText(&r, 2, r.PageWidth) != "три\nчеты" || testPageText(&r, 3, r.PageWidth) != "ре\n" || testPageText(&r, 4, r.PageWidth) != "пять" {
		t.Fatalf("unexpected wrapped lines: %+v", r.Lines)
	}
	if err := r.SetReadingPage(2, r.PagePosition(2)); err != nil {
		t.Fatal(err)
	}
	r.Paginate(10, 1, 1, ui.Theme{})
	if testPageText(&r, r.CurrentPage, r.PageWidth) != "три четыре" {
		t.Fatalf("lost reading position on resize: %q", testPageText(&r, r.CurrentPage, r.PageWidth))
	}
}

func TestWrapKeepsSelectionGraphemesIntact(t *testing.T) {
	for _, tc := range []struct {
		name, text            string
		first, second         string
		width, boundaryColumn int
		chapter               bool
	}{
		{"combining mark", "abce\u0301z", "abc", "e\u0301z", 4, 2, false},
		{"space with combining mark", "ab \u0301c", "ab", " \u0301c", 3, 2, false},
		{"wide joined emoji", "ab👩‍💻z", "ab", "👩‍💻z", 6, 5, false},
		{"joined emoji in chapter", "ab👩‍💻z", "ab", "👩‍💻z", 8, 5, true},
		{"space with combining mark in chapter", "ab \u0301c", "ab", " \u0301c", 4, 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := ReaderPresenter{SourceLines: []SourceLine{{Text: tc.text, Chapter: tc.chapter, ChapterStart: tc.chapter}}}
			r.Paginate(tc.width, 1, 1, ui.Theme{})
			if r.TotalPages != 2 || r.Lines[0].Text != tc.first || r.Lines[1].Text != tc.second {
				t.Fatalf("wrap at %d cells: got %+v, want %q followed by %q", tc.width, r.Lines, tc.first, tc.second)
			}
			if got := r.PagePosition(2).Offset; got != len(tc.first) {
				t.Fatalf("second page offset = %d, want %d", got, len(tc.first))
			}
			stops := SelectionStops(r.Lines[1].Text, tc.width)
			want := SelectionStop{Offset: len(tc.second) - len("z"), Column: tc.boundaryColumn}
			if len(stops) != 3 || stops[1] != want {
				t.Fatalf("second page stops = %v, want one step over the entire first cluster to %+v", stops, want)
			}
		})
	}
}

func TestJustificationDoesNotSplitSpaceAndCombiningMark(t *testing.T) {
	r := ReaderPresenter{SourceLines: []SourceLine{{Text: "ab \u0301c d long", Paragraph: true}}}
	r.Paginate(8, 2, 1, ui.Theme{Paragraph: ui.ParagraphStyle{Alignment: ui.AlignJustify}})
	if got := testPageText(&r, 1, 8); got != "ab \u0301c  d\nlong" {
		t.Fatalf("justified page = %q, want expansion only at the standalone space", got)
	}
}

func TestPageClipsOverwideGraphemeWithoutSplittingIt(t *testing.T) {
	const cluster = "e\u0301"
	for _, tc := range []struct {
		name, second string
		role         TitleRole
		width        int
		theme        ui.Theme
	}{
		{name: "one-cell page", second: "z", width: 1},
		{
			name: "right title indent", second: "z", role: BookTitleText, width: 4,
			theme: ui.Theme{BookTitle: ui.TitleStyle{Indent: 3, Alignment: ui.AlignRight}},
		},
		{
			name: "left author indent", second: "   z", role: AuthorText, width: 4,
			theme: ui.Theme{Author: ui.TitleStyle{Indent: 3, Alignment: ui.AlignLeft}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := ReaderPresenter{SourceLines: []SourceLine{{Text: cluster + "z", TitleRole: tc.role}}}
			r.Paginate(tc.width, 1, 1, tc.theme)
			first, second := testPageText(&r, 1, tc.width), testPageText(&r, 2, tc.width)
			if r.TotalPages != 2 || strings.TrimSpace(first) != "" || second != tc.second {
				t.Fatalf("want a blank clipped row followed by %q, got %d pages: %q, %q",
					tc.second, r.TotalPages, first, second)
			}
			text := r.ReadingRowText(r.Lines[0], tc.width)
			if stops := SelectionStops(text, tc.width); len(stops) != 0 {
				t.Fatalf("clipped cluster must not be selectable, got stops %v", stops)
			}
			if got := r.PagePosition(2).Offset; got != len(cluster) {
				t.Fatalf("following page offset = %d, want %d", got, len(cluster))
			}
		})
	}
}

func TestChapterClipsUppercasedGraphemeAsOneUnit(t *testing.T) {
	const cluster = "α\u0345"
	r := ReaderPresenter{SourceLines: []SourceLine{{Text: cluster + "z", Chapter: true, ChapterStart: true}}}
	r.Paginate(1, 1, 1, ui.Theme{Chapter: ui.ChapterStyle{Uppercase: true}})
	first, second := testPageText(&r, 1, 1), testPageText(&r, 2, 1)
	if r.TotalPages != 2 || first != "" || second != "Z" {
		t.Fatalf("want a blank clipped row followed by Z, got %d pages: %q, %q", r.TotalPages, first, second)
	}
	text := r.ReadingRowText(r.Lines[0], 1)
	if stops := SelectionStops(text, 1); len(stops) != 0 {
		t.Fatalf("clipped heading cluster must not be selectable, got stops %v", stops)
	}
	if got := r.PagePosition(2).Offset; got != len(cluster) {
		t.Fatalf("following chapter row offset = %d, want %d", got, len(cluster))
	}
}

func TestParagraphSpacing(t *testing.T) {
	b := book.Book{Contents: []book.Block{
		{Inlines: []book.Inline{{Text: "one"}, {Kind: book.LineBreak}, {Text: "two"}}},
		{Inlines: []book.Inline{{Text: "three"}}},
	}}
	r := ReaderPresenter{SourceLines: ReadingLines(&b)}
	r.Paginate(10, 3, 1, ui.Theme{ParagraphSpacing: 1})
	if testPageText(&r, 1, r.PageWidth) != "one\ntwo\n" || testPageText(&r, 2, r.PageWidth) != "three" {
		t.Fatalf("unexpected pages: %+v", r.Lines)
	}
	if err := r.SetReadingPage(2, r.PagePosition(2)); err != nil {
		t.Fatal(err)
	}
	r.Paginate(10, 3, 1, ui.Theme{})
	if r.TotalPages != 1 || testPageText(&r, r.CurrentPage, r.PageWidth) != "one\ntwo\nthree" {
		t.Fatalf("unexpected pages after spacing change: %+v", r.Lines)
	}
}

func TestRestorePositionInsideWrappedTitle(t *testing.T) {
	source := []SourceLine{{Text: "ſиний цвет", Chapter: true, ChapterStart: true, ChapterEnd: true}}
	theme := ui.Theme{Chapter: ui.ChapterStyle{Uppercase: true, Prefix: "["}}
	var saved history.Position
	var progress float64
	r := ReaderPresenter{SourceLines: source, TextLength: len(source[0].Text), SavePosition: func(position history.Position, percent float64) error {
		saved = position
		progress = percent
		return nil
	}}
	r.Paginate(7, 1, 1, theme)
	if err := r.SetReadingPage(2, r.PagePosition(2)); err != nil {
		t.Fatal(err)
	}
	if want := (history.Position{Offset: len("ſиний ")}); saved != want {
		t.Fatalf("saved position = %+v, want %+v", saved, want)
	}
	if progress != 100 {
		t.Fatalf("saved progress on the last page = %v, want 100", progress)
	}

	reopened := ReaderPresenter{SourceLines: source, Position: saved}
	reopened.Paginate(20, 1, 1, theme)
	if reopened.CurrentPage != 1 {
		t.Fatalf("page at wider size = %d, want 1", reopened.CurrentPage)
	}
	reopened.Paginate(7, 1, 1, theme)
	if reopened.CurrentPage != 2 || reopened.Position != saved {
		t.Fatalf("after returning to original size, page = %d, position = %+v", reopened.CurrentPage, reopened.Position)
	}
}

func TestParagraphAndSubheadingIndent(t *testing.T) {
	b := book.Book{Contents: []book.Block{
		{Kind: book.Heading, Inlines: []book.Inline{{Text: "Top Main"}, {Kind: book.LineBreak}, {Text: "More"}}},
		{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "one two"}, {Kind: book.LineBreak}, {Text: "three"}}},
	}}
	r := ReaderPresenter{SourceLines: ReadingLines(&b)}
	r.Paginate(7, 6, 1, ui.Theme{ParagraphIndent: 4})
	if got := testPageText(&r, 1, r.PageWidth); got != "    Top\nMain\nMore\n    one\ntwo\nthree" {
		t.Fatalf("indented page = %q", got)
	}
	r.Paginate(12, 6, 1, ui.Theme{})
	if got := testPageText(&r, 1, r.PageWidth); got != "Top Main\nMore\none two\nthree" {
		t.Fatalf("page without indent = %q", got)
	}
}

func TestChapterTitle(t *testing.T) {
	b := book.Book{Contents: []book.Block{
		{Kind: book.ChapterTitle, Children: []book.Block{{Kind: book.Heading, Inlines: []book.Inline{{Text: "Глава I"}}}}},
		{Inlines: []book.Inline{{Text: "Текст"}}},
	}}
	r := ReaderPresenter{SourceLines: ReadingLines(&b)}
	style := ui.Theme{Chapter: ui.Themes[ui.ThemeIndexForID(ui.DefaultThemeID)].Chapter}
	r.Paginate(24, 5, 1, style)
	if got := testPageText(&r, 1, 24); got != "\n\n\x1b[38;5;142;1m   --== ГЛАВА I ==--\x1b[0m\n\nТекст" {
		t.Fatalf("default chapter style: %q", got)
	}
	r.Paginate(21, 5, 1, style)
	if got := testPageText(&r, 1, 21); got != "\n\n\x1b[38;5;142;1m       ГЛАВА I\x1b[0m\n\nТекст" {
		t.Fatalf("chapter whose frame exceeds the limit: %q", got)
	}
	style.Chapter = ui.ChapterStyle{Alignment: ui.AlignRight, Prefix: "[", Suffix: "]"}
	r.Paginate(7, 5, 1, style)
	if got := testPageText(&r, 1, 7); got != "  Глава\n      I\nТекст" {
		t.Fatalf("wrapped chapter: %q", got)
	}
}

func TestChapterAtPageBoundary(t *testing.T) {
	r := ReaderPresenter{SourceLines: []SourceLine{
		{Text: "one"}, {Text: "two"},
		{Text: "Chapter II", Chapter: true, ChapterStart: true, ChapterEnd: true},
		{Text: "body", SpaceBefore: true},
	}}
	for _, tc := range []struct {
		width, height int
		want          []string
	}{
		{14, 3, []string{"one\ntwo", "Chapter II\n\nbody"}},
		{14, 4, []string{"one\ntwo", "Chapter II\n\nbody"}},
		{10, 4, []string{"one\ntwo", "Chapter\nII\n\nbody"}},
		{14, 5, []string{"one\ntwo\nChapter II\n\nbody"}},
		{14, 1, []string{"one", "two", "Chapter II", "body"}},
	} {
		r.Paginate(tc.width, tc.height, 2, ui.Theme{ParagraphSpacing: 1, Chapter: ui.ChapterStyle{SpaceBelow: 1}})
		if r.TotalPages != len(tc.want) {
			t.Fatalf("height %d: got %d pages, want %d", tc.height, r.TotalPages, len(tc.want))
		}
		for i, want := range tc.want {
			if got := testPageText(&r, i+1, tc.width); got != want {
				t.Fatalf("height %d, page %d: got %q, want %q", tc.height, i+1, got, want)
			}
		}
	}
}

func TestChapterMarginsMoveWithTitle(t *testing.T) {
	r := ReaderPresenter{SourceLines: []SourceLine{
		{Text: "Intro"},
		{Text: "Part", Chapter: true, ChapterStart: true, ChapterEnd: true, SpaceBefore: true},
		{Text: "Body", SpaceBefore: true},
	}}
	theme := ui.Theme{ParagraphSpacing: 3, Chapter: ui.ChapterStyle{SpaceAbove: 2, SpaceBelow: 1}}
	r.Paginate(20, 5, 2, theme)
	if r.TotalPages != 2 || testPageText(&r, 1, 20) != "Intro" || testPageText(&r, 2, 20) != "\n\nPart\n\nBody" {
		t.Fatalf("unexpected pages: %q / %q", testPageText(&r, 1, 20), testPageText(&r, 2, 20))
	}
	theme.Chapter = ui.ChapterStyle{}
	r.Paginate(20, 5, 2, theme)
	if got := testPageText(&r, 1, 20); got != "Intro\nPart\nBody" {
		t.Fatalf("unexpected page with zero chapter margins: %q", got)
	}
}

func TestChapterKeepsTextAfterExplicitBlankLine(t *testing.T) {
	r := ReaderPresenter{SourceLines: []SourceLine{
		{Text: "Intro"},
		{Text: "Part", Chapter: true, ChapterStart: true, ChapterEnd: true},
		{},
		{Text: "Body"},
	}}
	r.Paginate(20, 5, 1, ui.Theme{Chapter: ui.ChapterStyle{SpaceAbove: 2, SpaceBelow: 1}})
	if r.TotalPages != 2 || testPageText(&r, 1, 20) != "Intro" || testPageText(&r, 2, 20) != "\nPart\n\n\nBody" {
		t.Fatalf("unexpected pages: %q / %q", testPageText(&r, 1, 20), testPageText(&r, 2, 20))
	}
}

func TestParagraphAlignmentAndColor(t *testing.T) {
	b := book.Book{Contents: []book.Block{
		{Kind: book.Heading, Inlines: []book.Inline{{Text: "Title"}}},
		{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "а б в длинное"}, {Kind: book.LineBreak}, {Text: "г д"}}},
	}}
	r := ReaderPresenter{SourceLines: ReadingLines(&b)}
	theme := ui.Theme{ParagraphIndent: 2, Paragraph: ui.ParagraphStyle{Alignment: ui.AlignJustify}}
	r.Paginate(10, 2, 2, theme)
	if got := testPageText(&r, 1, 10); got != "  Title\n  а   б  в" {
		t.Fatalf("justified first line: %q", got)
	}
	if got := testPageText(&r, 2, 10); got != "длинное\nг д" {
		t.Fatalf("final lines: %q", got)
	}
	theme.Paragraph = ui.ParagraphStyle{Alignment: ui.AlignRight, Color: gocui.ColorRed}
	r.Paginate(10, 2, 2, theme)
	if got := testPageText(&r, 2, 10); got != "\x1b[38;5;1m   длинное\x1b[0m\n\x1b[38;5;1m       г д\x1b[0m" {
		t.Fatalf("right-aligned colored text: %q", got)
	}
}

func TestDialogueSpacing(t *testing.T) {
	for _, mark := range []string{"-", "–", "—"} {
		for _, tc := range []struct{ input, firstLine string }{
			{"   я тут длинное", " я   тут"},
			{"    привет длинное", " привет"},
			{"привет длинное", "привет"},
		} {
			b := book.Book{Contents: []book.Block{{Kind: book.Paragraph, Inlines: []book.Inline{{Text: mark + tc.input}}}}}
			r := ReaderPresenter{SourceLines: ReadingLines(&b)}
			r.Paginate(11, 1, 1, ui.Theme{ParagraphIndent: 2, Paragraph: ui.ParagraphStyle{Alignment: ui.AlignJustify}})
			if got, want := testPageText(&r, 1, 11), "  "+mark+tc.firstLine; got != want {
				t.Errorf("first line = %q, want %q", got, want)
			}
		}
	}
}

func TestBookTitleAndAuthor(t *testing.T) {
	b := book.Book{Authors: []string{"Emily Brontë"}, Title: "Wuthering Heights"}
	b.Contents = []book.Block{{Kind: book.TitlePage, Children: []book.Block{
		{Kind: book.Heading, Inlines: []book.Inline{{Text: "E. Brontë"}}},
		{Kind: book.Heading, Inlines: []book.Inline{{Text: b.Title}}},
	}}}
	r := ReaderPresenter{SourceLines: ReadingLines(&b)}
	if len(r.SourceLines) != 2 || r.SourceLines[0].Text != "E. Brontë" {
		t.Fatalf("printed title page: %+v", r.SourceLines)
	}
	b.Contents = nil
	r.SourceLines = ReadingLines(&b)
	theme := ui.Theme{Author: ui.TitleStyle{Indent: 3, Color: gocui.ColorRed, Alignment: ui.AlignRight}, BookTitle: ui.TitleStyle{Indent: 9, Alignment: ui.AlignCenter}}
	r.Paginate(20, 10, 1, theme)
	if got := testPageText(&r, 1, 20); got != "\x1b[38;5;1m     Emily Brontë\x1b[0m\n Wuthering Heights" {
		t.Fatalf("metadata title page: %q", got)
	}
	theme.Author = ui.TitleStyle{Alignment: ui.AlignLeft, Indent: 3}
	r.Paginate(9, 10, 1, theme)
	if got := testPageText(&r, 1, 9); !strings.HasPrefix(got, "   Emily\n   Brontë\n") {
		t.Fatalf("wrapped author: %q", got)
	}
}

func testPageText(r *ReaderPresenter, page, width int) string {
	var view ReaderView
	return view.PageText(r, page, width, Presentation{})
}
