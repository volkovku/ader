package libraryui

import (
	"context"
	"testing"
	"time"

	"ader/internal/book"
	"ader/internal/library"
)

func TestSearchFinishesInSuspendedTab(t *testing.T) {
	started := make(chan struct{})
	unblock := make(chan struct{})
	events := make(chan func(), 4)
	enqueue := func(event func()) { events <- event }
	source := libraryScreenSourceStub{findBooks: func(ctx context.Context, _ string, _ library.BookScope, _ library.BookOrder) ([]library.Entry, int, error) {
		close(started)
		select {
		case <-ctx.Done():
			return nil, 0, ctx.Err()
		case <-unblock:
			return []library.Entry{{ID: library.EntryID{Key: "common.fb2"}, Metadata: book.Metadata{Title: "Common Book"}}}, 1, nil
		}
	}}
	all := &LibrarySearchPresenter{Source: source, Mode: LibrarySearchAll, Query: "Common"}
	defer all.CancelSearch()
	all.RequestSearch(0, library.EntryID{}, enqueue)
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("All search did not start")
	}
	authors := all.AdjacentTab(1, enqueue)
	defer authors.CancelSearch()
	authors.EditQuery('x', false, nil)
	close(unblock)
	select {
	case apply := <-events:
		apply()
	case <-time.After(time.Second):
		t.Fatal("All search did not finish while Authors was active")
	}
	if state := all.State(); state.Query != "Common" || state.Selected != "Common Book" || state.Searching {
		t.Fatalf("suspended All presenter received %+v", state)
	}
	if state := authors.State(); state.Tab != "Authors" || state.Query != "Commonx" {
		t.Fatalf("Authors presenter received %+v", state)
	}
	if resumed := authors.AdjacentTab(-1, enqueue); resumed != all {
		t.Fatal("returning to All replaced its presenter")
	}
}
