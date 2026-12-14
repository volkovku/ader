package tui

import (
	"archive/zip"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ader/internal/book"
	"ader/internal/bookfile"
	"ader/internal/history"
)

func TestPagePositionWithRepeatedLogicalOffsets(t *testing.T) {
	paragraph := func(text string) book.Block {
		return book.Block{Inlines: []book.Inline{{Text: text}}}
	}
	for _, tc := range []struct {
		name   string
		blocks []book.Block
		width  int
		height int
		offset int
	}{
		{"image after break", []book.Block{
			paragraph("Before"), {Kind: book.Separator},
			{Inlines: []book.Inline{{Kind: book.Image, ResourceID: "image"}}}, paragraph("next"),
		}, 20, 3, len("Before")},
		{"leading tab", []book.Block{
			{Kind: book.Preformatted, Inlines: []book.Inline{{Text: "\tA"}}},
		}, 10, 2, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := readingLines(&book.Book{Contents: tc.blocks})
			images := bookImages{"image": {size: image.Config{Width: 80, Height: 8}}}
			var saved history.Position
			r := reader{sourceLines: source, images: images, savePosition: func(position history.Position, _ float64) error {
				saved = position
				return nil
			}}
			r.paginate(tc.width, tc.height, 1, Theme{})
			if err := r.goToPage(2, r.pagePosition(2)); err != nil {
				t.Fatal(err)
			}
			if saved.Offset != tc.offset || saved.Row == 0 {
				t.Fatalf("saved position = %+v", saved)
			}
			reopened := reader{sourceLines: source, images: images, position: saved}
			reopened.paginate(tc.width, tc.height, 1, Theme{})
			if reopened.currentPage != 2 {
				t.Fatalf("reopened page = %d, want 2", reopened.currentPage)
			}
			reopened.paginate(40, 30, 1, Theme{})
			if reopened.currentPage != 1 {
				t.Fatalf("reflow page = %d, want 1", reopened.currentPage)
			}
		})
	}
}

func TestPrintedTitleAndAuthorWithScript(t *testing.T) {
	b := book.Book{
		Title: "H2O", Authors: []string{"Emily Brontë"},
		Contents: []book.Block{
			{Kind: book.TitlePage, Children: []book.Block{
				{Inlines: []book.Inline{{Text: "E. Brontë"}}},
				{Inlines: []book.Inline{{Text: "H"}, {Kind: book.Subscript}, {Text: "2"}, {Kind: book.ScriptEnd}, {Text: "O"}}},
			}},
			{Kind: book.ChapterTitle, Children: []book.Block{{Inlines: []book.Inline{{Text: "Chapter"}}}}},
		},
	}
	rows := readingLines(&b)
	if len(rows) != 3 || rows[0].text != "E. Brontë" || rows[0].titleRole != authorText || rows[1].text != "H_{2}O" {
		t.Fatalf("unexpected printed title page: %+v", rows)
	}
	if got := chapterEntries(rows)[0].offset; got != len("E. Brontë\nH2O\n") {
		t.Fatalf("chapter byte offset = %d", got)
	}
}

func TestListItemsContainingHeadings(t *testing.T) {
	heading := func(text string) book.Block {
		return book.Block{Kind: book.Heading, Inlines: []book.Inline{{Text: text}}}
	}
	b := book.Book{Contents: []book.Block{{Kind: book.List, Children: []book.Block{
		{Kind: book.ListItem, Children: []book.Block{{Kind: book.ChapterTitle, Children: []book.Block{heading("Main heading")}}}},
		{Kind: book.ListItem, Children: []book.Block{heading("Subheading")}},
		{Kind: book.ListItem, Children: []book.Block{heading("Last heading")}},
	}}}}
	r := reader{sourceLines: readingLines(&b)}
	r.paginate(20, 10, 1, Theme{ParagraphSpacing: 1})
	if got := r.pageText(1, 20); got != " - Main heading\n\n - Subheading\n\n - Last heading" {
		t.Fatalf("list formatting = %q", got)
	}
}

func TestDocumentTargetStartsAtHeadingAfterThematicBreak(t *testing.T) {
	b := book.Book{
		Contents: []book.Block{{Kind: book.Section, ID: "doc", Children: []book.Block{
			{Kind: book.Separator},
			{Kind: book.ChapterTitle, Children: []book.Block{{Inlines: []book.Inline{{Text: "Heading"}}}}},
			{Inlines: []book.Inline{{Text: "Body"}}},
		}}},
		TOC: []book.TOCEntry{{TargetID: "doc", Title: "Heading"}},
	}
	r := reader{sourceLines: readingLines(&b)}
	r.paginate(20, 2, 1, Theme{})
	entry := tocChapters(r.sourceLines, b.TOC)[0]
	if !r.sourceLines[entry.source].chapterStart || r.chapterPage(entry) != 2 {
		t.Fatalf("chapter preview or jump starts before the heading: %+v, page %d", entry, r.chapterPage(entry))
	}
}

func TestInsetBlocks(t *testing.T) {
	paragraph := func(text string) book.Block {
		return book.Block{Inlines: []book.Inline{{Text: text}}}
	}
	b := book.Book{Contents: []book.Block{
		{Kind: book.Quotation, Children: []book.Block{paragraph("alpha beta gamma")}},
		{Kind: book.Definition, Children: []book.Block{paragraph("a term")}},
		{Kind: book.List, Children: []book.Block{
			{Kind: book.ListItem, Children: []book.Block{
				paragraph("first wrap again"),
				{Kind: book.List, Children: []book.Block{
					{Kind: book.ListItem, Children: []book.Block{paragraph("nested x")}},
				}},
				paragraph("second"),
			}},
		}},
		{Kind: book.Preformatted, Inlines: []book.Inline{
			{Text: "  ab  cd"}, {Kind: book.LineBreak}, {Kind: book.LineBreak}, {Text: "a\tz"},
		}},
	}}
	r := reader{sourceLines: readingLines(&b)}
	r.paginate(12, 30, 1, Theme{ParagraphIndent: 4, Paragraph: ParagraphStyle{Alignment: AlignRight}})
	want := "   alpha\n   beta\n   gamma\n   a term\n - first\n   wrap\n   again\n    - nested\n      x\n   second\n     ab  \n   cd\n\n   a     \n     z"
	if got := r.pageText(1, 12); got != want {
		t.Fatalf("page = %q, want %q", got, want)
	}
	r.paginate(2, 30, 1, Theme{})
	for _, row := range r.lines {
		if len(row.text) > 2 {
			t.Fatalf("narrow row overflows: %q", row.text)
		}
	}
}

func TestInlineStylesAcrossJustificationAndWrap(t *testing.T) {
	b := book.Book{Contents: []book.Block{{Inlines: []book.Inline{
		{Text: "A "}, {Text: "red ", Strong: true}, {Text: "fox jumps", Strong: true, Emphasis: true},
		{Kind: book.LineBreak}, {Text: "Italic", Emphasis: true}, {Text: " plain"},
	}}}}
	r := reader{sourceLines: readingLines(&b)}
	theme := Theme{PageText: xterm(223), Paragraph: ParagraphStyle{Alignment: AlignJustify}}
	r.paginate(12, 1, 1, theme)
	if got := r.pageText(1, 12); !strings.Contains(got, "\x1b[38;5;223;1;3mfox\x1b[0m") {
		t.Fatalf("styles lost in justified row: %q", got)
	}
	if got := r.pageText(2, 12); got != "\x1b[38;5;223;1;3mjumps\x1b[0m" {
		t.Fatalf("styles lost across page break: %q", got)
	}
	if got := r.pageText(3, 12); got != "\x1b[38;5;223;3mItalic\x1b[0m plain" {
		t.Fatalf("italic emphasis or reset missing: %q", got)
	}
}

func TestDecorationsDoNotShiftChapterTarget(t *testing.T) {
	b := book.Book{Contents: []book.Block{
		{Kind: book.Preformatted, Inlines: []book.Inline{{Text: "  a\t b  "}}},
		{Inlines: []book.Inline{{Text: "x"}, {Kind: book.Superscript}, {Text: "2"}, {Kind: book.ScriptEnd}}},
		{Kind: book.Separator},
		{Kind: book.Section, ID: "next", Children: []book.Block{
			{Inlines: []book.Inline{{Text: "next"}}},
		}},
	}}
	b.TOC = []book.TOCEntry{{Title: "Next", TargetID: "next"}}
	r := reader{sourceLines: readingLines(&b)}
	r.paginate(20, 1, 1, Theme{})
	for i, want := range []string{"     a      b  ", "x^{2}", "        ***", "next"} {
		if got := r.pageText(i+1, 20); got != want {
			t.Fatalf("page %d = %q, want %q", i+1, got, want)
		}
	}
	entry := tocChapters(r.sourceLines, b.TOC)[0]
	if entry.offset != len("a b\nx2\n") || r.chapterPage(entry) != 4 {
		t.Fatalf("chapter target moved: %+v, page %d", entry, r.chapterPage(entry))
	}
}

func TestChapterBoundariesUseHeadingsAlone(t *testing.T) {
	dir := t.TempDir()
	fb2Path := filepath.Join(dir, "book.fb2")
	if err := os.WriteFile(fb2Path, []byte(`<FictionBook><body>
<section><title><p>First</p></title><p>One</p></section>
<section><title><p>Second</p></title><p>Two</p></section>
</body><body name="notes"><section><title><p>Third</p></title><p>Three</p></section>
</body></FictionBook>`), 0600); err != nil {
		t.Fatal(err)
	}
	epubPath := filepath.Join(dir, "book.epub")
	file, err := os.Create(epubPath)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	archive := zip.NewWriter(file)
	for name, content := range map[string]string{
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="book.opf"/></rootfiles></container>`,
		"book.opf": `<package><manifest>
<item id="first" href="first.xhtml" media-type="application/xhtml+xml"/>
<item id="second" href="second.xhtml" media-type="application/xhtml+xml"/>
<item id="third" href="third.xhtml" media-type="application/xhtml+xml"/>
</manifest><spine><itemref idref="first"/><itemref idref="second"/><itemref idref="third"/></spine></package>`,
		"first.xhtml":  `<html><body><h1>First</h1><p>One</p></body></html>`,
		"second.xhtml": `<html><body><h1>Second</h1><p>Two</p></body></html>`,
		"third.xhtml":  `<html><body><h1>Third</h1><p>Three</p></body></html>`,
	} {
		member, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := member.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{fb2Path, epubPath} {
		t.Run(filepath.Ext(path), func(t *testing.T) {
			b, err := bookfile.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			r := reader{sourceLines: readingLines(b)}
			r.paginate(20, 2, 1, Theme{})
			for i, want := range []string{"First\nOne", "Second\nTwo", "Third\nThree"} {
				if got := r.pageText(i+1, 20); got != want {
					t.Fatalf("page %d = %q, want %q", i+1, got, want)
				}
			}
			if r.totalPages != 3 {
				t.Fatalf("total pages = %d, want 3", r.totalPages)
			}
		})
	}
}
