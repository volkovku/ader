package registration

import (
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

func TestTC06_ModalPathScrollFitsAndWraps(t *testing.T) {
	path := filepath.Join(t.TempDir(), "界面試験")
	const width = 4
	m := LibraryRegistrationPresenter{Path: path, PathScroll: &ui.FileScroll{Path: path, Text: path, Width: width}}
	scroll := m.PathScroll
	first := m.PathLine(width)
	if !strings.HasPrefix(path, first) || first == "" || runewidth.StringWidth(first) > width {
		t.Fatalf("first path segment = %q, want clipped prefix of %q in %d cells", first, path, width)
	}
	last := first
	for i := 0; i < utf8.RuneCountInString(path) && !scroll.AtEnd(); i++ {
		scroll.Advance()
		last = m.PathLine(width)
		if !utf8.ValidString(last) || runewidth.StringWidth(last) > width {
			t.Fatalf("path segment %q is invalid or exceeds %d cells", last, width)
		}
	}
	if !scroll.AtEnd() || last == first || last != "試験" {
		t.Fatalf("final path segment = %q, want %q", last, "試験")
	}
	scroll.Advance()
	if got := m.PathLine(width); got != first {
		t.Fatalf("wrapped path segment = %q, want %q", got, first)
	}
	if got := m.PathLine(runewidth.StringWidth(path)); got != path || m.Path != path {
		t.Fatalf("full-width segment = %q, captured path = %q, want %q", got, m.Path, path)
	}
}

func TestTC10_LibraryInputBackgroundUsesThemeAndFallback(t *testing.T) {
	dark := ui.Themes[ui.ThemeIndexForID(ui.DefaultThemeID)]
	light := ui.Themes[ui.ThemeIndexForID("gruvbox-light")]
	for _, tc := range []struct {
		name       string
		foreground gocui.Attribute
		background gocui.Attribute
		want       gocui.Attribute
	}{
		{dark.Name, dark.FooterText, dark.FooterBackground, ui.Xterm(239)},
		{light.Name, light.FooterText, light.FooterBackground, ui.Xterm(181)},
		{"basic white on black", gocui.ColorWhite, gocui.ColorBlack, ui.Xterm(236)},
		{"basic bright white on black", ui.Xterm(15), gocui.ColorBlack, ui.Xterm(236)},
		{"basic black on black", gocui.ColorBlack, gocui.ColorBlack, ui.Xterm(239)},
		{"terminal default", gocui.ColorDefault, gocui.ColorDefault, ui.Xterm(239)},
		{"styled foreground", gocui.AttrBold | ui.Xterm(231), ui.Xterm(237), ui.Xterm(239)},
		{"matching background", ui.Xterm(237), ui.Xterm(237), ui.Xterm(239)},
		{"matching fallback", ui.Xterm(239), ui.Xterm(239), ui.Xterm(237)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := LibraryInputBackground(tc.foreground, tc.background); got != tc.want {
				t.Errorf("background for foreground %d and background %d = %d, want %d", tc.foreground, tc.background, got, tc.want)
			}
		})
	}
}
