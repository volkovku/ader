package tui

import "ader/internal/tui/booksearch"

type SearchAction = booksearch.Action
type SearchState = booksearch.State

const (
	ShowSearch            = booksearch.ShowSearch
	EditSearchQuery       = booksearch.EditSearchQuery
	DeleteSearchCharacter = booksearch.DeleteSearchCharacter
	SearchDelete          = booksearch.SearchDelete
	SearchLeft            = booksearch.SearchLeft
	SearchRight           = booksearch.SearchRight
	SearchHome            = booksearch.SearchHome
	SearchEnd             = booksearch.SearchEnd
	SubmitSearch          = booksearch.SubmitSearch
	NextMatch             = booksearch.NextMatch
	PreviousMatch         = booksearch.PreviousMatch
	NewSearch             = booksearch.NewSearch
	DismissSearch         = booksearch.DismissSearch
)

func (r *AppPresenter) bookSearch() *booksearch.SearchPresenter {
	if top := r.stack.Top(); top != nil && top.Name == booksearch.Pane {
		return top.Presenter.(*booksearch.SearchPresenter)
	}
	return nil
}

// Search applies an action to the current book search.
func (r *AppPresenter) Search(action SearchAction, ch rune) {
	search := r.bookSearch()
	repeat := action == NextMatch || action == PreviousMatch
	if action == ShowSearch || repeat && search == nil {
		if repeat && r.lastSearch.Empty() {
			return
		}
		if top := r.stack.Top(); top == nil || top.Name != readerRoute || !r.Loaded ||
			!booksearch.Fits(r.Width, r.Height) || r.Selecting() || r.narration.Modal() {
			return
		}
		r.narration.Stop()
		search := booksearch.New(&r.Reader, r.chapters, r.bookLabel, r.post)
		search.OnConfirmed = func(result booksearch.Result) { r.lastSearch = result }
		if repeat {
			search.OpenResult(r.lastSearch, action)
		}
		r.pushRoute(booksearch.Pane, search)
	} else if action == DismissSearch {
		r.popRoute(booksearch.Pane)
	} else if search != nil {
		if state := search.State(); action == SubmitSearch && state.Preview {
			if err := r.goToPage(state.Page, state.Position); err != nil {
				search.SaveFailed()
				return
			}
			r.popRoute(booksearch.Pane)
			return
		}
		search.Input(action, ch)
	}
}

// SearchState reports the search draft and temporary preview.
func (r *AppPresenter) SearchState() SearchState {
	if search := r.bookSearch(); search != nil {
		return search.State()
	}
	return SearchState{}
}
