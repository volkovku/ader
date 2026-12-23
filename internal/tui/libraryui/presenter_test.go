package libraryui

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"ader/internal/book"
	"ader/internal/library"
)

type libraryScreenSourceStub struct {
	findBooks      func(context.Context, string, library.BookScope, library.BookOrder) ([]library.Entry, int, error)
	findGroupBooks func(context.Context, string, string, library.BookScope, library.BookOrder) ([]library.Entry, int, error)
	author         func(context.Context, string) ([]string, error)
	series         func(context.Context, string) ([]string, error)
	open           func(context.Context, library.EntryID) (*book.Book, book.Location, error)
	status         func() library.IndexStatus
}

func (s libraryScreenSourceStub) FindBooks(ctx context.Context, text string, scope library.BookScope, order library.BookOrder) ([]library.Entry, int, error) {
	return s.findBooks(ctx, text, scope, order)
}

func (s libraryScreenSourceStub) FindGroupBooks(ctx context.Context, query, name string, scope library.BookScope, order library.BookOrder) ([]library.Entry, int, error) {
	if s.findGroupBooks == nil {
		return nil, 0, nil
	}
	return s.findGroupBooks(ctx, query, name, scope, order)
}

func (s libraryScreenSourceStub) SearchAuthors(ctx context.Context, query string) ([]string, error) {
	return s.author(ctx, query)
}

func (s libraryScreenSourceStub) SearchSeries(ctx context.Context, query string) ([]string, error) {
	return s.series(ctx, query)
}

func (s libraryScreenSourceStub) OpenWithLocation(ctx context.Context, id library.EntryID) (*book.Book, book.Location, error) {
	return s.open(ctx, id)
}

func (s libraryScreenSourceStub) Status() library.IndexStatus {
	if s.status == nil {
		return library.IndexStatus{}
	}
	return s.status()
}

func TestTC04_LibraryScreenSearchModes(t *testing.T) {
	const query = "  Ветер "
	general := []library.Entry{{ID: library.EntryID{Key: "b.fb2"}}, {ID: library.EntryID{Key: "a.fb2"}}}
	titles := []library.Entry{{ID: library.EntryID{Key: "a.fb2"}}}
	authors, series := []string{"Lem"}, []string{"Terra"}
	const order = library.BookOrderSeries
	var calls []string
	source := libraryScreenSourceStub{
		findBooks: func(_ context.Context, q string, scope library.BookScope, order library.BookOrder) ([]library.Entry, int, error) {
			calls = append(calls, fmt.Sprintf("books:%s:%d:%d", q, scope, order))
			switch scope {
			case library.BookScopeAll:
				return general, len(general), nil
			case library.BookScopeTitle:
				return titles, len(titles), nil
			default:
				return nil, 0, fmt.Errorf("unexpected book scope %d", scope)
			}
		},
		author: func(_ context.Context, q string) ([]string, error) {
			calls = append(calls, "authors:"+q)
			return authors, nil
		},
		series: func(_ context.Context, q string) ([]string, error) {
			calls = append(calls, "series:"+q)
			return series, nil
		},
	}

	screen := LibrarySearchPresenter{Source: source, Order: LibraryDefaultOrder, Query: query}
	for _, tc := range []struct {
		step    int
		mode    LibrarySearchMode
		section string
		call    string
		result  LibrarySearchResult
	}{
		{0, LibrarySearchAll, "Books", fmt.Sprintf("books:%s:%d:%d", query, library.BookScopeAll, order), LibrarySearchResult{Books: general, Total: len(general)}},
		{1, LibrarySearchAuthors, "Authors", "authors:" + query, LibrarySearchResult{Names: authors}},
		{1, LibrarySearchSeries, "Series", "series:" + query, LibrarySearchResult{Names: series}},
		{1, LibrarySearchTitles, "Books", fmt.Sprintf("books:%s:%d:%d", query, library.BookScopeTitle, order), LibrarySearchResult{Books: titles, Total: len(titles)}},
		{1, LibrarySearchAll, "Books", fmt.Sprintf("books:%s:%d:%d", query, library.BookScopeAll, order), LibrarySearchResult{Books: general, Total: len(general)}},
		{-1, LibrarySearchTitles, "Books", fmt.Sprintf("books:%s:%d:%d", query, library.BookScopeTitle, order), LibrarySearchResult{Books: titles, Total: len(titles)}},
		{-1, LibrarySearchSeries, "Series", "series:" + query, LibrarySearchResult{Names: series}},
		{-1, LibrarySearchAuthors, "Authors", "authors:" + query, LibrarySearchResult{Names: authors}},
		{-1, LibrarySearchAll, "Books", fmt.Sprintf("books:%s:%d:%d", query, library.BookScopeAll, order), LibrarySearchResult{Books: general, Total: len(general)}},
	} {
		if tc.step != 0 {
			screen.SwitchMode(tc.step)
		}
		if screen.Query != query || screen.Mode != tc.mode || screen.Mode.SectionTitle() != tc.section {
			t.Fatalf("switch by %d left mode %v, section %q, query %q, want %v, %q, %q",
				tc.step, screen.Mode, screen.Mode.SectionTitle(), screen.Query, tc.mode, tc.section, query)
		}
		calls = nil
		got := SearchLibrary(context.Background(), screen.Source, screen.Mode, screen.Query, order)
		if !reflect.DeepEqual(got, tc.result) || !slices.Equal(calls, []string{tc.call}) {
			t.Errorf("mode %v returned %+v from calls %q, want %+v from %s", tc.mode, got, calls, tc.result, tc.call)
		}
	}
}
