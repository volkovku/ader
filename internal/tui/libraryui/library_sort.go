package libraryui

import (
	"ader/internal/library"
	"ader/internal/tui/bookdialog"
	"ader/internal/tui/navigation"
	"ader/internal/tui/ui"
	"fmt"
	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

const (
	LibrarySortPane     = "library-sort"
	LibraryDefaultOrder = library.BookOrderAuthor
)

type LibrarySortPresenter struct {
	screenLifecycle
	Selected library.BookOrder
}

var LibrarySortOptions = [...]string{
	"Author",
	"Series",
	"Title",
}

func (menu *LibrarySortPresenter) SelectionIndex() int {
	index := int(menu.Selected) - int(library.BookOrderAuthor)
	if index < 0 || index >= len(LibrarySortOptions) {
		return 0
	}
	return index
}

func (s *LibrarySearchPresenter) ApplySortOrder(order library.BookOrder, enqueue func(func())) {
	if s == nil || order == s.Order {
		return
	}
	keep := library.EntryID{}
	if entry, ok := s.SelectedBook(); ok {
		keep = entry.ID
	}
	s.Order = order
	s.RequestSearch(0, keep, enqueue)
}

func (s *LibrarySearchPresenter) MoveSort(step int) {
	if s == nil || s.SortMenu == nil {
		return
	}
	selected := s.SortMenu.Selected
	if selected < library.BookOrderAuthor || selected > library.BookOrderTitle {
		selected = LibraryDefaultOrder
	}
	index := int(selected) - int(library.BookOrderAuthor) + step
	index = max(0, min(index, len(LibrarySortOptions)-1))
	s.SortMenu.Selected = library.BookOrderAuthor + library.BookOrder(index)
}

type LibrarySortView struct {
	navigation.View
}

func (v LibrarySortView) Draw(g *gocui.Gui, theme ui.Theme, s *LibrarySearchPresenter) error {
	if g == nil {
		return nil
	}
	if s == nil || s.SortMenu == nil {
		return ui.DeleteDialogPane(g, LibrarySortPane)
	}
	w, h := g.Size()
	width := min(34, w)
	height := 5
	x, y := (w-width)/2, (h-height)/2
	footer := " Enter Apply  Esc Cancel "
	if width-2 < runewidth.StringWidth(footer) {
		footer = " Enter Esc"
	}
	view, err := ui.DialogPane(g, LibrarySortPane, "[Sort by]", footer,
		x, y, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	if frame, frameErr := g.View(LibrarySortPane + "-frame"); frameErr == nil {
		frame.ClipWideUnderlay = true
	}
	view.Editable = false
	columns, rows := view.Size()
	selected := s.SortMenu.SelectionIndex()
	for index, option := range LibrarySortOptions {
		if index >= rows {
			break
		}
		label := runewidth.Truncate(" "+option, max(0, columns), "…")
		if index == selected {
			label = bookdialog.HighlightOpenRow(runewidth.FillRight(label, max(0, columns)), view.FgColor)
		}
		fmt.Fprintln(view, ui.PaneCells(label))
	}
	if _, err := g.SetCurrentView(LibrarySortPane); err != nil {
		return err
	}
	g.Cursor = false
	return nil
}
