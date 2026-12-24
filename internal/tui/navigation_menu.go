package tui

import (
	"ader/internal/tui/navigationmenu"

	"github.com/jroimartin/gocui"
)

// OpenNavigation shows the navigation menu for the given terminal dimensions.
func (r *AppPresenter) OpenNavigation(width, height int) {
	r.startNavigation()
	top := r.stack.Top()
	if top == nil || top.Name != readerRoute || r.Selecting() || r.narration.Modal() || !navigationmenu.Fits(width, height) {
		return
	}
	r.narration.Stop()
	r.pushRoute(navigationmenu.Pane, navigationmenu.New(r.Loaded))
}

func (r *AppPresenter) navigationMenu() *navigationmenu.NavigationMenuPresenter {
	if top := r.stack.Top(); top != nil && top.Name == navigationmenu.Pane {
		return top.Presenter.(*navigationmenu.NavigationMenuPresenter)
	}
	return nil
}

// NavigationInput handles the active menu's action and reports whether to quit.
func (r *AppPresenter) NavigationInput(action navigationmenu.Action, width, height int) (quit bool) {
	menu := r.navigationMenu()
	if menu == nil {
		return false
	}
	switch action {
	case navigationmenu.Previous, navigationmenu.Next:
		menu.Move(action)
	case navigationmenu.Dismiss:
		r.popRoute(navigationmenu.Pane)
	case navigationmenu.Choose:
		if menu.Selected() == navigationmenu.Exit {
			return true
		}
		r.openDestination(menu.Selected(), width, height)
	}
	return false
}

func (r *AppPresenter) openDestination(destination navigationmenu.Destination, width, height int) {
	menu := r.navigationMenu()
	if menu == nil && (r.stack.Top() == nil || r.stack.Top().Name != readerRoute || r.Selecting() || r.narration.Modal()) {
		return
	}
	minWidth, minHeight := BookDialogMinWidth, BookDialogMinHeight
	switch destination {
	case navigationmenu.Chapters, navigationmenu.Bookmarks:
		if !r.Loaded {
			return
		}
		minWidth, minHeight = ChapterDialogMinWidth, ChapterDialogMinHeight
	case navigationmenu.Themes:
		minWidth, minHeight = ThemePickerMinWidth, ThemePickerMinHeight
	}
	if width < minWidth || height < minHeight {
		if menu != nil {
			menu.DestinationTooLarge()
		}
		return
	}
	if menu != nil {
		r.popRoute(navigationmenu.Pane)
	} else {
		r.narration.Stop()
	}
	switch destination {
	case navigationmenu.Chapters:
		r.beginChapters()
	case navigationmenu.Bookmarks:
		r.OpenBookmarks()
	case navigationmenu.Themes:
		r.Width, r.Height = width, height
		r.ThemePicker(ShowThemes)
	default:
		dialogs := [...]BookDialogKind{RecentBooksDialog, FileSystemDialog, LibraryDialog}
		r.beginBookDialog(dialogs[destination-navigationmenu.RecentBooks])
	}
}

func (r *terminalView) openNavigation(g *gocui.Gui, view *gocui.View) error {
	if r.Selecting() {
		return r.stopTextSelection(g, view)
	}
	r.OpenNavigation(g.Size())
	return nil
}

func (r *terminalView) bindNavigation(g *gocui.Gui) error {
	open := func(g *gocui.Gui, destination navigationmenu.Destination) error {
		if destination == navigationmenu.Exit {
			return quit(g, nil)
		}
		if r.Selecting() && destination == navigationmenu.Chapters {
			return r.copyTextSelection(g, nil)
		}
		width, height := g.Size()
		r.openDestination(destination, width, height)
		return nil
	}
	if err := navigationmenu.BindShortcuts(r.routeBinder(g, readerRoute), "", open); err != nil {
		return err
	}
	bind := r.routeBinder(g, navigationmenu.Pane)
	if err := navigationmenu.BindShortcuts(bind, navigationmenu.Pane, open); err != nil {
		return err
	}
	return (navigationmenu.NavigationMenuView{}).Bind(bind, func(g *gocui.Gui, action navigationmenu.Action) error {
		width, height := g.Size()
		if r.NavigationInput(action, width, height) {
			return quit(g, nil)
		}
		return nil
	})
}
