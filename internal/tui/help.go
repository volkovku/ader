package tui

import (
	"ader/internal/tui/bookmarks"
	"ader/internal/tui/favorites"
	"ader/internal/tui/help"
	"github.com/jroimartin/gocui"
)

func (r *AppPresenter) helpFitsFor(width, height int) bool {
	if r.chapterModal != nil || r.bookmarkModal != nil || r.favoriteRoute() != nil {
		return width >= ChapterDialogMinWidth && height >= 4
	}
	return HelpFits(width, height)
}

func (r *terminalView) toggleHelp(g *gocui.Gui, v *gocui.View) error {
	wasOpen := r.HelpOpen
	if g != nil {
		r.Width, r.Height = g.Size()
	}
	r.helpInput(ToggleHelp, r.libraryEvents(g))
	if r.favoriteRoute() == nil {
		SetLibraryCursor(g, r.libraryScreen)
	}
	if wasOpen && !r.HelpOpen && g != nil {
		return r.closeHelp(g, v)
	}
	return nil
}

func (r *terminalView) closeHelp(g *gocui.Gui, _ *gocui.View) error {
	r.HelpInput(DismissHelp)
	return r.clearHelp(g)
}

func (r *terminalView) clearHelp(g *gocui.Gui) error {
	if r.Selecting() {
		return DeleteDialogPane(g, HelpPane)
	}
	view := "status"
	switch {
	case r.favoriteRoute() != nil:
		view = favorites.Pane
	case r.themePicker != nil:
		view = ThemePickerPane
	case r.bookmarkModal != nil:
		view = bookmarks.Pane
	case r.chapterModal != nil:
		view = ChapterPane
	case r.opener.Active:
		view = OpenView
	}
	if _, err := g.SetCurrentView(view); err != nil {
		return err
	}
	return DeleteDialogPane(g, HelpPane)
}

func (r *terminalView) bindHelp(g *gocui.Gui) error {
	return (help.HelpView{}).Bind(r.routeBinder(g, HelpPane), func(g *gocui.Gui, action HelpAction) error {
		if action == DismissHelp {
			return r.closeHelp(g, nil)
		}
		r.HelpInput(action)
		return nil
	})
}

func (r *AppPresenter) helpContent() (string, []string) {
	return r.helpContentForWidth(48)
}

func (r *AppPresenter) helpContentForWidth(width int) (string, []string) {
	layout := r.helpContentLayoutForWidth(width)
	return layout.Title, layout.Keys
}

type HelpAction = help.HelpAction
type HelpPresenter = help.HelpPresenter
type HelpContentLayout = help.HelpContentLayout

const HelpPane = help.HelpPane
const ToggleHelp = help.ToggleHelp
const DismissHelp = help.DismissHelp
const ScrollHelpUp = help.ScrollHelpUp
const ScrollHelpDown = help.ScrollHelpDown

var HelpFits = help.HelpFits
var ChapterHelpLayout = help.ChapterHelpLayout
var WrapHelpKey = help.WrapHelpKey

func (r *AppPresenter) helpContext() help.Context {
	favorite := r.favoriteRoute()
	return help.Context{
		Favorites: favorite != nil, FavoriteSearch: favorite != nil && favorite.Presenter.(*favorites.FavoritesPresenter).Searching,
		Themes: r.themePicker != nil, Chapters: r.chapterModal != nil,
		Bookmarks: r.bookmarkModal != nil, BookmarkSearch: r.bookmarkModal != nil && r.bookmarkModal.Searching,
		ChapterSearch: r.chapterModal != nil && r.chapterModal.Searching,
		Books:         r.opener.Active, Destination: r.opener.Destination,
		Loaded: r.Loaded, Narration: r.narration.Engine.Available(), Selecting: r.Selecting(),
	}
}

func (r *AppPresenter) helpContentLayoutForWidth(width int) HelpContentLayout {
	return r.helpContext().Layout(width)
}

func (r *terminalView) drawHelp(g *gocui.Gui, theme Theme) error {
	return (help.HelpView{}).Draw(g, theme, &r.HelpPresenter, r.helpContext())
}
