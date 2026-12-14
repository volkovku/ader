package tui

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ader/internal/book"
	"ader/internal/bookfile"
)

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
