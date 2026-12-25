package tui

import (
	"ader/internal/library"
	"ader/internal/tui/exportui"
	"ader/internal/tui/favorites"
	"ader/internal/tui/filepicker"
	"ader/internal/tui/libraryui"
	"ader/internal/tui/navigation"
	"errors"
	"github.com/jroimartin/gocui"
)

func (r *terminalView) openLibraryScreen(g *gocui.Gui) error {
	if g != nil {
		r.Width, r.Height = g.Size()
		r.viewportKnown = true
	}
	var enqueue func(func())
	if g != nil {
		enqueue = r.libraryEvents(g)
	}
	previous := r.libraryScreen
	if err := r.bookDialogInput(SelectBook, enqueue, 0); err != nil {
		return err
	}
	s := r.libraryScreen
	if g == nil || s == nil || s == previous {
		return nil
	}
	if err := r.drawLibraryScreen(g, r.activeTheme()); err != nil {
		r.dismissLibraryScreen()
		return err
	}
	return nil
}

func (r *AppPresenter) beginLibraryScreen(entry library.RegistryEntry, enqueue func(func())) error {
	directory := r.libraryDirectories[entry.Path]
	if directory == nil {
		var err error
		directory, err = library.NewDirectory(entry.Path)
		if err != nil {
			return err
		}
	}
	if r.viewportKnown && (r.Width < LibraryScreenMinWidth || r.Height < LibraryScreenMinHeight) {
		return errors.New("Enlarge the terminal")
	}
	s := &LibrarySearchPresenter{Source: directory, Entry: entry, Order: LibraryDefaultOrder}
	r.enterLibraryScreen(s)
	if enqueue != nil {
		s.StartIndex(directory.PrepareWithProgress, enqueue)
	}
	return nil
}

func (r *AppPresenter) enterLibraryScreen(s *LibrarySearchPresenter) {
	s.ConnectNavigation(libraryui.Navigation{
		SwitchTab: func(tab *LibrarySearchPresenter) {
			r.libraryScreen = tab
			r.switchRoute(tab.RouteName(), tab)
		},
		PushGroup: func(group *LibrarySearchPresenter) {
			r.libraryScreen = group
			r.pushRoute(group.RouteName(), group)
		},
		PopGroup: func(parent *LibrarySearchPresenter) {
			r.libraryScreen = parent
			r.popRoute(libraryui.LibraryGroupRoute)
		},
		PushSort:     func(menu *libraryui.LibrarySortPresenter) { r.pushRoute(LibrarySortPane, menu) },
		PushBookMenu: func(menu *libraryui.LibraryBookMenuPresenter) { r.pushRoute(LibraryBookMenuPane, menu) },
		PopMenu:      r.popRoute,
		Export:       r.beginExport,
	})
	r.libraryScreen = s
	r.pushRoute(s.RouteName(), s)
}

func (r *AppPresenter) dismissLibraryScreen() {
	s := r.libraryScreen
	if s == nil {
		return
	}
	s.StopResultScroll()
	s.CloseCatalog()
	s.SortMenu = nil
	s.BookMenu = nil
	if directory, ok := s.Source.(*library.Directory); ok && s.Entry.Path != "" {
		if directory.Status().INPX {
			if r.libraryDirectories == nil {
				r.libraryDirectories = make(map[string]*library.Directory)
			}
			r.libraryDirectories[s.Entry.Path] = directory
		} else if r.libraryDirectories != nil {
			delete(r.libraryDirectories, s.Entry.Path)
		}
	}
	r.libraryScreen = nil
	if r.favoriteRoute() != nil && r.HelpOpen {
		r.HelpOpen = false
		r.popRoute(HelpPane)
	}
	r.stack.PopWhile(func(route *navigation.Route) bool {
		return libraryui.IsSearchTab(route.Name) || libraryui.IsGroup(route.Name) ||
			route.Name == LibrarySortPane || route.Name == LibraryBookMenuPane || route.Name == exportui.Pane || route.Name == favorites.Pane || route.Name == favorites.RemovePane || route.Name == filepicker.NewDirectoryPane
	})
}

func (r *terminalView) closeLibraryScreen(g *gocui.Gui) error {
	if r.libraryScreen == nil {
		return nil
	}
	r.dismissLibraryScreen()
	return r.clearLibraryScreen(g)
}

func (r *terminalView) clearLibraryScreen(g *gocui.Gui) error {
	if g == nil {
		return nil
	}
	g.Cursor = false
	if err := DeleteDialogPane(g, LibrarySearchPane); err != nil {
		return err
	}
	if err := DeleteDialogPane(g, LibraryResultsView); err != nil {
		return err
	}
	if err := DeleteDialogPane(g, LibrarySortPane); err != nil {
		return err
	}
	if err := DeleteDialogPane(g, LibraryBookMenuPane); err != nil {
		return err
	}
	target := "status"
	if r.opener.Active {
		target = OpenView
	}
	if _, err := g.SetCurrentView(target); err != nil {
		if err != gocui.ErrUnknownView {
			return err
		}
		if target != "status" {
			if _, fallback := g.SetCurrentView("status"); fallback != nil && fallback != gocui.ErrUnknownView {
				return fallback
			}
		}
	}
	return nil
}

func (r *terminalView) escapeLibraryScreen(g *gocui.Gui) error {
	s := r.libraryScreen
	if s == nil {
		return nil
	}
	hadBookMenu, hadSortMenu := s.BookMenu != nil, s.SortMenu != nil
	if err := r.LibraryInput(DismissLibrary, 0); err != nil {
		return err
	}
	switch {
	case hadBookMenu:
		return r.clearLibraryMenu(g, LibraryBookMenuPane)
	case hadSortMenu:
		return r.clearLibraryMenu(g, LibrarySortPane)
	case r.libraryScreen == nil:
		return r.clearLibraryScreen(g)
	default:
		SetLibraryCursor(g, r.libraryScreen)
		return nil
	}
}

func (r *terminalView) clearLibraryMenu(g *gocui.Gui, name string) error {
	if g == nil {
		return nil
	}
	g.Cursor = false
	if err := DeleteDialogPane(g, name); err != nil {
		return err
	}
	if _, err := g.SetCurrentView(LibrarySearchPane); err != nil && err != gocui.ErrUnknownView {
		return err
	}
	SetLibraryCursor(g, r.libraryScreen)
	return nil
}

func (r *terminalView) bindLibraryScreen(g *gocui.Gui) error {
	input := func(g *gocui.Gui, action LibraryAction) error {
		switch action {
		case SelectLibraryResult:
			return r.openLibraryResult(g)
		case DismissLibrary:
			return r.escapeLibraryScreen(g)
		case LibrarySortShortcut:
			return r.librarySortShortcut(g)
		case LibrarySearchShortcut:
			return r.librarySearchShortcut(g)
		default:
			err := r.libraryInput(action, 0, r.libraryEvents(g))
			SetLibraryCursor(g, r.libraryScreen)
			return err
		}
	}
	if r.bindings == nil {
		if err := (libraryui.LibrarySearchView{}).Bind(g.SetKeybinding, input, false); err != nil {
			return err
		}
	}
	for _, route := range append(libraryui.SearchRoutes(), libraryui.LibraryGroupRoute) {
		if r.bindings == nil {
			break
		}
		bind := r.routeBinder(g, route)
		if err := (libraryui.LibrarySearchView{}).Bind(bind, input, route == libraryui.LibraryGroupRoute); err != nil {
			return err
		}
	}
	menu := func(apply func(*gocui.Gui, bool) error) func(*gocui.Gui, LibraryAction) error {
		return func(g *gocui.Gui, action LibraryAction) error {
			switch action {
			case SelectLibraryResult:
				return apply(g, true)
			case DismissLibrary:
				return apply(g, false)
			default:
				return r.LibraryInput(action, 0)
			}
		}
	}
	if err := (libraryui.LibrarySortView{}).Bind(r.routeBinder(g, LibrarySortPane), menu(r.closeLibrarySort)); err != nil {
		return err
	}
	return (libraryui.LibraryBookMenuView{}).Bind(r.routeBinder(g, LibraryBookMenuPane), menu(r.finishLibraryBookMenu))
}

func (r *terminalView) libraryEvents(g *gocui.Gui) func(func()) {
	if r.events.wake != nil {
		return r.post
	}
	return LibraryEnqueue(g)
}

func (r *terminalView) editLibraryScreen(key gocui.Key, ch rune, g *gocui.Gui) {
	action, ch := LibraryTextInput(key, ch)
	var enqueue func(func())
	if g != nil {
		enqueue = r.libraryEvents(g)
	}
	_ = r.libraryInput(action, ch, enqueue)
	SetLibraryCursor(g, r.libraryScreen)
}

func LibraryTextInput(key gocui.Key, ch rune) (LibraryAction, rune) {
	switch key {
	case gocui.KeyBackspace, gocui.KeyBackspace2:
		return DeleteLibraryCharacter, 0
	case gocui.KeySpace:
		return EditLibraryText, ' '
	default:
		return EditLibraryText, ch
	}
}

func (r *terminalView) openLibraryResult(g *gocui.Gui) error {
	s := r.libraryScreen
	if s == nil || s.BookMenu != nil {
		return nil
	}
	r.selectLibraryResult(r.libraryEvents(g))
	SetLibraryCursor(g, s)
	if g == nil || s == nil || s.BookMenu == nil {
		return nil
	}
	if err := r.drawLibraryBookMenu(g, r.activeTheme()); err != nil {
		s.CloseBookMenu()
		_ = DeleteDialogPane(g, LibraryBookMenuPane)
		return err
	}
	return nil
}

func (r *terminalView) drawLibraryScreen(g *gocui.Gui, theme Theme) error {
	if r.libraryScreen != nil && g != nil {
		w, h := g.Size()
		if _, _, _, _, ok := LibraryScreenRect(w, h); !ok {
			return r.closeLibraryScreen(g)
		}
	}
	view := libraryui.LibrarySearchView{Presenter: r.libraryScreen}
	route := r.stack.Find(func(route *navigation.Route) bool {
		return libraryui.IsSearchTab(route.Name) || libraryui.IsGroup(route.Name)
	})
	if route != nil && route.View != nil {
		view = route.View.(libraryui.LibrarySearchView)
	}
	if r.exportPresenter() != nil {
		background := *r.libraryScreen
		background.ResultScroll = nil
		view.Presenter = &background
		return view.Draw(g, theme, &background, r.editLibraryScreen)
	}
	return view.Draw(g, theme, r.libraryScreen, r.editLibraryScreen)
}

func (r *terminalView) drawLibrarySearchPane(g *gocui.Gui, theme Theme, s *LibrarySearchPresenter, x, y, width int) error {
	return (libraryui.LibrarySearchView{}).DrawSearchPane(g, theme, s, x, y, width, r.editLibraryScreen)
}
