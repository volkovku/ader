package tui

import (
	"ader/internal/tui/bookmarks"
	"ader/internal/tui/navigation"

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
		return route.Name == HelpPane || route.Name == bookmarks.Pane
	})
}

func (r *terminalView) bindBookmarks(g *gocui.Gui) error {
	view := bookmarks.BookmarkView{}
	return view.Bind(r.routeBinder(g, bookmarks.Pane), func(g *gocui.Gui, action bookmarks.Action) error {
		d := r.bookmarkModal
		w, h := g.Size()
		_ = r.BookmarkInput(action, view.Rows(w, h, len(d.Entries), r.activeTheme().ChapterListPadding))
		return nil
	})
}

func (r *terminalView) drawBookmarks(g *gocui.Gui, theme Theme) error {
	route := r.stack.Find(func(route *navigation.Route) bool { return route.Name == bookmarks.Pane })
	return route.View.(*bookmarks.BookmarkView).Draw(g, theme, r.bookmarkModal)
}

// BookmarkInput handles a dialog action and reports a failed journal update.
func (r *AppPresenter) BookmarkInput(action bookmarks.Action, rows int) error {
	d := r.bookmarkModal
	if d == nil || r.HelpOpen {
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
		if err := r.session.DeleteBookmark(entry.Range); err != nil {
			d.Message = "Could not remove bookmark · d Retry"
			return err
		}
		r.Reader.DeleteBookmark(entry.Range)
		d.RemoveSelected(rows)
	default:
		d.Input(action, 0, rows)
	}
	return nil
}
