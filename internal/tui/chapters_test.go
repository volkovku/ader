package tui

import (
	"regexp"
	"testing"

	"ader/internal/book"
)

func TestChapterPageAfterReflow(t *testing.T) {
	r := reader{sourceLines: []sourceLine{
		{text: "Introduction"},
		{text: "Chapter", chapter: true, chapterStart: true},
		{text: "One", chapter: true, chapterEnd: true},
		{text: "Start of text", paragraph: true},
	}}
	entries := chapterEntries(r.sourceLines)
	if len(entries) != 1 || entries[0].title != "Chapter One" {
		t.Fatalf("unexpected chapters: %+v", entries)
	}
	theme := Theme{Chapter: ChapterStyle{SpaceAbove: 1, SpaceBelow: 1}}
	r.paginate(20, 4, 1, theme)
	if page := r.chapterPage(entries[0]); page != 2 {
		t.Fatalf("chapter with margins moved to page %d, want 2", page)
	}
	r.paginate(20, 5, 1, theme)
	if page := r.chapterPage(entries[0]); page != 1 {
		t.Fatalf("chapter after reflow is on page %d, want 1", page)
	}
}

func TestChapterSearchWraps(t *testing.T) {
	entries := []chapterEntry{{title: "Глава I"}, {title: "Preface"}, {title: "Глава II"}}
	dialog := chapterDialog{selected: 2, pattern: regexp.MustCompile("(?i)^глава")}
	dialog.find(entries, 1)
	if dialog.selected != 0 {
		t.Fatalf("forward search selected %d, want 0", dialog.selected)
	}
	dialog.find(entries, -1)
	if dialog.selected != 2 {
		t.Fatalf("backward search selected %d, want 2", dialog.selected)
	}
}

func TestChapterSearchWithoutChapters(t *testing.T) {
	dialog := chapterDialog{pattern: regexp.MustCompile("(?i)chapter")}
	dialog.find(nil, 1)
	if dialog.message != "Pattern not found" {
		t.Fatalf("search message = %q, want Pattern not found", dialog.message)
	}
}

func TestTOCChaptersFollowReadingOrder(t *testing.T) {
	b := &book.Book{
		Title: "Title",
		Contents: []book.Block{
			{Kind: book.Section, ID: "first.xhtml", Children: []book.Block{
				{Inlines: []book.Inline{{Text: "First text"}}},
			}},
			{Kind: book.Section, ID: "second.xhtml", Children: []book.Block{
				{Inlines: []book.Inline{{Text: "Second text"}}},
				{Inlines: []book.Inline{{ID: "second.xhtml#par", Text: "At anchor"}}},
			}},
		},
		TOC: []book.TOCEntry{
			{Title: "Part", Children: []book.TOCEntry{
				{Title: "Second section", TargetID: "second.xhtml#par"},
				{Title: "First section", TargetID: "first.xhtml"},
			}},
			{Title: "Unavailable", TargetID: "absent.xhtml"},
		},
	}
	source := readingLines(b)
	chapters := tocChapters(source, b.TOC)
	if len(chapters) != 2 || chapters[0].title != "First section" || chapters[1].title != "Second section" ||
		source[chapters[0].source].text != "First text" || source[chapters[1].source].text != "At anchor" ||
		chapters[1].offset != len("Title\nFirst text\nSecond text\n") {
		t.Fatalf("unexpected chapters: %+v, source: %+v", chapters, source)
	}
}
