package tui

import (
	"ader/internal/tui/bookdialog"
	"ader/internal/tui/bookmarks"
	"ader/internal/tui/booksearch"
	"ader/internal/tui/exportui"
	"ader/internal/tui/favorites"
	"ader/internal/tui/filepicker"
	"ader/internal/tui/help"
	"ader/internal/tui/libraryui"
	"ader/internal/tui/links"
	"ader/internal/tui/navigation"
	"ader/internal/tui/navigationmenu"
	"ader/internal/tui/translation"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
)

const readerRoute = "status"

type routeBindings struct {
	terminal *terminalView
	gui      *gocui.Gui
	active   *navigation.Route
	keys     map[string][]routeKey
	err      error
}

type routeKey struct {
	view    string
	key     any
	mod     gocui.Modifier
	handler func(*gocui.Gui, *gocui.View) error
}

type screenView struct {
	bindings *routeBindings
	route    *navigation.Route
	clear    func() error
}

func (v screenView) Activate() {
	b := v.bindings
	b.active = v.route
	for _, key := range b.keys[v.route.Name] {
		key := key
		err := b.gui.SetKeybinding(key.view, key.key, key.mod, func(g *gocui.Gui, view *gocui.View) error {
			if b.active != v.route {
				return nil
			}
			if err := key.handler(g, view); err != nil {
				return err
			}
			return b.err
		})
		if err != nil {
			b.err = err
			return
		}
	}
	if err := b.terminal.focusRoute(b.gui, v.route.Name); err != nil {
		b.err = err
	}
}

func (v screenView) Deactivate() {
	b := v.bindings
	b.terminal.notice.Dismiss()
	b.active = nil
	for _, key := range b.keys[v.route.Name] {
		_ = b.gui.DeleteKeybinding(key.view, key.key, key.mod)
	}
	if v.clear != nil {
		if err := v.clear(); err != nil {
			b.err = err
		}
	}
}

// Reuse the reader's registered commands with the resumed reader's focus.
func (r *terminalView) bindLinkShortcuts() {
	for _, key := range r.bindings.keys[readerRoute] {
		if !links.ForwardShortcut(key.key, key.mod) {
			continue
		}
		handler := key.handler
		r.bindRoute(links.Pane, key.view, key.key, key.mod, func(g *gocui.Gui, _ *gocui.View) error {
			r.Link(DismissLinks)
			if r.bindings.err != nil {
				return r.bindings.err
			}
			return handler(g, g.CurrentView())
		})
	}
}

func (r *terminalView) bindCommonKeys(g *gocui.Gui) error {
	helpRoutes := []string{readerRoute, bookdialog.RecentsRoute, bookdialog.FilesRoute, bookdialog.LibrariesRoute,
		bookmarks.Pane, favorites.Pane, ChapterPane, ThemePickerPane, HelpPane}
	for _, route := range helpRoutes {
		if err := (help.HelpView{}).BindToggle(r.routeBinder(g, route), r.toggleHelp); err != nil {
			return err
		}
	}
	quitRoutes := append(helpRoutes, libraryui.SearchRoutes()...)
	quitRoutes = append(quitRoutes, booksearch.Pane, links.Pane)
	quitRoutes = append(quitRoutes, filepicker.NewDirectoryPane, favorites.RemovePane, libraryui.LibraryGroupRoute, libraryAddView, LibrarySortPane, LibraryBookMenuPane, exportui.Pane, translation.TranslationPane, navigationmenu.Pane, bookmarks.DeletePane)
	for _, route := range quitRoutes {
		if err := r.ordinaryRouteBinder(g, route)("", gocui.KeyCtrlC, gocui.ModNone, quit); err != nil {
			return err
		}
	}
	return nil
}

func (r *terminalView) bindRoute(route, view string, key any, mod gocui.Modifier, handler func(*gocui.Gui, *gocui.View) error) error {
	r.bindings.keys[route] = append(r.bindings.keys[route], routeKey{view: view, key: key, mod: mod, handler: handler})
	return nil
}

func (r *AppPresenter) startNavigation() {
	if r.stack.Top() == nil {
		r.stack.Push(r.newRoute(readerRoute, &r.Reader))
	}
}

func (r *AppPresenter) pushRoute(name string, presenter navigation.Presenter) {
	r.startNavigation()
	r.cancelBrowserTranslation()
	r.stack.Push(r.newRoute(name, presenter))
}

func (r *AppPresenter) switchRoute(name string, presenter navigation.Presenter) {
	if route := r.stack.Sibling(name); route != nil {
		r.stack.Switch(route)
		return
	}
	r.stack.Switch(r.newRoute(name, presenter))
}

func (r *AppPresenter) popRoute(name string) {
	if top := r.stack.Top(); top != nil && top.Name == name {
		r.stack.Pop()
	}
}

func (r *AppPresenter) closeThemeRoute() {
	r.themePicker = nil
	if r.HelpOpen {
		r.HelpOpen = false
		r.popRoute(HelpPane)
	}
	r.popRoute(ThemePickerPane)
}

func (r *AppPresenter) newRoute(name string, presenter navigation.Presenter) *navigation.Route {
	route := &navigation.Route{Name: name, Presenter: presenter}
	if r.routeView != nil {
		route.View = r.routeView(route)
	}
	return route
}

func (r *terminalView) focusRoute(g *gocui.Gui, name string) error {
	if bookdialog.IsDialogRoute(name) {
		if _, err := g.View(OpenView); err == gocui.ErrUnknownView {
			return r.drawBookDialog(g, r.activeTheme())
		}
		return (bookdialog.BookDialogView{}).Focus(g)
	}
	if libraryui.IsSearchTab(name) || libraryui.IsGroup(name) {
		return (libraryui.LibrarySearchView{}).Focus(g, r.libraryScreen)
	}
	if name == readerRoute {
		return r.readerView.Focus(g, &r.Reader)
	}
	if _, err := g.SetCurrentView(name); err == nil {
		return nil
	}
	theme := r.activeTheme()
	switch name {
	case links.Pane:
		return r.stack.Top().View.(links.LinkView).Draw(g, theme)
	case booksearch.Pane:
		return r.stack.Top().View.(booksearch.SearchView).Draw(g, theme)
	case filepicker.NewDirectoryPane:
		return r.stack.Top().View.(filepicker.NewDirectoryView).Draw(g, theme)
	case favorites.Pane, favorites.RemovePane:
		return r.drawFavorites(g, theme)
	case exportui.Pane:
		return r.stack.Top().View.(exportui.ExportView).Draw(g, theme)
	case navigationmenu.Pane:
		return r.stack.Top().View.(navigationmenu.NavigationMenuView).Focus(g, theme)
	case bookmarks.Pane:
		return r.drawBookmarks(g, theme)
	case bookmarks.DeletePane:
		return r.stack.Top().View.(bookmarks.BookmarkDeleteView).Draw(g, theme)
	case ChapterPane:
		return r.drawChapterDialog(g, theme)
	case translation.TranslationPane:
		return r.drawTranslation(g, theme)
	case ThemePickerPane:
		return r.drawThemePicker(g, theme)
	case HelpPane:
		return r.drawHelp(g, theme)
	case NarrationDialogView:
		return r.drawNarrationDialog(g, theme)
	}
	return nil
}

func (r *terminalView) routeBinder(g *gocui.Gui, route string) ui.Bind {
	if r.bindings == nil {
		return g.SetKeybinding
	}
	return func(pane string, key any, mod gocui.Modifier, handler func(*gocui.Gui, *gocui.View) error) error {
		return r.bindRoute(route, pane, key, mod, handler)
	}
}

// ordinaryRouteBinder suppresses normal reader actions while the selection owns input.
func (r *terminalView) ordinaryRouteBinder(g *gocui.Gui, route string) ui.Bind {
	bind := r.routeBinder(g, route)
	if route == readerRoute {
		return r.readerView.OrdinaryBindings(bind, r.Selecting)
	}
	return bind
}
