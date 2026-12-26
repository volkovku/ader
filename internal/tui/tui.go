package tui

import (
	"fmt"
	"image"
	"slices"

	"ader/internal/piper"
	"ader/internal/tts"
	"ader/internal/tui/bookdialog"
	"ader/internal/tui/bookmarks"
	"ader/internal/tui/booksearch"
	"ader/internal/tui/chapters"
	"ader/internal/tui/exportui"
	"ader/internal/tui/favorites"
	"ader/internal/tui/filepicker"
	"ader/internal/tui/help"
	"ader/internal/tui/libraryui"
	"ader/internal/tui/libraryui/registration"
	"ader/internal/tui/links"
	narrationfeature "ader/internal/tui/narration"
	"ader/internal/tui/navigation"
	"ader/internal/tui/navigationmenu"
	"ader/internal/tui/reader"
	"ader/internal/tui/themepicker"
	"ader/internal/tui/translation"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
)

type terminalView struct {
	readerView      reader.ReaderView
	translationView translation.TranslationView
	bindings        *routeBindings
	*AppPresenter

	bookRevision uint64
	notice       ui.Notice
	noticeBounds image.Rectangle
}

func Run(path, workingDir, startDir string, resume bool, engine piper.Engine, speech tts.Options) error {
	p, err := NewAppPresenter(StartupOptions{
		Path: path, WorkingDir: workingDir, StartDir: startDir, Resume: resume, Engine: engine, Speech: speech,
	})
	if err != nil {
		return err
	}
	r := &terminalView{AppPresenter: p}
	tty := OpenGraphicsTTY()
	if tty != nil {
		defer tty.Close()
		r.readerView.Graphics = &TerminalGraphics{Out: tty}
	}

	g, err := gocui.NewGui(gocui.Output256)
	if err != nil {
		p.Close()
		return err
	}
	defer g.Close()
	if r.readerView.Graphics != nil {
		defer r.readerView.Graphics.Clear()
	}
	defer p.Close()
	defer r.notice.Dismiss()
	if err := r.bindKeys(g); err != nil {
		return err
	}
	if err := runTerminalLoop(g); err != gocui.ErrQuit {
		return err
	}
	return nil
}

func runTerminalLoop(g *gocui.Gui) error {
	// Decode Esc as a separate key even when the next keystroke is already queued.
	g.InputEsc = true
	return g.MainLoop()
}

func (r *terminalView) bindKeys(g *gocui.Gui) error {
	r.startNavigation()
	r.notify = func(lines ...string) { r.notice.Show(r.activeTheme(), r.post, lines...) }
	r.bindings = &routeBindings{terminal: r, gui: g, keys: make(map[string][]routeKey)}
	r.routeView = func(route *navigation.Route) navigation.View {
		screen := screenView{bindings: r.bindings, route: route}
		switch {
		case route.Name == readerRoute:
			r.readerView.View = screen
			return &r.readerView
		case route.Name == booksearch.Pane:
			view := booksearch.SearchView{Presenter: route.Presenter.(*booksearch.SearchPresenter)}
			screen.clear = func() error { return view.Clear(g) }
			view.View = screen
			return view
		case route.Name == links.Pane:
			screen.clear = func() error { return ui.DeleteDialogPane(g, links.Pane) }
			return links.LinkView{View: screen, Presenter: route.Presenter.(*links.LinkPresenter), Reader: &r.Reader}
		case bookdialog.IsDialogRoute(route.Name):
			return bookdialog.NewView(&r.opener, route.Name, screen)
		case libraryui.IsSearchTab(route.Name) || libraryui.IsGroup(route.Name):
			return libraryui.LibrarySearchView{Presenter: route.Presenter.(*LibrarySearchPresenter), View: screen}
		case route.Name == filepicker.NewDirectoryPane:
			screen.clear = func() error {
				g.Cursor = false
				return ui.DeleteDialogPane(g, filepicker.NewDirectoryPane)
			}
			return filepicker.NewDirectoryView{View: screen, Presenter: route.Presenter.(*filepicker.NewDirectoryPresenter)}
		case route.Name == favorites.RemovePane:
			screen.clear = func() error { return ui.DeleteDialogPane(g, favorites.RemovePane) }
			return favorites.FavoriteRemoveView{View: screen, Presenter: route.Presenter.(*favorites.FavoriteRemovePresenter)}
		case route.Name == favorites.Pane:
			screen.clear = func() error { return ui.DeleteDialogPane(g, favorites.Pane) }
			return favorites.FavoritesView{View: screen, Presenter: route.Presenter.(*favorites.FavoritesPresenter)}
		case route.Name == exportui.Pane:
			screen.clear = func() error { return ui.DeleteDialogPane(g, exportui.Pane) }
			return exportui.ExportView{View: screen, Presenter: route.Presenter.(*exportui.ExportPresenter)}
		case route.Name == LibrarySortPane:
			return libraryui.LibrarySortView{View: screen}
		case route.Name == LibraryBookMenuPane:
			return libraryui.LibraryBookMenuView{View: screen}
		case route.Name == navigationmenu.Pane:
			menu := navigationmenu.NavigationMenuView{Presenter: route.Presenter.(*navigationmenu.NavigationMenuPresenter)}
			screen.clear = func() error { return menu.Clear(g) }
			menu.View = screen
			return menu
		case route.Name == bookmarks.Pane:
			view := &bookmarks.BookmarkView{}
			screen.clear = func() error {
				if r.bookmarkModal != nil {
					return nil
				}
				return view.Clear(g)
			}
			view.View = screen
			return view
		case route.Name == bookmarks.DeletePane:
			view := bookmarks.BookmarkDeleteView{Presenter: route.Presenter.(*bookmarks.BookmarkDeletePresenter)}
			screen.clear = func() error { return view.Clear(g) }
			view.View = screen
			return view
		case route.Name == ChapterPane:
			return chapters.ChapterView{View: screen}
		case route.Name == translation.TranslationPane:
			r.translationView.View = screen
			return &r.translationView
		case route.Name == ThemePickerPane:
			return themepicker.ThemePickerView{View: screen}
		case route.Name == HelpPane:
			screen.clear = func() error { return ui.DeleteDialogPane(g, HelpPane) }
			return help.HelpView{View: screen}
		case route.Name == NarrationDialogView:
			return narrationfeature.NarrationView{View: screen}
		case route.Name == libraryAddView:
			return registration.LibraryRegistrationView{View: screen}
		}
		panic(fmt.Sprintf("no view for route %q", route.Name))
	}
	if child := r.stack.Top(); child != nil {
		for _, route := range r.stack.Routes() {
			route.View = r.routeView(route)
		}
	}
	r.events.wake = func() {
		g.Update(func(*gocui.Gui) error {
			r.ApplyPending()
			return nil
		})
	}

	g.SetManagerFunc(r.layout)
	g.BeforeFlush = r.shadeBackdrop
	if err := r.bindBookDialog(g); err != nil {
		return err
	}
	if err := r.bindNavigation(g); err != nil {
		return err
	}
	if err := (filepicker.NewDirectoryView{}).Bind(r.routeBinder(g, filepicker.NewDirectoryPane), func(g *gocui.Gui, action filepicker.DirectoryAction) error {
		r.NewDirectoryInput(action, 0)
		return nil
	}); err != nil {
		return err
	}
	if err := r.bindFavorites(g); err != nil {
		return err
	}
	if err := r.bindBookmarks(g); err != nil {
		return err
	}
	if err := r.bindChapterDialog(g); err != nil {
		return err
	}
	if err := r.bindLibraryAdd(g); err != nil {
		return err
	}
	if err := (exportui.ExportView{}).Bind(r.routeBinder(g, exportui.Pane), func(g *gocui.Gui, action LibraryAction) error {
		return r.LibraryInput(action, 0)
	}); err != nil {
		return err
	}
	if err := r.bindLibraryScreen(g); err != nil {
		return err
	}
	if err := r.bindTranslation(g); err != nil {
		return err
	}
	if err := r.bindThemePicker(g); err != nil {
		return err
	}
	if err := r.bindHelp(g); err != nil {
		return err
	}
	if err := r.bindTextSelection(g); err != nil {
		return err
	}
	if r.narration.Available() {
		if err := (narrationfeature.NarrationView{}).BindPlayback(r.ordinaryRouteBinder(g, readerRoute), r.NarrationInput); err != nil {
			return err
		}
		if err := r.bindNarrationDialog(g); err != nil {
			return err
		}
	}
	if err := (booksearch.SearchView{}).Bind(r.routeBinder(g, booksearch.Pane), r.Search); err != nil {
		return err
	}
	if err := (links.LinkView{}).Bind(r.routeBinder(g, links.Pane), r.Link); err != nil {
		return err
	}
	if err := r.readerView.Bind(r.routeBinder(g, readerRoute), reader.Actions{
		BrowseLinks: r.browseLinks,
		Back:        func() { r.NavigateHistory(Back) },
		Forward:     func() { r.NavigateHistory(Forward) },
		OpenSearch: func(*gocui.Gui, *gocui.View) error {
			r.Search(ShowSearch, 0)
			return nil
		},
		RepeatSearch: func(direction int) {
			if direction > 0 {
				r.Search(NextMatch, 0)
			} else {
				r.Search(PreviousMatch, 0)
			}
		},
		OpenNavigation: r.openNavigation, OpenThemes: r.openThemePicker,
		ToggleLayout: r.toggleLayout, Quit: quit, TurnPage: r.TurnPage, Selecting: r.Selecting, Select: r.SelectionInput,
		Translate: r.openTranslation, TranslateInBrowser: r.TranslateSelectionInBrowser,
	}); err != nil {
		return err
	}
	if err := r.bindCommonKeys(g); err != nil {
		return err
	}
	r.bindLinkShortcuts()
	if r.bindings.active == nil && r.stack.Top() != nil {
		r.stack.Top().View.Activate()
	}
	return r.bindings.err
}

func quit(*gocui.Gui, *gocui.View) error { return gocui.ErrQuit }

func (r *terminalView) toggleLayout(*gocui.Gui, *gocui.View) error {
	r.ToggleSpread()
	return nil
}

func (r *terminalView) layout(g *gocui.Gui) error {
	if err := r.layoutScreen(g, true); err != nil {
		return err
	}
	// Layout follows the current batch of keys and applies the terminal size.
	r.openResolvedBrowserTranslation()
	return nil
}

func (r *terminalView) layoutScreen(g *gocui.Gui, managed bool) error {
	w, h := g.Size()
	if err := r.resize(g, w, h); err != nil {
		return err
	}
	theme := r.activeTheme()
	g.FgColor, g.BgColor = theme.PageText, theme.Background

	placements, err := r.readerView.Draw(g, &r.Reader, w, h, theme, r.readerPresentation())
	if err != nil {
		return err
	}
	pages, pageHeight, progressBottom := r.ReadingViewport(w, h)

	status, err := g.SetView("status", -1, pageHeight-1, w, progressBottom)
	if err != nil && err != gocui.ErrUnknownView {
		return err
	}
	if top := r.stack.Top(); top != nil && top.Name == readerRoute && g.CurrentView() == nil {
		if err := r.readerView.Focus(g, &r.Reader); err != nil {
			return err
		}
	}
	status.Frame = false
	status.FgColor, status.BgColor = theme.FooterText, theme.Background
	status.Clear()
	if top := r.stack.Top(); top != nil && top.Name == booksearch.Pane {
		if err := r.drawBookStatus(g, theme, false); err != nil {
			return err
		}
		if err := top.View.(booksearch.SearchView).Draw(g, theme); err != nil {
			return err
		}
	} else {
		if pages > 0 {
			fmt.Fprint(status, r.progressLine(w, theme))
		}
		if err := r.drawBookStatus(g, theme, progressBottom < h); err != nil {
			return err
		}
	}
	if top := r.stack.Top(); top != nil && top.Name == links.Pane {
		if err := top.View.(links.LinkView).Draw(g, theme); err != nil {
			return err
		}
	}
	if err := r.drawBookDialog(g, theme); err != nil {
		return err
	}
	if top := r.stack.Top(); top != nil && top.Name == navigationmenu.Pane {
		if err := top.View.(navigationmenu.NavigationMenuView).Draw(g, theme); err != nil {
			return err
		}
	}
	if r.bookmarkModal != nil {
		if err := r.drawBookmarks(g, theme); err != nil {
			return err
		}
	}
	if err := r.drawChapterDialog(g, theme); err != nil {
		return err
	}
	if err := r.drawTranslation(g, theme); err != nil {
		return err
	}
	if err := r.drawThemePicker(g, theme); err != nil {
		return err
	}
	if err := r.drawNarrationDialog(g, theme); err != nil {
		return err
	}
	if err := r.drawLibraryAdd(g, theme); err != nil {
		return err
	}
	if err := r.drawLibraryScreen(g, theme); err != nil {
		return err
	}
	if err := r.drawLibrarySort(g, theme); err != nil {
		return err
	}
	if top := r.stack.Find(func(route *navigation.Route) bool { return route.Name == exportui.Pane }); top != nil {
		if err := top.View.(exportui.ExportView).Draw(g, theme); err != nil {
			return err
		}
	}
	if route := r.directoryPrompt(); route != nil {
		if err := route.View.(filepicker.NewDirectoryView).Draw(g, theme); err != nil {
			return err
		}
	}
	if err := r.drawFavorites(g, theme); err != nil {
		return err
	}
	if err := r.drawHelp(g, theme); err != nil {
		return err
	}
	if managed {
		notice, err := r.notice.Draw(g, w, h)
		r.noticeBounds = notice
		if err != nil {
			return err
		}
		if graphics := r.readerView.Graphics; graphics != nil {
			if r.bookRevision != r.AppPresenter.bookRevision {
				r.bookRevision = r.AppPresenter.bookRevision
				graphics.Clear()
			}
			if r.LinkState().Open || r.navigationMenu() != nil || r.opener.Active || r.bookmarkModal != nil || r.chapterModal != nil || r.libraryScreen != nil || r.themePicker != nil || r.translationModal != nil || r.HelpOpen || r.narration.Modal() {
				placements = nil
			} else if !notice.Empty() {
				placements = slices.DeleteFunc(placements, func(p reader.ImagePlacement) bool {
					return image.Rect(p.X, p.Y, p.X+p.Cols, p.Y+p.Rows).Overlaps(notice)
				})
			}
			graphics.Show(r.bookPath, w, h, placements, r.Images, func(draw func()) {
				// The queued update runs after gocui flushes this text layout.
				g.Update(func(*gocui.Gui) error {
					if !r.LinkState().Open {
						draw()
					}
					return nil
				})
			})
		}
	}
	if r.bindings != nil {
		if r.bindings.active == nil && r.stack.Top() != nil {
			r.stack.Top().View.Activate()
		}
		return r.bindings.err
	}
	return nil
}

func (r *terminalView) resize(g *gocui.Gui, width, height int) error {
	hadLibrary, hadBookDialog := r.libraryScreen != nil, r.opener.Active
	hadChapters, hadThemePicker := r.chapterModal != nil, r.themePicker != nil
	hadBookmarks := r.bookmarkModal != nil
	hadFavorites := r.favoriteRoute() != nil
	hadHelp, hadSelection := r.HelpOpen, r.Selecting()
	hadTranslation := r.translationModal != nil
	r.Resize(width, height)
	if hadTranslation && r.translationModal == nil {
		r.translationView.Source = nil
		if err := ui.DeleteDialogPane(g, translation.TranslationPane); err != nil {
			return err
		}
	}
	if hadFavorites && r.favoriteRoute() == nil {
		if err := ui.DeleteDialogPane(g, favorites.Pane); err != nil {
			return err
		}
	}
	if hadLibrary && r.libraryScreen == nil {
		if err := ui.DeleteDialogPane(g, exportui.Pane); err != nil {
			return err
		}
		if err := r.clearLibraryScreen(g); err != nil {
			return err
		}
	}
	if hadBookDialog && !r.opener.Active {
		if err := clearBookDialog(g); err != nil {
			return err
		}
	}
	if hadBookmarks && r.bookmarkModal == nil {
		if err := (bookmarks.BookmarkView{}).Clear(g); err != nil {
			return err
		}
	}
	if hadChapters && r.chapterModal == nil {
		if err := r.clearChapters(g, hadHelp); err != nil {
			return err
		}
		hadHelp = false
	}
	if hadThemePicker && r.themePicker == nil {
		if err := r.clearThemePicker(g); err != nil {
			return err
		}
	}
	if hadHelp && !r.HelpOpen {
		if err := r.clearHelp(g); err != nil {
			return err
		}
	}
	if hadSelection && !r.Selecting() && r.translationModal == nil {
		return clearTextCaret(g)
	}
	return nil
}
