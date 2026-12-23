package tui

import (
	"fmt"
	"strings"
	"testing"

	"ader/internal/history"

	"github.com/mattn/go-runewidth"
)

func TestReadingProgressLine(t *testing.T) {
	r := AppPresenter{Reader: Reader{Position: history.Position{Offset: 50}, TextLength: 100, CurrentPage: 3, TotalPages: 7},

		chapters: []chapterEntry{{Offset: 20}, {Offset: 60}},
	}
	theme := Themes[ThemeIndexForID(DefaultThemeID)]
	shades := progressColors(theme)
	want := fmt.Sprintf("\x1b[38;5;%dm⣿⣿\x1b[38;5;%dm⣿\x1b[38;5;%dm⣿⣿\x1b[38;5;%dm⣿\x1b[38;5;%dm⣿\x1b[38;5;%dm⣿⣿⣿\x1b[0m [ 50.00%% 3/7]",
		shades[2], shades[3], shades[2], shades[0], shades[1], shades[0])
	if got := terminalForTest(&r).progressLine(24, theme); got != want {
		t.Fatalf("progress line = %q, want %q", got, want)
	}
	if got := terminalForTest(&r).progressLine(13, theme); got != "[ 50.00% 3/7]" {
		t.Fatalf("narrow progress line = %q", got)
	}
	if got := terminalForTest(&r).progressLine(4, theme); strings.Count(got, "⣿") != 4 || strings.Contains(got, "%") {
		t.Fatalf("very narrow progress line = %q", got)
	}
	if got := terminalForTest((&AppPresenter{})).progressLine(80, theme); got != "" {
		t.Fatalf("empty progress line = %q", got)
	}
}

func TestProgressLineWidthStaysFixed(t *testing.T) {
	r := AppPresenter{Reader: Reader{TextLength: 10_000, TotalPages: 120}}
	theme := Themes[ThemeIndexForID(DefaultThemeID)]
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
		r.Position, r.CurrentPage = history.Position{Offset: tc.position}, tc.page
		line := terminalForTest(&r).progressLine(width, theme)
		if !strings.HasSuffix(line, tc.counter) || strings.Count(line, "⣿") != barWidth {
			t.Errorf("position %d, page %d: unexpected progress line %q", tc.position, tc.page, line)
		}
	}
}

func TestReadingProgressReaches100OnLastVisiblePage(t *testing.T) {
	theme := Themes[ThemeIndexForID(DefaultThemeID)]
	for _, tc := range []struct {
		page, total, visible, position int
		want                           float64
	}{
		{page: 4, total: 5, visible: 1, position: 80, want: 80},
		{page: 5, total: 5, visible: 1, position: 90, want: 100},
		{page: 3, total: 4, visible: 2, position: 80, want: 100},
		{page: 5, total: 5, visible: 2, position: 95, want: 100},
		{page: 3, total: 5, visible: 2, position: 100, want: 99.99},
	} {
		var savedPosition int
		var savedPercent float64
		r := AppPresenter{Reader: Reader{TextLength: 100, TotalPages: tc.total, Visible: tc.visible, SavePosition: func(position history.Position, percent float64) error {
			savedPosition, savedPercent = position.Offset, percent
			return nil
		}},
		}
		if err := r.goToPage(tc.page, history.Position{Offset: tc.position}); err != nil {
			t.Fatal(err)
		}
		if savedPosition != tc.position || savedPercent != tc.want {
			t.Errorf("page %d/%d (%d visible): saved (%d, %.2f%%), want (%d, %.2f%%)", tc.page, tc.total, tc.visible, savedPosition, savedPercent, tc.position, tc.want)
		}
		line := terminalForTest(&r).progressLine(80, theme)
		label := fmt.Sprintf("[%6.2f%% %d/%d]", tc.want, tc.page, tc.total)
		if !strings.HasSuffix(line, label) {
			t.Errorf("expected %s, got %q", label, line)
		}
		if tc.want == 100 && !strings.HasPrefix(line, fmt.Sprintf("\x1b[38;5;%dm", progressColors(theme)[2])) {
			t.Errorf("expected a filled bar, got %q", line)
		}
	}
}

func TestProgressShadesForEveryTheme(t *testing.T) {
	for _, theme := range Themes {
		bg := XtermPalette[int(theme.Background)-1]
		contrast := 0
		for _, shade := range progressColors(theme) {
			color := XtermPalette[shade]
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
	r := AppPresenter{bookLabel: bookStatusLabel("作者", "長い名前の本", "book.epub"), version: "v1.2.3"}
	for _, width := range []int{10, 32, 79, 80} {
		got := terminalForTest(&r).bookStatusLine(width)
		before, _, found := strings.Cut(got, "? - help")
		if !found || runewidth.StringWidth(before) != (width-8)/2 || runewidth.StringWidth(got) != width {
			t.Fatalf("width %d, unaligned status line %q", width, got)
		}
	}
	if got := terminalForTest(&r).bookStatusLine(80); !strings.HasPrefix(got, "作者 · 長い名前の本") || !strings.HasSuffix(got, "Adre v1.2.3") {
		t.Fatalf("missing book or version in %q", got)
	}
	r.bookLabel = bookStatusLabel("", "", "book.epub")
	if r.bookLabel != "book.epub" {
		t.Fatalf("missing filename fallback in %q", r.bookLabel)
	}
}
