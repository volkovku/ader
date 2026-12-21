package tui

import (
	"strings"
	"testing"

	"ader/internal/book"
	"ader/internal/history"

	"github.com/jroimartin/gocui"
)

func TestPaginateAndResize(t *testing.T) {
	r := reader{sourceLines: []sourceLine{{text: "раз два"}, {text: "три четыре"}, {}, {text: "пять"}}}
	r.paginate(4, 2, 2, Theme{})
	if r.pageText(1, r.pageWidth) != "раз\nдва" || r.pageText(2, r.pageWidth) != "три\nчеты" || r.pageText(3, r.pageWidth) != "ре\n" || r.pageText(4, r.pageWidth) != "пять" {
		t.Fatalf("unexpected wrapped lines: %+v", r.lines)
	}
	if err := r.goToPage(2, r.pagePosition(2)); err != nil {
		t.Fatal(err)
	}
	r.paginate(10, 1, 1, Theme{})
	if r.pageText(r.currentPage, r.pageWidth) != "три четыре" {
		t.Fatalf("lost reading position on resize: %q", r.pageText(r.currentPage, r.pageWidth))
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
			r := reader{sourceLines: []sourceLine{{text: tc.text, chapter: tc.chapter, chapterStart: tc.chapter}}}
			r.paginate(tc.width, 1, 1, Theme{})
			if r.totalPages != 2 || r.lines[0].text != tc.first || r.lines[1].text != tc.second {
				t.Fatalf("wrap at %d cells: got %+v, want %q followed by %q", tc.width, r.lines, tc.first, tc.second)
			}
			if got := r.pagePosition(2).Offset; got != len(tc.first) {
				t.Fatalf("second page offset = %d, want %d", got, len(tc.first))
			}
			stops := selectionStops(r.lines[1].text, tc.width)
			want := selectionStop{offset: len(tc.second) - len("z"), column: tc.boundaryColumn}
			if len(stops) != 3 || stops[1] != want {
				t.Fatalf("second page stops = %v, want one step over the entire first cluster to %+v", stops, want)
			}
		})
	}
}

func TestJustificationDoesNotSplitSpaceAndCombiningMark(t *testing.T) {
	r := reader{sourceLines: []sourceLine{{text: "ab \u0301c d long", paragraph: true}}}
	r.paginate(8, 2, 1, Theme{Paragraph: ParagraphStyle{Alignment: AlignJustify}})
	if got := r.pageText(1, 8); got != "ab \u0301c  d\nlong" {
		t.Fatalf("justified page = %q, want expansion only at the standalone space", got)
	}
}

func TestPageClipsOverwideGraphemeWithoutSplittingIt(t *testing.T) {
	const cluster = "e\u0301"
	for _, tc := range []struct {
		name, second string
		role         titleRole
		width        int
		theme        Theme
	}{
		{name: "one-cell page", second: "z", width: 1},
		{
			name: "right title indent", second: "z", role: bookTitleText, width: 4,
			theme: Theme{BookTitle: TitleStyle{Indent: 3, Alignment: AlignRight}},
		},
		{
			name: "left author indent", second: "   z", role: authorText, width: 4,
			theme: Theme{Author: TitleStyle{Indent: 3, Alignment: AlignLeft}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := reader{sourceLines: []sourceLine{{text: cluster + "z", titleRole: tc.role}}}
			r.paginate(tc.width, 1, 1, tc.theme)
			first, second := r.pageText(1, tc.width), r.pageText(2, tc.width)
			if r.totalPages != 2 || strings.TrimSpace(first) != "" || second != tc.second {
				t.Fatalf("want a blank clipped row followed by %q, got %d pages: %q, %q",
					tc.second, r.totalPages, first, second)
			}
			text, _ := r.formattedPageLine(r.lines[0], tc.width)
			if stops := selectionStops(text, tc.width); len(stops) != 0 {
				t.Fatalf("clipped cluster must not be selectable, got stops %v", stops)
			}
			if got := r.pagePosition(2).Offset; got != len(cluster) {
				t.Fatalf("following page offset = %d, want %d", got, len(cluster))
			}
		})
	}
}

func TestChapterClipsUppercasedGraphemeAsOneUnit(t *testing.T) {
	const cluster = "α\u0345"
	r := reader{sourceLines: []sourceLine{{text: cluster + "z", chapter: true, chapterStart: true}}}
	r.paginate(1, 1, 1, Theme{Chapter: ChapterStyle{Uppercase: true}})
	first, second := r.pageText(1, 1), r.pageText(2, 1)
	if r.totalPages != 2 || first != "" || second != "Z" {
		t.Fatalf("want a blank clipped row followed by Z, got %d pages: %q, %q", r.totalPages, first, second)
	}
	text, _ := r.formattedPageLine(r.lines[0], 1)
	if stops := selectionStops(text, 1); len(stops) != 0 {
		t.Fatalf("clipped heading cluster must not be selectable, got stops %v", stops)
	}
	if got := r.pagePosition(2).Offset; got != len(cluster) {
		t.Fatalf("following chapter row offset = %d, want %d", got, len(cluster))
	}
}

func TestThemePreviewRecolorsWithoutReflow(t *testing.T) {
	r := reader{themeIndex: themeIndexForID(defaultThemeID), sourceLines: []sourceLine{
		{text: "Book", titleRole: bookTitleText},
		{text: "Chapter", chapter: true, chapterStart: true, chapterEnd: true},
		{text: "Body"},
	}}
	r.paginate(24, 3, 1, r.activeTheme())
	wrapped := &r.wrapped[0]
	before := r.pageText(r.currentPage, r.pageWidth)
	r.themePicker = &themePicker{openList: openList{selected: themeIndexForID("darcula")}}
	r.paginate(24, 3, 1, r.activeTheme())
	if themes[r.themeIndex].ID != defaultThemeID || &r.wrapped[0] != wrapped || r.pageText(r.currentPage, r.pageWidth) == before {
		t.Fatal("preview should recolor the page without reflow or changing the confirmed theme")
	}
	r.themePicker = nil
	r.paginate(24, 3, 1, r.activeTheme())
	if r.pageText(r.currentPage, r.pageWidth) != before {
		t.Fatal("closing preview should restore the confirmed colors")
	}
}

func TestParagraphSpacing(t *testing.T) {
	b := book.Book{Contents: []book.Block{
		{Inlines: []book.Inline{{Text: "one"}, {Kind: book.LineBreak}, {Text: "two"}}},
		{Inlines: []book.Inline{{Text: "three"}}},
	}}
	r := reader{sourceLines: readingLines(&b)}
	r.paginate(10, 3, 1, Theme{ParagraphSpacing: 1})
	if r.pageText(1, r.pageWidth) != "one\ntwo\n" || r.pageText(2, r.pageWidth) != "three" {
		t.Fatalf("unexpected pages: %+v", r.lines)
	}
	if err := r.goToPage(2, r.pagePosition(2)); err != nil {
		t.Fatal(err)
	}
	r.paginate(10, 3, 1, Theme{})
	if r.totalPages != 1 || r.pageText(r.currentPage, r.pageWidth) != "one\ntwo\nthree" {
		t.Fatalf("unexpected pages after spacing change: %+v", r.lines)
	}
}

func TestRestorePositionInsideWrappedTitle(t *testing.T) {
	source := []sourceLine{{text: "ſиний цвет", chapter: true, chapterStart: true, chapterEnd: true}}
	theme := Theme{Chapter: ChapterStyle{Uppercase: true, Prefix: "["}}
	var saved history.Position
	var progress float64
	r := reader{sourceLines: source, textLength: len(source[0].text), savePosition: func(position history.Position, percent float64) error {
		saved = position
		progress = percent
		return nil
	}}
	r.paginate(7, 1, 1, theme)
	if err := r.goToPage(2, r.pagePosition(2)); err != nil {
		t.Fatal(err)
	}
	if want := (history.Position{Offset: len("ſиний ")}); saved != want {
		t.Fatalf("saved position = %+v, want %+v", saved, want)
	}
	if progress != 100 {
		t.Fatalf("saved progress on the last page = %v, want 100", progress)
	}

	reopened := reader{sourceLines: source, position: saved}
	reopened.paginate(20, 1, 1, theme)
	if reopened.currentPage != 1 {
		t.Fatalf("page at wider size = %d, want 1", reopened.currentPage)
	}
	reopened.paginate(7, 1, 1, theme)
	if reopened.currentPage != 2 || reopened.position != saved {
		t.Fatalf("after returning to original size, page = %d, position = %+v", reopened.currentPage, reopened.position)
	}
}

func TestParagraphAndSubheadingIndent(t *testing.T) {
	b := book.Book{Contents: []book.Block{
		{Kind: book.Heading, Inlines: []book.Inline{{Text: "Top Main"}, {Kind: book.LineBreak}, {Text: "More"}}},
		{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "one two"}, {Kind: book.LineBreak}, {Text: "three"}}},
	}}
	r := reader{sourceLines: readingLines(&b)}
	r.paginate(7, 6, 1, Theme{ParagraphIndent: 4})
	if got := r.pageText(1, r.pageWidth); got != "    Top\nMain\nMore\n    one\ntwo\nthree" {
		t.Fatalf("indented page = %q", got)
	}
	r.paginate(12, 6, 1, Theme{})
	if got := r.pageText(1, r.pageWidth); got != "Top Main\nMore\none two\nthree" {
		t.Fatalf("page without indent = %q", got)
	}
}

func TestChapterTitle(t *testing.T) {
	b := book.Book{Contents: []book.Block{
		{Kind: book.ChapterTitle, Children: []book.Block{{Kind: book.Heading, Inlines: []book.Inline{{Text: "Глава I"}}}}},
		{Inlines: []book.Inline{{Text: "Текст"}}},
	}}
	r := reader{sourceLines: readingLines(&b)}
	style := Theme{Chapter: themes[themeIndexForID(defaultThemeID)].Chapter}
	r.paginate(24, 5, 1, style)
	if got := r.pageText(1, 24); got != "\n\n\x1b[38;5;142;1m   --== ГЛАВА I ==--\x1b[0m\n\nТекст" {
		t.Fatalf("default chapter style: %q", got)
	}
	r.paginate(21, 5, 1, style)
	if got := r.pageText(1, 21); got != "\n\n\x1b[38;5;142;1m       ГЛАВА I\x1b[0m\n\nТекст" {
		t.Fatalf("chapter whose frame exceeds the limit: %q", got)
	}
	style.Chapter = ChapterStyle{Alignment: AlignRight, Prefix: "[", Suffix: "]"}
	r.paginate(7, 5, 1, style)
	if got := r.pageText(1, 7); got != "  Глава\n      I\nТекст" {
		t.Fatalf("wrapped chapter: %q", got)
	}
}

func TestChapterAtPageBoundary(t *testing.T) {
	r := reader{sourceLines: []sourceLine{
		{text: "one"}, {text: "two"},
		{text: "Chapter II", chapter: true, chapterStart: true, chapterEnd: true},
		{text: "body", spaceBefore: true},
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
		r.paginate(tc.width, tc.height, 2, Theme{ParagraphSpacing: 1, Chapter: ChapterStyle{SpaceBelow: 1}})
		if r.totalPages != len(tc.want) {
			t.Fatalf("height %d: got %d pages, want %d", tc.height, r.totalPages, len(tc.want))
		}
		for i, want := range tc.want {
			if got := r.pageText(i+1, tc.width); got != want {
				t.Fatalf("height %d, page %d: got %q, want %q", tc.height, i+1, got, want)
			}
		}
	}
}

func TestChapterMarginsMoveWithTitle(t *testing.T) {
	r := reader{sourceLines: []sourceLine{
		{text: "Intro"},
		{text: "Part", chapter: true, chapterStart: true, chapterEnd: true, spaceBefore: true},
		{text: "Body", spaceBefore: true},
	}}
	theme := Theme{ParagraphSpacing: 3, Chapter: ChapterStyle{SpaceAbove: 2, SpaceBelow: 1}}
	r.paginate(20, 5, 2, theme)
	if r.totalPages != 2 || r.pageText(1, 20) != "Intro" || r.pageText(2, 20) != "\n\nPart\n\nBody" {
		t.Fatalf("unexpected pages: %q / %q", r.pageText(1, 20), r.pageText(2, 20))
	}
	theme.Chapter = ChapterStyle{}
	r.paginate(20, 5, 2, theme)
	if got := r.pageText(1, 20); got != "Intro\nPart\nBody" {
		t.Fatalf("unexpected page with zero chapter margins: %q", got)
	}
}

func TestChapterKeepsTextAfterExplicitBlankLine(t *testing.T) {
	r := reader{sourceLines: []sourceLine{
		{text: "Intro"},
		{text: "Part", chapter: true, chapterStart: true, chapterEnd: true},
		{},
		{text: "Body"},
	}}
	r.paginate(20, 5, 1, Theme{Chapter: ChapterStyle{SpaceAbove: 2, SpaceBelow: 1}})
	if r.totalPages != 2 || r.pageText(1, 20) != "Intro" || r.pageText(2, 20) != "\nPart\n\n\nBody" {
		t.Fatalf("unexpected pages: %q / %q", r.pageText(1, 20), r.pageText(2, 20))
	}
}

func TestParagraphAlignmentAndColor(t *testing.T) {
	b := book.Book{Contents: []book.Block{
		{Kind: book.Heading, Inlines: []book.Inline{{Text: "Title"}}},
		{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "а б в длинное"}, {Kind: book.LineBreak}, {Text: "г д"}}},
	}}
	r := reader{sourceLines: readingLines(&b)}
	theme := Theme{ParagraphIndent: 2, Paragraph: ParagraphStyle{Alignment: AlignJustify}}
	r.paginate(10, 2, 2, theme)
	if got := r.pageText(1, 10); got != "  Title\n  а   б  в" {
		t.Fatalf("justified first line: %q", got)
	}
	if got := r.pageText(2, 10); got != "длинное\nг д" {
		t.Fatalf("final lines: %q", got)
	}
	theme.Paragraph = ParagraphStyle{Alignment: AlignRight, Color: gocui.ColorRed}
	r.paginate(10, 2, 2, theme)
	if got := r.pageText(2, 10); got != "\x1b[38;5;1m   длинное\x1b[0m\n\x1b[38;5;1m       г д\x1b[0m" {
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
			r := reader{sourceLines: readingLines(&b)}
			r.paginate(11, 1, 1, Theme{ParagraphIndent: 2, Paragraph: ParagraphStyle{Alignment: AlignJustify}})
			if got, want := r.pageText(1, 11), "  "+mark+tc.firstLine; got != want {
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
	r := reader{sourceLines: readingLines(&b)}
	if len(r.sourceLines) != 2 || r.sourceLines[0].text != "E. Brontë" {
		t.Fatalf("printed title page: %+v", r.sourceLines)
	}
	b.Contents = nil
	r.sourceLines = readingLines(&b)
	theme := Theme{Author: TitleStyle{Indent: 3, Color: gocui.ColorRed, Alignment: AlignRight}, BookTitle: TitleStyle{Indent: 9, Alignment: AlignCenter}}
	r.paginate(20, 10, 1, theme)
	if got := r.pageText(1, 20); got != "\x1b[38;5;1m     Emily Brontë\x1b[0m\n Wuthering Heights" {
		t.Fatalf("metadata title page: %q", got)
	}
	theme.Author = TitleStyle{Alignment: AlignLeft, Indent: 3}
	r.paginate(9, 10, 1, theme)
	if got := r.pageText(1, 9); !strings.HasPrefix(got, "   Emily\n   Brontë\n") {
		t.Fatalf("wrapped author: %q", got)
	}
}
