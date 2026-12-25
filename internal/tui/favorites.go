package tui

import (
	"ader/internal/history"
	"ader/internal/tui/favorites"
	"ader/internal/tui/filepicker"
	"ader/internal/tui/navigation"

	"github.com/jroimartin/gocui"
)

type FavoriteAction = favorites.Action

func (r *AppPresenter) favoriteActions() *filepicker.FavoriteActions {
	return &filepicker.FavoriteActions{
		Add: history.AddFavorite, Notify: r.notify,
		Open: func(current string, browse func(string) error) error {
			paths, err := history.Favorites()
			if err != nil {
				return err
			}
			p := favorites.New(paths, current, browse)
			p.RemovePath = history.RemoveFavorite
			r.pushRoute(favorites.Pane, p)
			return nil
		},
	}
}

func (r *AppPresenter) favoriteRoute() *navigation.Route {
	return r.stack.Find(func(route *navigation.Route) bool { return route.Name == favorites.Pane })
}

// Favorites returns a snapshot of the active directory list.
func (r *AppPresenter) Favorites() favorites.State {
	if route := r.favoriteRoute(); route != nil {
		state := route.Presenter.(*favorites.FavoritesPresenter).State()
		if top := r.stack.Top(); top.Name == favorites.RemovePane {
			state.Confirming = top.Presenter.(*favorites.FavoriteRemovePresenter).Path
		}
		return state
	}
	return favorites.State{}
}

// FavoriteInput applies an action to the active Favorites list.
func (r *AppPresenter) FavoriteInput(action FavoriteAction, ch rune) {
	top := r.stack.Top()
	if top == nil {
		return
	}
	if top.Name == favorites.RemovePane {
		if action != favorites.CancelRemove && action != favorites.ConfirmRemove {
			return
		}
		path := top.Presenter.(*favorites.FavoriteRemovePresenter).Path
		r.stack.Pop()
		if action == favorites.ConfirmRemove {
			p := r.stack.Top().Presenter.(*favorites.FavoritesPresenter)
			p.RemoveSelected(path, favorites.ListRows(r.Height))
		}
		return
	}
	if top.Name != favorites.Pane {
		return
	}
	p := top.Presenter.(*favorites.FavoritesPresenter)
	if (action == favorites.Remove || action == favorites.RemoveCharacter) && !p.Searching {
		if path := p.SelectedPath(); path != "" {
			r.pushRoute(favorites.RemovePane, &favorites.FavoriteRemovePresenter{Path: path})
		}
		return
	}
	if p.Input(action, ch, favorites.ListRows(r.Height)) {
		r.stack.Pop()
	}
}

func (r *terminalView) bindFavorites(g *gocui.Gui) error {
	input := func(g *gocui.Gui, action favorites.Action) error {
		r.FavoriteInput(action, 0)
		return nil
	}
	if err := (favorites.FavoritesView{}).Bind(r.routeBinder(g, favorites.Pane), input); err != nil {
		return err
	}
	return (favorites.FavoriteRemoveView{}).Bind(r.routeBinder(g, favorites.RemovePane), input)
}

func (r *terminalView) drawFavorites(g *gocui.Gui, theme Theme) error {
	if route := r.favoriteRoute(); route != nil {
		view := route.View.(favorites.FavoritesView)
		view.Covered = r.stack.Top() != route
		if err := view.Draw(g, theme); err != nil {
			return err
		}
		if top := r.stack.Top(); top.Name == favorites.RemovePane {
			return top.View.(favorites.FavoriteRemoveView).Draw(g, theme)
		}
	}
	return nil
}
