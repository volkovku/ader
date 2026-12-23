package tui

import (
	"ader/internal/tui/libraryui"
	"github.com/jroimartin/gocui"
)

func (r *terminalView) librarySortShortcut(g *gocui.Gui) error {
	s := r.libraryScreen
	if s == nil || s.SortMenu != nil || s.BookMenu != nil {
		return nil
	}
	r.pressLibrarySort(r.libraryEvents(g))
	SetLibraryCursor(g, s)
	if g == nil || s == nil || s.SortMenu == nil {
		return nil
	}
	g.Cursor = false
	if err := r.drawLibrarySort(g, r.activeTheme()); err != nil {
		s.DismissSort(false, nil)
		_ = DeleteDialogPane(g, LibrarySortPane)
		return err
	}
	return nil
}

func (r *terminalView) librarySearchShortcut(g *gocui.Gui) error {
	r.pressLibrarySearch(r.libraryEvents(g))
	SetLibraryCursor(g, r.libraryScreen)
	return nil
}

func (r *terminalView) closeLibrarySort(g *gocui.Gui, apply bool) error {
	s := r.libraryScreen
	if s == nil || s.SortMenu == nil {
		return nil
	}
	if !apply {
		return r.escapeLibraryScreen(g)
	}
	r.dismissLibrarySort(true, r.libraryEvents(g))
	return r.clearLibraryMenu(g, LibrarySortPane)
}

func (r *terminalView) drawLibrarySort(g *gocui.Gui, theme Theme) error {
	return (libraryui.LibrarySortView{}).Draw(g, theme, r.libraryScreen)
}
