package help

import (
	"fmt"
	"strings"

	"ader/internal/tui/bookdialog"
	"ader/internal/tui/navigation"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

type HelpView struct {
	navigation.View
}

type Context struct {
	Favorites, FavoriteSearch              bool
	Bookmarks, BookmarkSearch              bool
	Themes, Chapters, ChapterSearch, Books bool
	Destination                            bookdialog.BookDialogKind
	Loaded, Narration, Selecting           bool
}

const HelpPane = "help"

func HelpFits(width, height int) bool {
	return width >= 12 && height >= 4
}

type HelpContentLayout struct {
	Title   string
	Keys    []string
	Compact bool
	Inner   int
}

func ChapterHelpLayout(searching bool, width int) HelpContentLayout {
	layout := HelpContentLayout{Title: "Chapters", Keys: []string{
		"↑ / ↓        Select chapter",
		"PgUp / PgDn  Move by a page",
		"Enter        Go to chapter",
		"/            Search chapters",
		"n / N        Next / previous match",
		"Esc          Close chapters",
	}}
	compactKeys := []string{
		"↑↓ Sel",
		"PgUp ↑",
		"PgDn ↓",
		"↵ Jump",
		"/ Find",
		"n Next",
		"N Prev",
		"Esc Close",
	}
	if searching {
		layout.Title = "Chapter search"
		layout.Keys = []string{
			"Enter        Search pattern",
			"Backspace    Delete character",
			"Esc          Close help",
		}
		compactKeys = []string{
			"↵ Find",
			"⌫ Del",
			"Esc Close",
		}
	}
	return fitPassageHelp(layout, compactKeys, width)
}

func fitPassageHelp(layout HelpContentLayout, compactKeys []string, width int) HelpContentLayout {
	interior := max(1, width-2)
	fullInner := max(1, interior-1)
	fits := true
	for _, line := range layout.Keys {
		if runewidth.StringWidth(line) > fullInner {
			fits = false
			break
		}
	}
	if fits {
		layout.Inner = fullInner
		return layout
	}
	layout.Keys = compactKeys
	layout.Compact = true
	layout.Inner = interior
	return layout
}

func (c Context) Layout(width int) HelpContentLayout {
	if c.Themes {
		return HelpContentLayout{Title: "Themes", Keys: []string{"↑ / ↓      Preview theme", "Enter      Apply theme", "Esc        Cancel preview"}, Inner: width - 4}
	}
	if c.Favorites {
		layout := HelpContentLayout{Title: "Favorites", Keys: []string{
			"↑ / ↓        Select directory",
			"PgUp / PgDn  Move by a page",
			"Enter        Open directory",
			"d / Delete   Ask to remove favorite",
			"             y Remove  n / Esc Cancel",
			"/            Search paths",
			"n / N        Next / previous match",
			"Esc          Close Favorites",
		}}
		compact := []string{"↑↓ Sel", "PgUp ↑", "PgDn ↓", "↵ Open", "d Ask", "Delete", "y Remove", "n/Esc Cancel", "/ Find", "n Next", "N Prev", "Esc Close"}
		if c.FavoriteSearch {
			layout.Title = "Favorites search"
			layout.Keys = []string{"Enter        Search pattern", "Backspace    Delete character", "Esc          Close Favorites"}
			compact = []string{"↵ Find", "⌫ Del", "Esc Close"}
		}
		return fitPassageHelp(layout, compact, width)
	}
	if c.Bookmarks {
		return bookmarkHelpLayout(c.BookmarkSearch, width)
	}
	if c.Chapters {
		return ChapterHelpLayout(c.ChapterSearch, width)
	}
	if c.Books {
		var keys []string
		switch c.Destination {
		case bookdialog.RecentBooksDialog:
			keys = []string{"↑ / ↓        Select book", "Enter        Open book"}
		case bookdialog.FileSystemDialog:
			keys = []string{"↑ / ↓        Select entry", "Enter        Open entry", "a            Add directory as library", "Backspace    Parent directory", "c            Launch directory", "h            Home directory", "m            Toggle file labels", "PgUp / PgDn  Move by a page", "A            New directory", "b            Favorite selected folder", "B            Open Favorites"}
		case bookdialog.LibraryDialog:
			keys = []string{"↑ / ↓        Select library", "Enter        Open catalog"}
		}
		if c.Destination != bookdialog.FileSystemDialog {
			keys = append(keys, "PgUp / PgDn  Move by a page")
		}
		return HelpContentLayout{Title: c.Destination.Title(), Keys: append(keys, "Esc          Close"), Inner: width - 4}
	}
	if c.Selecting {
		keys := []string{
			"← / → / ↑ / ↓   Move caret",
			"Ctrl+← / →      Move by word",
			"Home / End      Start / end of line",
			"[ / ]           Start / end of paragraph",
			"Shift + move    Extend selection",
			"v               Toggle Shift",
			"c               Copy selected text",
			"b               Bookmark selection",
			"t               Translate selected text",
			"Shift+T         Open Google Translate",
			"q / Esc         Leave selection",
		}
		for _, key := range keys {
			if runewidth.StringWidth(key) > width-4 {
				return HelpContentLayout{Title: "Selection", Keys: keys, Compact: true, Inner: width - 2}
			}
		}
		return HelpContentLayout{Title: "Selection", Keys: keys, Inner: width - 4}
	}
	var keys []string
	if c.Loaded {
		keys = append(keys,
			"j / → / PgDn    Next page or spread",
			"k / ← / PgUp    Previous page or spread",
			"c               Open Chapters",
			"v               Select text / Toggle Shift",
			"B               Open Bookmarks",
			"Tab / Shift+Tab Next / previous link",
			"Enter           Follow selected link",
			"Esc / q / arrow Close link preview",
			", / .           Back / forward after a jump",
			"/               Search current book",
			"n / N           Resume search forward / backward",
			"q / Esc         Leave selection",
			"t in selection  Translate selected text",
			"Shift+T in selection  Open Google Translate",
		)
		if c.Narration {
			keys = append(keys, "s               Read aloud / stop", "Space           Pause / resume speech", "Tab / Shift+Tab Change phrase while active")
		}
	}
	return HelpContentLayout{Title: "Reader", Keys: append(keys,
		"o / Esc         Open navigation menu",
		"q / Ctrl+C      Quit",
		"r               Open Recent books",
		"f               Open File System",
		"L               Open Library",
		"l               Toggle page layout",
		"t               Choose theme",
	), Inner: width - 4}
}

func WrapHelpKey(key string, width int) []string {
	if width < 1 {
		return []string{key}
	}
	var rows []string
	line := ""
	for _, word := range strings.Fields(key) {
		candidate := word
		if line != "" {
			candidate = line + " " + word
		}
		if runewidth.StringWidth(candidate) <= width {
			line = candidate
			continue
		}
		if line != "" {
			rows = append(rows, line)
		}
		line = runewidth.Truncate(word, width, "")
	}
	if line != "" {
		rows = append(rows, line)
	}
	return rows
}

func (v HelpView) Draw(g *gocui.Gui, theme ui.Theme, r *HelpPresenter, context Context) error {
	if !r.HelpOpen {
		return nil
	}
	g.Cursor = false
	w, h := g.Size()
	width := min(48, w)
	layout := context.Layout(width)
	title, keys, compact, inner := layout.Title, layout.Keys, layout.Compact, layout.Inner
	rows := keys
	if compact {
		rows = nil
		for _, key := range keys {
			rows = append(rows, WrapHelpKey(key, inner)...)
		}
	}
	height := min(len(rows)+2, h)
	visible := height - 2
	r.HelpTop = min(max(0, r.HelpTop), len(rows)-visible)
	footer := " Esc / ? Close "
	if compact {
		footer = " ?/Esc"
	}
	if visible < len(rows) {
		footer += " ↑ / ↓ Scroll "
	}
	viewport := ui.VerticalViewport{Rows: visible, Top: r.HelpTop, Count: len(rows)}
	view, err := ui.DialogPane(g, HelpPane, "[Help · "+title+"]", viewport.Footer(footer, width-2),
		(w-width)/2, (h-height)/2, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	for _, key := range rows[r.HelpTop : r.HelpTop+visible] {
		line := ui.PaneCells(runewidth.Truncate(key, inner, "…"))
		if !compact {
			line = " " + line
		}
		fmt.Fprintln(view, line)
	}
	_, err = g.SetCurrentView(HelpPane)
	return err
}

func (v HelpView) Bind(bind ui.Bind, input func(*gocui.Gui, HelpAction) error) error {
	return ui.BindActions(bind, HelpPane, input, []ui.KeyAction[HelpAction]{
		{Key: gocui.KeyEsc, Action: DismissHelp},
		{Key: gocui.KeyArrowUp, Action: ScrollHelpUp},
		{Key: gocui.KeyArrowDown, Action: ScrollHelpDown},
	})
}

func (v HelpView) BindToggle(bind ui.Bind, toggle func(*gocui.Gui, *gocui.View) error) error {
	return bind("", '?', gocui.ModNone, toggle)
}

func bookmarkHelpLayout(searching bool, width int) HelpContentLayout {
	layout := HelpContentLayout{Title: "Bookmarks", Keys: []string{
		"↑ / ↓        Select bookmark",
		"PgUp / PgDn  Move by a page",
		"Enter        Jump to passage",
		"d / Delete   Ask to delete bookmark",
		"             y Delete  n / Esc Cancel",
		"/            Search passages",
		"n / N        Next / previous match",
		"Esc          Close bookmarks",
	}}
	compact := []string{"↑↓ Sel", "PgUp ↑", "PgDn ↓", "↵ Jump", "d Ask", "Delete", "y Del", "n/Esc Cancel", "/ Find", "n Next", "N Prev", "Esc Close"}
	if searching {
		layout.Title = "Bookmark search"
		layout.Keys = []string{"Enter        Search pattern", "Backspace    Delete character", "Esc          Close bookmarks"}
		compact = []string{"↵ Find", "⌫ Del", "Esc Close"}
	}
	return fitPassageHelp(layout, compact, width)
}
