package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mattn/go-runewidth"
)

func TestReadingProgressLine(t *testing.T) {
	r := reader{
		position: 50, textLength: 100, currentPage: 3, totalPages: 7,
		chapters: []chapterEntry{{offset: 20}, {offset: 60}},
	}
	theme := themes[themeIndexForID(defaultThemeID)]
	shades := progressColors(theme)
	want := fmt.Sprintf("\x1b[38;5;%dm⣿⣿\x1b[38;5;%dm⣿\x1b[38;5;%dm⣿⣿\x1b[38;5;%dm⣿\x1b[38;5;%dm⣿\x1b[38;5;%dm⣿⣿⣿\x1b[0m [ 50.00%% 3/7]",
		shades[2], shades[3], shades[2], shades[0], shades[1], shades[0])
	if got := r.progressLine(24, theme); got != want {
		t.Fatalf("progress line = %q, want %q", got, want)
	}
	if got := r.progressLine(13, theme); got != "[ 50.00% 3/7]" {
		t.Fatalf("narrow progress line = %q", got)
	}
	if got := r.progressLine(4, theme); strings.Count(got, "⣿") != 4 || strings.Contains(got, "%") {
		t.Fatalf("very narrow progress line = %q", got)
	}
	if got := (&reader{}).progressLine(80, theme); got != "" {
		t.Fatalf("empty progress line = %q", got)
	}
}

func TestProgressLineWidthStaysFixed(t *testing.T) {
	r := reader{textLength: 10_000, totalPages: 120}
	theme := themes[themeIndexForID(defaultThemeID)]
	const width = 80
	const barWidth = width - len("[100.00% 120/120]") - 1
	for _, tc := range []struct {
		position, page int
		counter        string
	}{
		{0, 1, "[  0.00%   1/120]"},
		{999, 9, "[  9.99%   9/120]"},
		{1000, 10, "[ 10.00%  10/120]"},
		{9999, 99, "[ 99.99%  99/120]"},
		{10_000, 120, "[100.00% 120/120]"},
	} {
		r.position, r.currentPage = tc.position, tc.page
		line := r.progressLine(width, theme)
		if !strings.HasSuffix(line, tc.counter) || strings.Count(line, "⣿") != barWidth {
			t.Errorf("position %d, page %d: unexpected progress line %q", tc.position, tc.page, line)
		}
	}
}

func TestProgressShadesForEveryTheme(t *testing.T) {
	for _, theme := range themes {
		bg := xtermPalette[int(theme.Background)-1]
		contrast := 0
		for _, shade := range progressColors(theme) {
			color := xtermPalette[shade]
			r, g, b := color[0]-bg[0], color[1]-bg[1], color[2]-bg[2]
			next := 2*r*r + 4*g*g + 3*b*b
			if next <= contrast {
				t.Errorf("%s: progress color %d should stand out more than the previous shade", theme.Name, shade)
			}
			contrast = next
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
