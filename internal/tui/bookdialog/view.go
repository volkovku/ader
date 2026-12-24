package bookdialog

import (
	"ader/internal/book"
	"ader/internal/history"
	"ader/internal/tui/navigation"
	"ader/internal/tui/ui"
	"fmt"
	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

type BookDialogView struct {
	Destination BookDialogKind
	presenter   listPresenter
	navigation.View
}

const (
	BookDialogMinWidth  = 8
	BookDialogMinHeight = 7 // Frame, two margins, and three list rows.
)

func (v BookDialogView) Rows(terminalHeight int, message string) int {
	return listRows(min(terminalHeight, max(8, terminalHeight*3/4)), message)
}

func listRows(height int, message string) int {
	rows := height - 4 // Frame and vertical padding.
	if message != "" {
		rows--
	}
	return max(0, rows)
}

func (v BookDialogView) Draw(g *gocui.Gui, d *BookDialogPresenter, theme ui.Theme, libraryOpen bool) error {
	if !d.Active {
		return nil
	}
	w, h := g.Size()
	width, height := min(w, 88), min(h, max(8, h*3/4))
	x, y := (w-width)/2, (h-height)/2
	presenter := v.presenter
	if presenter == nil {
		presenter = d.presenter(v.Destination)
	}
	title := "[" + v.Destination.Title() + "]"
	rows := listRows(height, presenter.state().message)
	empty := "No books or folders"
	switch v.Destination {
	case RecentBooksDialog:
		empty = "No recent books"
	case FileSystemDialog:
		if room := width - 2 - ui.PaneTextWidth(title) - 1; d.Dir != "" && room > 0 {
			dir := directoryTitle(d.Dir)
			if ui.PaneTextWidth(dir) > room {
				dir = "…" + string(filepath.Separator) + directoryTitle(filepath.Base(d.Dir))
			}
			title += " " + ui.TruncatePaneText(dir, room, "…")
		}
	case LibraryDialog:
		empty = "No libraries"
	}
	list, count := presenter.list()
	visible := *list
	visible.Fit(count, rows)
	if !libraryOpen {
		*list = visible
	}
	// The list paints its own margins inside the full dialog pane.
	viewport := ui.VerticalViewport{Rows: rows, Top: visible.Top, Count: count}
	bar := append([]string{""}, viewport.Scrollbar()...)
	view, err := ui.InsetDialogPane(g, OpenView, title, viewport.Footer(presenter.footer(width), width-2),
		x, y, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor, 0, bar)
	if err != nil {
		return err
	}
	if _, err := g.SetCurrentView(OpenView); err != nil {
		return err
	}
	fmt.Fprintln(view, " ")
	drawBookList(presenter, g, view, visible, count, rows, theme.PageBorder, empty)
	return nil
}

// A zero-advance rune occupies a gocui cell but can shift the terminal frame.
// Compose accents for display and make any remaining marks or controls visible.
func directoryTitle(path string) string {
	var label strings.Builder
	for _, ch := range norm.NFC.String(DisplayOpenText(path)) {
		if unicode.IsMark(ch) || unicode.Is(unicode.Cf, ch) || runewidth.RuneWidth(ch) == 0 {
			fmt.Fprintf(&label, "<%U>", ch)
		} else {
			label.WriteRune(ch)
		}
	}
	return label.String()
}

func NewView(dialog *BookDialogPresenter, route string, navigationView navigation.View) BookDialogView {
	destination := DialogForRoute(route)
	return BookDialogView{Destination: destination, presenter: dialog.presenter(destination), View: navigationView}
}

func (d *BookDialogPresenter) DrawBookList(g *gocui.Gui, v *gocui.View, rows int, leaderColor gocui.Attribute) {
	presenter := d.presenter(d.Destination)
	list, count := presenter.list()
	if d.Message() != "" {
		rows--
	}
	list.Fit(count, rows)
	drawBookList(presenter, g, v, *list, count, rows, leaderColor, "No books or folders")
}

func drawBookList(presenter listPresenter, g *gocui.Gui, v *gocui.View, list ui.OpenList, count, rows int, leaderColor gocui.Attribute, empty string) {
	w, _ := v.Size()
	width := w - 2
	message := presenter.state().message
	presenter.prepare(g, rows, width)
	colors := rowColors{v.FgColor, v.BgColor, leaderColor}
	for row := 0; row < rows; row++ {
		i := list.Top + row
		text := " "
		switch {
		case i < count:
			text = presenter.row(i, width, i == list.Selected, colors)
		case row == 0 && count == 0:
			text = runewidth.Truncate(empty, width, "…")
		}
		fmt.Fprintln(v, " "+ui.PaneCells(text))
	}
	if message != "" {
		fmt.Fprintln(v, " "+ui.PaneCells(runewidth.Truncate(DisplayOpenText(message), width, "…")))
	}
	fmt.Fprint(v, " ")
}

func (t *listState) prepare(*gocui.Gui, int, int) {}

func (f *BookFilesPresenter) prepare(g *gocui.Gui, rows, width int) {
	if rows <= 0 || len(f.Files) == 0 {
		f.StopFileScroll()
	} else if f.active {
		entry := f.Files[f.FilesList.Selected]
		f.UpdateFileScroll(g, entry.Path, f.FileLabel(entry), FileLabelWidth(width, entry.Format))
	}
}

type rowColors struct{ foreground, background, leader gocui.Attribute }

func (r *BookRecentsPresenter) row(index, width int, selected bool, colors rowColors) string {
	title, dots, progress := RecentBookColumns(r.Recents[index], width)
	fg, bg := colors.foreground, colors.background
	if selected {
		fg, bg = bg, fg
	}
	return fmt.Sprintf("\x1b[48;5;%dm\x1b[38;5;%dm%s\x1b[38;5;%dm%s\x1b[38;5;%dm%s\x1b[0m",
		bg-1, fg-1, title, colors.leader-1, dots, fg-1, progress)
}

func (f *BookFilesPresenter) row(index, width int, selected bool, colors rowColors) string {
	return highlightRow(f.FileLine(index, width), width, selected, colors.foreground)
}

func (l *BookLibrariesPresenter) row(index, width int, selected bool, colors rowColors) string {
	return highlightRow(runewidth.Truncate(LibraryLabel(l.Libraries[index]), width, "…"), width, selected, colors.foreground)
}

func highlightRow(text string, width int, selected bool, color gocui.Attribute) string {
	if selected {
		return HighlightOpenRow(runewidth.FillRight(text, width), color)
	}
	return text
}

func (r *BookRecentsPresenter) footer(int) string {
	return " Enter Open  Esc Close "
}

func (l *BookLibrariesPresenter) footer(int) string { return " Enter Open catalog  Esc Close " }

func (f *BookFilesPresenter) footer(width int) string {
	add := " a Add library"
	if width-2 < len(add) {
		add = " a Add"
	}
	label := "  m Filename "
	if f.ShowFilename {
		label = "  m Author/title "
	}
	return add + "  Enter Open  c Launch dir  h Home  Esc Close" + label
}

func (d *BookFilesPresenter) FileLine(i, width int) string {
	entry := d.Files[i]
	title := d.FileLabel(entry)
	labelWidth := FileLabelWidth(width, entry.Format)
	if d.FileScroll != nil && i == d.FilesList.Selected {
		title = runewidth.Truncate(d.FileScroll.Text[d.FileScroll.Offset:], labelWidth, "")
	} else if labelWidth > 0 {
		title = runewidth.Truncate(title, labelWidth, "…")
	} else {
		title = ""
	}
	if entry.Format == "" {
		return title
	}
	if room := width - len(entry.Format); room > 0 {
		return runewidth.FillRight(title, room) + entry.Format
	}
	return runewidth.Truncate(entry.Format, width, "")
}

func (d *BookFilesPresenter) FileLabel(entry FileEntry) string {
	if entry.Directory {
		return DisplayOpenText(entry.Name) + string(filepath.Separator)
	}
	if d.ShowFilename {
		return DisplayOpenText(entry.Name)
	}
	title := entry.DisplayTitle()
	if entry.Author != "" {
		title = entry.Author + " · " + title
	}
	if entry.SeriesNumber != nil {
		title = entry.SeriesNumber.String() + " · " + title
	}
	return DisplayOpenText(title)
}

func FileLabelWidth(width int, format string) int {
	if format == "" {
		return width
	}
	return max(0, width-len(format)-1)
}

func (e FileEntry) DisplayTitle() string {
	if e.Title != "" {
		return e.Title
	}
	return e.Name
}

func LocationFallbackTitle(location book.Location) string {
	if location.Member != "" {
		if slash := strings.LastIndexByte(location.Member, '/'); slash >= 0 {
			return location.Member[slash+1:]
		}
		return location.Member
	}
	return filepath.Base(location.Path)
}

func RecentBookColumns(recent history.RecentBook, width int) (string, string, string) {
	title := recent.Title
	if title == "" {
		title = LocationFallbackTitle(book.Location{Path: recent.Path, Member: recent.Member})
	}
	if recent.Author != "" {
		title = recent.Author + " · " + title
	}
	progress := "—"
	if recent.ProgressPercent != nil {
		progress = strconv.FormatFloat(*recent.ProgressPercent, 'f', -1, 64) + "%"
	}
	room := width - runewidth.StringWidth(progress)
	if room < 3 {
		return strings.Repeat(" ", max(0, room)), "", runewidth.Truncate(progress, width, "")
	}
	title = runewidth.Truncate(DisplayOpenText(title), room-3, "")
	dots := strings.Repeat(".", room-2-runewidth.StringWidth(title))
	return title + " ", dots, " " + progress
}

func DisplayOpenText(text string) string {
	return ui.SanitizeText(text)
}

func HighlightOpenRow(text string, color gocui.Attribute) string {
	return fmt.Sprintf("\x1b[38;5;%d;7m%s\x1b[0m", color-1, text)
}

func (v BookDialogView) Focus(g *gocui.Gui) error {
	_, err := g.SetCurrentView(OpenView)
	if err == gocui.ErrUnknownView {
		return nil
	}
	return err
}

func (v BookDialogView) Bind(
	bind func(string, any, gocui.Modifier, func(*gocui.Gui, *gocui.View) error) error,
	input func(*gocui.Gui, Action) error,
	register func(*gocui.Gui) error,
) error {
	type keyAction struct {
		key    any
		action Action
	}
	bindings := []keyAction{
		{gocui.KeyEsc, DismissBookDialog},
		{gocui.KeyArrowUp, PreviousBook}, {gocui.KeyArrowDown, NextBook},
		{gocui.KeyPgup, PreviousBookPage}, {gocui.KeyPgdn, NextBookPage},
		{gocui.KeyEnter, SelectBook},
	}
	if v.Destination == FileSystemDialog {
		bindings = append(bindings,
			keyAction{'c', BrowseWorkingDirectory},
			keyAction{gocui.KeyBackspace, BrowseParentDirectory},
			keyAction{gocui.KeyBackspace2, BrowseParentDirectory},
			keyAction{'h', BrowseHomeDirectory},
			keyAction{'m', ToggleFileNames},
		)
		if err := bind(OpenView, 'a', gocui.ModNone, func(g *gocui.Gui, _ *gocui.View) error {
			return register(g)
		}); err != nil {
			return err
		}
	}
	for _, binding := range bindings {
		action := binding.action
		if err := bind(OpenView, binding.key, gocui.ModNone, func(g *gocui.Gui, _ *gocui.View) error {
			return input(g, action)
		}); err != nil {
			return err
		}
	}
	return nil
}
