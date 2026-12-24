package tui

import (
	"ader/internal/library"
	"ader/internal/tui/libraryui"
	"context"
	"github.com/jroimartin/gocui"
)

func (r *terminalView) finishLibraryBookMenu(g *gocui.Gui, apply bool) error {
	s := r.libraryScreen
	if s == nil || s.BookMenu == nil {
		return nil
	}
	if !apply {
		return r.escapeLibraryScreen(g)
	}
	if err := r.confirmLibraryBookMenu(r.libraryEvents(g)); err != nil {
		return err
	}
	if r.libraryScreen == nil {
		return r.clearOpenedLibrary(g)
	}
	if r.exportPresenter() != nil {
		return DeleteDialogPane(g, LibraryBookMenuPane)
	}
	if s.BookMenu != nil {
		return r.drawLibraryBookMenu(g, r.activeTheme())
	}
	return r.clearLibraryMenu(g, LibraryBookMenuPane)
}

func (r *terminalView) openLibraryBook(ctx context.Context, g *gocui.Gui, id library.EntryID) error {
	if err := r.readLibraryBook(ctx, id); err != nil {
		return err
	}
	if r.libraryScreen == nil {
		return r.clearOpenedLibrary(g)
	}
	return nil
}

func (r *terminalView) clearOpenedLibrary(g *gocui.Gui) error {
	if err := r.clearLibraryScreen(g); err != nil {
		return err
	}
	return clearBookDialog(g)
}

func (r *terminalView) drawLibraryBookMenu(g *gocui.Gui, theme Theme) error {
	return (libraryui.LibraryBookMenuView{}).Draw(g, theme, r.libraryScreen)
}
