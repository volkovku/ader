package bookdialog

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"ader/internal/book"
	"ader/internal/history"
	"ader/internal/tui/filepicker"
	"ader/internal/tui/navigation"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

type BookDialogView struct {
	Destination BookDialogKind
	presenter   listPresenter
	navigation.View
}

const (
	BookDialogMinWidth  = ui.ListDialogMinWidth
	BookDialogMinHeight = ui.ListDialogMinHeight
)

func (v BookDialogView) Rows(terminalHeight int, message string) int {
	return ui.ListDialogRows(terminalHeight, message)
}

func (v BookDialogView) Draw(g *gocui.Gui, d *BookDialogPresenter, theme ui.Theme, libraryOpen bool) error {
	if !d.Active {
		return nil
	}
	presenter := v.presenter
	if presenter == nil {
		presenter = d.presenter(v.Destination)
	}
	if files, ok := presenter.(*BookFilesPresenter); ok {
		picker := files.filePickerView()
		picker.Covered = libraryOpen || !files.Active
		return picker.Draw(g, theme)
	}
	list := bookList(presenter, rowColors{theme.FooterText, theme.FooterBackground, theme.PageBorder})
	list.Pane = OpenView
	list.Title = "[" + v.Destination.Title() + "]"
	list.Footer = " Enter Open  Esc Close "
	list.Empty = "No recent books"
	if v.Destination == LibraryDialog {
		list.Footer = " Enter Open catalog  Esc Close "
		list.Empty = "No libraries"
	}
	if libraryOpen {
		visible := *list.List
		list.List = &visible
	}
	return list.Draw(g, theme)
}

func NewView(dialog *BookDialogPresenter, route string, navigationView navigation.View) BookDialogView {
	destination := DialogForRoute(route)
	return BookDialogView{Destination: destination, presenter: dialog.presenter(destination), View: navigationView}
}

func bookList(presenter listPresenter, colors rowColors) ui.ListDialog {
	list, count := presenter.list()
	return ui.ListDialog{
		List: list, Count: count, Diagnostic: *presenter.diagnostic(),
		Row: func(index, width int, selected bool) string {
			return presenter.row(index, width, selected, colors)
		},
	}
}

func (d *BookDialogPresenter) DrawBookList(g *gocui.Gui, v *gocui.View, rows int, leaderColor gocui.Attribute) {
	list := bookList(d.presenter(d.Destination), rowColors{v.FgColor, v.BgColor, leaderColor})
	list.Empty = "No books or folders"
	if d.Message() != "" {
		rows--
	}
	list.List.Fit(list.Count, rows)
	list.DrawRows(v, rows)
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

func bookFilesView() filepicker.FilePickerView[bookMetadata] {
	return filepicker.FilePickerView[bookMetadata]{
		Pane:         OpenView,
		Favorites:    true,
		NewDirectory: true,
		Title:        FileSystemDialog.Title(),
		Empty:        "No books or folders",
		Current:      &filepicker.DirectoryBinding{Key: 'a', Hint: "Add library", ShortHint: "Add"},
	}
}

func (f *BookFilesPresenter) filePickerView() filepicker.FilePickerView[bookMetadata] {
	view := bookFilesView()
	view.Picker = &f.FilePickerPresenter
	view.Label = f.bookLabel
	view.ExtraHint = "m Filename"
	if f.ShowFilename {
		view.ExtraHint = "m Author/title"
	}
	return view
}

func (d *BookFilesPresenter) FileLine(i, width int) string {
	return d.filePickerView().FileLine(i, width)
}

func (d *BookFilesPresenter) FileLabel(entry FileEntry) string {
	label, _ := d.filePickerView().LabelFor(entry)
	return label
}

func (d *BookFilesPresenter) bookLabel(entry FileEntry) (string, string) {
	if d.ShowFilename {
		return entry.Name, entry.Data.Format
	}
	title := displayTitle(entry)
	if entry.Data.Author != "" {
		title = entry.Data.Author + " · " + title
	}
	if entry.Data.SeriesNumber != nil {
		title = entry.Data.SeriesNumber.String() + " · " + title
	}
	return title, entry.Data.Format
}

func displayTitle(e FileEntry) string {
	if e.Data.Title != "" {
		return e.Data.Title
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
	bind ui.Bind,
	input func(*gocui.Gui, Action) error,
	register func(*gocui.Gui) error,
) error {
	if v.Destination == FileSystemDialog {
		err := bookFilesView().BindNavigation(bind, func(g *gocui.Gui, action filepicker.Action) error {
			if action == filepicker.CurrentDirectory {
				return register(g)
			}
			return input(g, Action(action))
		})
		if err != nil {
			return err
		}
		return ui.BindActions(bind, OpenView, input, []ui.KeyAction[Action]{{Key: 'm', Action: ToggleFileNames}})
	}
	return ui.BindActions(bind, OpenView, input, []ui.KeyAction[Action]{
		{Key: gocui.KeyEsc, Action: DismissBookDialog},
		{Key: gocui.KeyArrowUp, Action: PreviousBook},
		{Key: gocui.KeyArrowDown, Action: NextBook},
		{Key: gocui.KeyPgup, Action: PreviousBookPage},
		{Key: gocui.KeyPgdn, Action: NextBookPage},
		{Key: gocui.KeyEnter, Action: SelectBook},
	})
}
