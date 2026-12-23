package tui

import (
	"ader/internal/tui/bookdialog"
	"ader/internal/tui/navigation"
	"github.com/jroimartin/gocui"
	"path/filepath"
)

func (r *terminalView) bindBookDialog(g *gocui.Gui) error {
	input := func(g *gocui.Gui, action BookDialogAction) error {
		if r.HelpOpen {
			return nil
		}
		switch action {
		case DismissBookDialog:
			return r.closeBookDialog(g)
		case SelectBook:
			return r.selectBook(g)
		default:
			return r.BookDialog(action)
		}
	}
	register := func(g *gocui.Gui) error {
		if r.HelpOpen {
			return nil
		}
		if err := r.LibraryInput(RegisterLibrary, 0); err != nil {
			return err
		}
		return r.drawLibraryAdd(g, r.activeTheme())
	}
	if r.bindings == nil {
		return (bookdialog.BookDialogView{Tab: FilesTab}).Bind(g.SetKeybinding, input, register)
	}
	for _, tab := range []BookTab{RecentsTab, FilesTab, LibrariesTab} {
		view := bookdialog.BookDialogView{Tab: tab}
		bind := func(pane string, key any, mod gocui.Modifier, handler func(*gocui.Gui, *gocui.View) error) error {
			return r.bindRoute(tab.RouteName(), pane, key, mod, handler)
		}
		if err := view.Bind(bind, input, register); err != nil {
			return err
		}
	}
	return nil
}

func (r *terminalView) showBookDialog(g *gocui.Gui, _ *gocui.View) error {
	if err := r.BookDialog(ShowBookDialog); err != nil || !r.opener.Active {
		return err
	}
	if g != nil {
		w, h := g.Size()
		if w >= BookDialogMinWidth && h >= BookDialogMinHeight {
			return r.drawBookDialog(g, r.activeTheme())
		}
	}
	return nil
}

func (r *AppPresenter) initialBrowseDir() string {
	if r.startDir != "" {
		return r.startDir
	}
	if r.bookPath != "" {
		return filepath.Dir(r.bookPath)
	}
	return r.workingDir
}

func (r *AppPresenter) dismissBookDialog() {
	if r.opener.Active && r.HelpOpen {
		r.HelpOpen = false
		r.popRoute(HelpPane)
	}
	r.opener.Active = false
	r.opener.StopFileScroll()
	r.opener.CancelLibraryAdd()
	r.stack.PopWhile(func(route *navigation.Route) bool {
		return bookdialog.IsTabRoute(route.Name) || route.Name == libraryAddView
	})
}

func (r *terminalView) closeBookDialog(g *gocui.Gui) error {
	if !r.opener.Active {
		return nil
	}
	if err := r.BookDialog(DismissBookDialog); err != nil || r.opener.Active {
		return err
	}
	return clearBookDialog(g)
}

func clearBookDialog(g *gocui.Gui) error {
	if g == nil {
		return nil
	}
	if _, err := g.View(libraryAddView); err == nil {
		g.Cursor = false
		if err := DeleteDialogPane(g, libraryAddView); err != nil {
			return err
		}
	}
	if _, err := g.SetCurrentView("status"); err != nil && err != gocui.ErrUnknownView {
		return err
	}
	if err := DeleteDialogPane(g, PreviewView); err != nil {
		return err
	}
	return DeleteDialogPane(g, OpenView)
}

func (r *terminalView) selectBook(g *gocui.Gui) error {
	d := &r.opener
	if d.Tab == LibrariesTab {
		return r.openLibraryScreen(g)
	}
	if err := r.BookDialog(SelectBook); err != nil {
		return err
	}
	if !d.Active {
		return clearBookDialog(g)
	}
	return nil
}

func (r *AppPresenter) beginBookDialog() {
	r.dismissBookDialog()
	r.opener.Open(r.initialBrowseDir())
	name := r.opener.Tab.RouteName()
	r.pushRoute(name, r.opener.TabPresenter(name))
}

func (r *terminalView) drawBookDialog(g *gocui.Gui, theme Theme) error {
	if !r.opener.Active {
		return nil
	}
	tab := r.stack.Find(func(route *navigation.Route) bool { return bookdialog.IsTabRoute(route.Name) })
	view := bookdialog.NewView(&r.opener, r.opener.Tab.RouteName(), nil)
	if tab != nil && tab.View != nil {
		view = tab.View.(bookdialog.BookDialogView)
	}
	if err := view.Draw(g, &r.opener, theme, r.libraryScreen != nil); err != nil {
		return err
	}
	if r.opener.Active {
		return DeleteDialogPane(g, PreviewView)
	}
	return nil
}
