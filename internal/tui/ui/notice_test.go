package ui_test

import (
	"image"
	"slices"
	"testing"
	"time"

	"ader/internal/tui/ui"
	"ader/internal/tui/ui/uitest"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

func TestNotice(t *testing.T) {
	var clock uitest.Clock
	notice := ui.Notice{Clock: &clock}
	defer notice.Dismiss()
	g := new(gocui.Gui)
	theme := ui.Themes[ui.ThemeIndexForID(ui.DefaultThemeID)]
	var posted []func()
	post := func(update func()) { posted = append(posted, update) }
	afterHold := func() func() {
		t.Helper()
		clock.Advance(time.Second - time.Nanosecond)
		if len(posted) != 0 {
			t.Fatal("notice faded before the end of the hold")
		}
		clock.Advance(time.Nanosecond)
		if len(posted) != 1 {
			t.Fatalf("got %d updates after the hold, want 1", len(posted))
		}
		update := posted[0]
		posted = nil
		return update
	}
	draw := func(w, h int, want image.Rectangle, rows ...string) {
		t.Helper()
		bounds, err := notice.Draw(g, w, h)
		if err != nil || bounds != want {
			t.Fatalf("Draw(%d, %d) = %v, %v, want %v", w, h, bounds, err, want)
		}
		if want.Empty() {
			if len(g.Views()) != 0 {
				t.Fatal("hidden notice left a pane")
			}
			return
		}
		v, err := g.ViewByPosition(w/2, h/2)
		if err != nil || !slices.Equal(v.BufferLines(), rows) {
			t.Fatalf("visible notice = %v, want %q", v, rows)
		}
		if v.FgColor != theme.PageText || v.BgColor != theme.FooterBackground || g.CurrentView() != nil {
			t.Fatal("notice changed focus or did not use the full theme colors")
		}
	}
	hidden := image.Rectangle{}
	notice.Show(theme, post, "Text copied to clipboard")
	draw(80, 24, image.Rect(25, 11, 55, 14),
		"╭────────────────────────────╮",
		"│  Text copied to clipboard  │",
		"╰────────────────────────────╯")
	old := afterHold()
	notice.Show(theme, post, "Directory added to favorites", "/home/ada/Books")
	old()
	rows := []string{
		"╭────────────────────────────────╮",
		"│  Directory added to favorites  │",
		"│  /home/ada/Books               │",
		"╰────────────────────────────────╯",
	}
	draw(80, 24, image.Rect(23, 10, 57, 14), rows...)
	draw(33, 4, hidden)
	draw(34, 3, hidden)
	draw(34, 4, image.Rect(0, 0, 34, 4), rows...)

	notice.Show(theme, post, "OK", "界\n\x1b[0m")
	draw(12, 4, hidden)
	draw(13, 4, image.Rect(0, 0, 13, 4),
		"╭───────────╮",
		"│  OK       │",
		"│  界   [0m  │",
		"╰───────────╯")
	pending := afterHold()
	notice.Dismiss()
	pending()
	draw(80, 24, hidden)

	notice.Show(theme, post, "active")
	notice.Show(theme, post, "")
	draw(80, 24, hidden)
	notice.Show(theme, post, "active")
	notice.Show(theme, nil, "missing scheduler")
	draw(80, 24, hidden)
	clock.Advance(2 * time.Second)
	if len(posted) != 0 {
		t.Fatal("a cancelled or empty notice posted an update")
	}
}

func TestNoticeDelayedUpdate(t *testing.T) {
	var clock uitest.Clock
	notice := ui.Notice{Clock: &clock}
	defer notice.Dismiss()
	var updates []func()
	notice.Show(ui.Themes[0], func(f func()) { updates = append(updates, f) }, "OK")
	clock.Advance(time.Second)
	if len(updates) != 1 {
		t.Fatalf("got %d updates, want one queued fade", len(updates))
	}
	// The UI receives the first fade after two frame deadlines have passed.
	clock.Advance(250 * time.Millisecond)
	updates[0]()
	clock.Advance(49 * time.Millisecond)
	if len(updates) != 1 {
		t.Fatal("timer fired before the next frame boundary")
	}
	clock.Advance(time.Millisecond)
	if len(updates) != 2 {
		t.Fatal("delayed callback shifted the next frame deadline")
	}
	g := new(gocui.Gui)
	clock.Advance(199 * time.Millisecond)
	if bounds, err := notice.Draw(g, 80, 24); err != nil || bounds.Empty() {
		t.Fatalf("notice missing before expiry: %v, %v", bounds, err)
	}
	clock.Advance(time.Millisecond)
	if bounds, err := notice.Draw(g, 80, 24); err != nil || !bounds.Empty() {
		t.Fatalf("notice still visible at expiry: %v, %v", bounds, err)
	}
	updates[1]()
	clock.Advance(time.Second)
	if len(updates) != 2 {
		t.Fatal("stale update restarted the expired timer")
	}
}

func TestNoticeCombiningMarks(t *testing.T) {
	var notice ui.Notice
	defer notice.Dismiss()
	g := new(gocui.Gui)
	notice.Show(ui.Themes[0], func(func()) {}, "/Cafe\u0301\u0338")
	wantBounds := image.Rect(30, 11, 49, 14)
	wantRow := "│  /Café<U+0338>  │"
	if runewidth.EastAsianWidth {
		wantBounds = image.Rect(30, 11, 50, 14)
		wantRow = "│  /Café <U+0338>  │"
	}
	bounds, err := notice.Draw(g, 80, 24)
	if err != nil || bounds != wantBounds {
		t.Fatalf("notice bounds %v, %v", bounds, err)
	}
	pane, err := g.ViewByPosition(40, 12)
	if err != nil || pane.BufferLines()[1] != wantRow {
		t.Fatalf("notice row = %v, %v", pane, err)
	}
}
