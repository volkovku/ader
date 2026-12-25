package tui

import (
	"path/filepath"

	"ader/internal/tui/bookdialog"
	"ader/internal/tui/favorites"
	"ader/internal/tui/filepicker"
	"ader/internal/tui/navigation"

	"github.com/jroimartin/gocui"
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
			_, height := g.Size()
			rows := (bookdialog.BookDialogView{}).Rows(height, r.opener.Message())
			return r.bookDialogInput(action, r.post, rows)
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
		return (bookdialog.BookDialogView{Destination: FileSystemDialog}).Bind(g.SetKeybinding, input, register)
	}
	for _, destination := range []BookDialogKind{RecentBooksDialog, FileSystemDialog, LibraryDialog} {
		view := bookdialog.BookDialogView{Destination: destination}
		bind := func(pane string, key any, mod gocui.Modifier, handler func(*gocui.Gui, *gocui.View) error) error {
			return r.bindRoute(destination.RouteName(), pane, key, mod, handler)
		}
		if err := view.Bind(bind, input, register); err != nil {
			return err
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
		return bookdialog.IsDialogRoute(route.Name) || route.Name == libraryAddView || route.Name == favorites.Pane || route.Name == favorites.RemovePane || route.Name == filepicker.NewDirectoryPane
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
	if d.Destination == LibraryDialog {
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

func (r *AppPresenter) beginBookDialog(destination BookDialogKind) {
	r.opener.Open(destination, r.initialBrowseDir())
	name := destination.RouteName()
	r.pushRoute(name, r.opener.PresenterForRoute(name))
}

func (r *terminalView) drawBookDialog(g *gocui.Gui, theme Theme) error {
	if !r.opener.Active {
		return nil
	}
	route := r.stack.Find(func(route *navigation.Route) bool { return bookdialog.IsDialogRoute(route.Name) })
	view := bookdialog.NewView(&r.opener, r.opener.Destination.RouteName(), nil)
	if route != nil && route.View != nil {
		view = route.View.(bookdialog.BookDialogView)
	}
	if err := view.Draw(g, &r.opener, theme, r.libraryScreen != nil); err != nil {
		return err
	}
	if r.opener.Active {
		return DeleteDialogPane(g, PreviewView)
	}
	return nil
}
