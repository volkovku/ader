package tui

import (
	"slices"

	"ader/internal/tui/bookmarks"
	"ader/internal/tui/navigation"
	"ader/internal/tui/reader"

	"github.com/jroimartin/gocui"
)

// BookmarkSelection reports a successful save and keeps selection mode active.
func (r *AppPresenter) BookmarkSelection() bool {
	if r.session == nil || r.HelpOpen {
		return false
	}
	mark, ok := r.SelectedBookmark(r.activeTheme())
	if !ok {
		return false
	}
	if err := r.session.AddBookmark(mark); err != nil {
		r.SetSelectionDiagnostic("Bookmark unavailable · b Retry · Esc Cancel")
		return false
	}
	page := r.CurrentPage
	r.AddBookmark(mark, r.activeTheme())
	r.cancelBrowserTranslation()
	if r.CurrentPage != page {
		r.narration.Stop()
	}
	return true
}

// OpenBookmarks opens the current book's passage list.
func (r *AppPresenter) OpenBookmarks() {
	if !r.Loaded || r.Width < ChapterDialogMinWidth || r.Height < ChapterDialogMinHeight ||
		r.stack.Top() == nil || r.stack.Top().Name != readerRoute || r.Selecting() || r.narration.Modal() {
		return
	}
	r.narration.Stop()
	r.bookmarkModal = bookmarks.New(r.BookmarkPassages(), r.CurrentPage)
	r.pushRoute(bookmarks.Pane, r.bookmarkModal)
}

func (r *AppPresenter) dismissBookmarks() {
	if r.bookmarkModal == nil {
		return
	}
	r.bookmarkModal = nil
	r.HelpOpen = false
	r.stack.PopWhile(func(route *navigation.Route) bool {
		return route.Name == HelpPane || route.Name == bookmarks.Pane || route.Name == bookmarks.DeletePane
	})
}

func (r *terminalView) bindBookmarks(g *gocui.Gui) error {
	view := bookmarks.BookmarkView{}
	rows := func(g *gocui.Gui) int {
		w, h := g.Size()
		return view.Rows(w, h, len(r.bookmarkModal.Entries), r.activeTheme().ChapterListPadding)
	}
	if err := view.Bind(r.routeBinder(g, bookmarks.Pane), func(g *gocui.Gui, action bookmarks.Action) error {
		_ = r.BookmarkInput(action, rows(g))
		return nil
	}); err != nil {
		return err
	}
	return (bookmarks.BookmarkDeleteView{}).Bind(r.routeBinder(g, bookmarks.DeletePane), func(g *gocui.Gui, action bookmarks.DeleteAction) error {
		_ = r.BookmarkDeleteInput(action, rows(g))
		return nil
	})
}

func (r *terminalView) drawBookmarks(g *gocui.Gui, theme Theme) error {
	route := r.stack.Find(func(route *navigation.Route) bool { return route.Name == bookmarks.Pane })
	list := route.View.(*bookmarks.BookmarkView)
	top := r.stack.Top()
	if err := list.Draw(g, theme, r.bookmarkModal, top.Name == bookmarks.Pane); err != nil {
		return err
	}
	if top.Name == bookmarks.DeletePane {
		return top.View.(bookmarks.BookmarkDeleteView).Draw(g, theme)
	}
	return nil
}

// BookmarkInput handles a dialog action and reports a failed journal update.
func (r *AppPresenter) BookmarkInput(action bookmarks.Action, rows int) error {
	d := r.bookmarkModal
	if d == nil || r.stack.Top() == nil || r.stack.Top().Name != bookmarks.Pane {
		return nil
	}
	if action == bookmarks.Close {
		r.dismissBookmarks()
		return nil
	}
	if d.Searching || len(d.Entries) == 0 {
		d.Input(action, 0, rows)
		return nil
	}
	entry := d.Entries[d.Selected]
	switch action {
	case bookmarks.Confirm:
		if err := r.goToPage(entry.Page, entry.Position); err != nil {
			d.Message = "Could not save position · Enter Retry"
			return err
		}
		r.dismissBookmarks()
	case bookmarks.Remove, bookmarks.RemoveCharacter:
		r.pushRoute(bookmarks.DeletePane, &bookmarks.BookmarkDeletePresenter{Range: entry.Range, Label: entry.Label})
	default:
		d.Input(action, 0, rows)
	}
	return nil
}

// BookmarkDeleteInput answers the pending question and reports a failed journal update.
func (r *AppPresenter) BookmarkDeleteInput(action bookmarks.DeleteAction, rows int) error {
	top := r.stack.Top()
	if top == nil || top.Name != bookmarks.DeletePane {
		return nil
	}
	mark := top.Presenter.(*bookmarks.BookmarkDeletePresenter).Range
	r.stack.Pop()
	d := r.bookmarkModal
	if action != bookmarks.ConfirmDelete {
		d.Fit(len(d.Entries), rows)
		return nil
	}
	d.Entries = r.BookmarkPassages()
	index := slices.IndexFunc(d.Entries, func(entry reader.BookmarkPassage) bool { return entry.Range == mark })
	if index < 0 {
		d.Fit(len(d.Entries), rows)
		return nil
	}
	d.Selected = index
	if err := r.session.DeleteBookmark(mark); err != nil {
		d.Fit(len(d.Entries), rows)
		d.Message = "Could not remove bookmark · d Retry"
		return err
	}
	r.Reader.DeleteBookmark(mark)
	d.RemoveSelected(rows)
	return nil
}
