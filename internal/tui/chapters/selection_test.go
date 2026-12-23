package chapters_test

import (
	"testing"

	"ader/internal/tui/chapters"
)

func TestInitialChapterSelectionForCurrentPage(t *testing.T) {
	entries := []chapters.Entry{
		{Title: "Introduction", Source: 1},
		{Title: "Chapter one", Source: 3},
		{Title: "Chapter two", Source: 3},
		{Title: "Epilogue", Source: 6},
	}
	pageFor := func(entry chapters.Entry) int { return entry.Source }
	for _, tc := range []struct{ page, selected int }{{1, 0}, {3, 1}, {5, 2}, {7, 3}} {
		if selection := chapters.Initial(entries, tc.page, pageFor).Selected; selection != tc.selected {
			t.Errorf("initial selection on page %d = %d, want %d", tc.page, selection, tc.selected)
		}
	}
}
