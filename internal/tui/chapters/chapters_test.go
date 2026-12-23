package chapters

import (
	"regexp"
	"testing"

	"ader/internal/book"
	"ader/internal/tui/reader"
	"ader/internal/tui/ui"
)

func TestChapterPageAfterReflow(t *testing.T) {
	r := reader.ReaderPresenter{SourceLines: []reader.SourceLine{
		{Text: "Introduction"},
		{Text: "Chapter", Chapter: true, ChapterStart: true},
		{Text: "One", Chapter: true, ChapterEnd: true},
		{Text: "Start of text", Paragraph: true},
	}}
	entries := ChapterEntries(r.SourceLines)
	if len(entries) != 1 || entries[0].Title != "Chapter One" {
		t.Fatalf("unexpected chapters: %+v", entries)
	}
	theme := ui.Theme{Chapter: ui.ChapterStyle{SpaceAbove: 1, SpaceBelow: 1}}
	r.Paginate(20, 4, 1, theme)
	if page := Page(&r, entries[0]); page != 2 {
		t.Fatalf("chapter with margins moved to page %d, want 2", page)
	}
	r.Paginate(20, 5, 1, theme)
	if page := Page(&r, entries[0]); page != 1 {
		t.Fatalf("chapter after reflow is on page %d, want 1", page)
	}
}

func TestChapterSearchWraps(t *testing.T) {
	entries := []Entry{{Title: "Глава I"}, {Title: "Preface"}, {Title: "Глава II"}}
	dialog := ChapterPresenter{Selected: 2, Pattern: regexp.MustCompile("(?i)^глава")}
	dialog.Find(entries, 1)
	if dialog.Selected != 0 {
		t.Fatalf("forward search selected %d, want 0", dialog.Selected)
	}
	dialog.Find(entries, -1)
	if dialog.Selected != 2 {
		t.Fatalf("backward search selected %d, want 2", dialog.Selected)
	}
}

func TestChapterSearchWithoutChapters(t *testing.T) {
	dialog := ChapterPresenter{Pattern: regexp.MustCompile("(?i)chapter")}
	dialog.Find(nil, 1)
	if dialog.Message != "Pattern not found" {
		t.Fatalf("search message = %q, want Pattern not found", dialog.Message)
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
	source := reader.ReadingLines(b)
	chapters := TocChapters(source, b.TOC)
	if len(chapters) != 2 || chapters[0].Title != "First section" || chapters[1].Title != "Second section" ||
		source[chapters[0].Source].Text != "First text" || source[chapters[1].Source].Text != "At anchor" ||
		chapters[1].Offset != len("Title\nFirst text\nSecond text\n") {
		t.Fatalf("unexpected chapters: %+v, source: %+v", chapters, source)
	}
}
