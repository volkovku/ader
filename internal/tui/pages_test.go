package tui

import (
	"ader/internal/book"
	"testing"
)

func TestPaginateAndResize(t *testing.T) {
	r := reader{sourceLines: []sourceLine{{text: "раз два"}, {text: "три четыре"}, {}, {text: "пять"}}}
	r.paginate(4, 2, 2, Theme{})
	if r.pageText(1) != "раз\nдва" || r.pageText(2) != "три\nчеты" || r.pageText(3) != "ре\n" || r.pageText(4) != "пять" {
		t.Fatalf("unexpected wrapped lines: %+v", r.lines)
	}
	r.currentPage = 2
	r.paginate(10, 1, 1, Theme{})
	if r.pageText(r.currentPage) != "три четыре" {
		t.Fatalf("lost reading position on resize: %q", r.pageText(r.currentPage))
	}
}

func TestParagraphSpacing(t *testing.T) {
	b := book.Book{Contents: []book.Block{
		{Inlines: []book.Inline{{Text: "one"}, {Kind: book.LineBreak}, {Text: "two"}}},
		{Inlines: []book.Inline{{Text: "three"}}},
	}}
	r := reader{sourceLines: readingLines(&b)}
	r.paginate(10, 3, 1, Theme{ParagraphSpacing: 1})
	if r.pageText(1) != "one\ntwo\n" || r.pageText(2) != "three" {
		t.Fatalf("unexpected pages: %+v", r.lines)
	}
	r.currentPage = 2
	r.paginate(10, 3, 1, Theme{})
	if r.totalPages != 1 || r.pageText(r.currentPage) != "one\ntwo\nthree" {
		t.Fatalf("unexpected pages after spacing change: %+v", r.lines)
	}
}

func TestParagraphIndent(t *testing.T) {
	b := book.Book{Contents: []book.Block{
		{Kind: book.Heading, Inlines: []book.Inline{{Text: "Title"}}},
		{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "one two"}, {Kind: book.LineBreak}, {Text: "three"}}},
	}}
	r := reader{sourceLines: readingLines(&b)}
	r.paginate(7, 5, 1, Theme{ParagraphIndent: 4})
	if got := r.pageText(1); got != "Title\n    one\ntwo\nthree" {
		t.Fatalf("indented page = %q", got)
	}
	r.paginate(7, 5, 1, Theme{})
	if got := r.pageText(1); got != "Title\none two\nthree" {
		t.Fatalf("page without indent = %q", got)
	}
}
