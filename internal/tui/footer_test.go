package tui

import (
	"strings"
	"testing"

	"github.com/mattn/go-runewidth"
)

func TestFooterLine(t *testing.T) {
	reading := reader{currentPage: 2, totalPages: 12}
	for _, tc := range []struct {
		reader reader
		width  int
		want   string
	}{
		{reader{}, 9, "o Open  l"},
		{reading, 16, "o Open  l [2/12]"},
		{reading, 6, "[2/12]"},
		{reading, 3, "o O"},
	} {
		if got := tc.reader.footerLine(tc.width); got != tc.want {
			t.Errorf("footerLine(%d) = %q, want %q", tc.width, got, tc.want)
		}
	}
}

func TestBookStatusLine(t *testing.T) {
	r := reader{bookLabel: bookStatusLabel("作者", "長い名前の本", "book.epub"), version: "v1.2.3"}
	for _, width := range []int{10, 32, 79, 80} {
		got := r.bookStatusLine(width)
		before, _, found := strings.Cut(got, "? - help")
		if !found || runewidth.StringWidth(before) != (width-8)/2 || runewidth.StringWidth(got) != width {
			t.Fatalf("width %d, unaligned status line %q", width, got)
		}
	}
	if got := r.bookStatusLine(80); !strings.HasPrefix(got, "作者 · 長い名前の本") || !strings.HasSuffix(got, "Adre v1.2.3") {
		t.Fatalf("missing book or version in %q", got)
	}
	r.bookLabel = bookStatusLabel("", "", "book.epub")
	if r.bookLabel != "book.epub" {
		t.Fatalf("missing filename fallback in %q", r.bookLabel)
	}
}
