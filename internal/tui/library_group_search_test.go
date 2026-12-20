package tui

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"ader/internal/book"
	"ader/internal/library"

	"github.com/jroimartin/gocui"
)

func scopeForMode(mode librarySearchMode) library.BookScope {
	if mode == librarySearchSeries {
		return library.BookScopeSeries
	}
	return library.BookScopeAuthor
}

func groupScenarioBooks(prefix string, count int) []library.Entry {
	entries := make([]library.Entry, count)
	for i := range entries {
		entries[i] = library.Entry{
			ID: library.EntryID{Source: "stub", Key: fmt.Sprintf("%s-%03d.fb2", prefix, i)},
			Metadata: book.Metadata{
				Title: fmt.Sprintf("Book %s %03d", prefix, i),
			},
		}
	}
	return entries
}

func replaceGroupQuery(t *testing.T, screen *libraryScreen, query string) {
	t.Helper()
	for screen.edit(gocui.KeyBackspace2, 0) {
	}
	if screen.query != "" {
		t.Fatalf("clearing group query left %q", screen.query)
	}
	for _, ch := range query {
		if ch == ' ' {
			if !screen.edit(gocui.KeySpace, 0) {
				t.Fatal("group editor rejected space")
			}
			continue
		}
		if !screen.edit(0, ch) {
			t.Fatalf("group editor rejected %q", ch)
		}
	}
	if screen.query != query {
		t.Fatalf("group query = %q, want %q", screen.query, query)
	}
}

func TestLibraryGroupEntryAndReturn(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mode   librarySearchMode
		scope  library.BookScope
		lookup string
	}{
		{name: "author", mode: librarySearchAuthors, scope: library.BookScopeAuthor, lookup: "books"},
		{name: "series", mode: librarySearchSeries, scope: library.BookScopeSeries, lookup: "books"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const parentQuery = "имя"
			const inheritedOrder = library.BookOrderTitle
			const changedOrder = library.BookOrderSeries
			names := []string{"Первый", "Второй", "Целевое Имя", "Четвертый"}
			selectedIndex := 2
			selectedName := names[selectedIndex]
			parentSelection := openList{selected: selectedIndex, top: 1}
			parentResults := librarySearchResult{names: names, total: len(names)}

			source, stub := newMatchWorkflowSource()
			enqueue, callbacks := librarySortCallbacks()
			screen := &libraryScreen{
				source:         stub,
				mode:           tc.mode,
				query:          parentQuery,
				order:          inheritedOrder,
				results:        parentResults,
				selection:      parentSelection,
				resultsFocused: true,
				openErr:        errors.New("старая ошибка"),
			}
			defer screen.cancelSearch()

			screen.openGroup(enqueue)
			if screen.group == nil || screen.group.name != selectedName || screen.group.scope != tc.scope {
				t.Fatalf("opened group = %+v, want %q scope %d", screen.group, selectedName, tc.scope)
			}
			if screen.group.parentMode != tc.mode || screen.group.parentQuery != parentQuery ||
				screen.group.parentOrder != inheritedOrder || !screen.group.parentResultsFocused ||
				screen.group.parentSelection != parentSelection ||
				&screen.group.parentResults.names[0] != &names[0] ||
				screen.group.parentResults.total != len(names) {
				t.Fatalf("saved parent state = %+v, want original tab state without copying result slices", screen.group)
			}
			if screen.query != "" || screen.mode != librarySearchAll || screen.resultsFocused ||
				screen.selection != (openList{}) || screen.openErr != nil || !screen.pending ||
				len(screen.results.books) != 0 || len(screen.results.names) != 0 {
				t.Fatalf("group open state query=%q mode=%v focused=%t selection=%+v openErr=%v pending=%t results=%+v",
					screen.query, screen.mode, screen.resultsFocused, screen.selection, screen.openErr,
					screen.pending, screen.results)
			}
			source.expectCall(t, tc.lookup, selectedName, tc.scope, inheritedOrder)

			unfiltered := groupScenarioBooks("all", library.SearchResultLimit+20)
			source.reply(t, matchWorkflowReply{books: unfiltered})
			applyUnfiltered := receiveLibraryScreenEvent(t, callbacks)
			if !screen.pending || len(screen.results.books) != 0 {
				t.Fatal("unfiltered group result applied before its callback")
			}
			applyUnfiltered()
			if screen.pending || screen.results.err != nil || !reflect.DeepEqual(screen.results.books, unfiltered) ||
				screen.results.total != len(unfiltered) || len(screen.results.bookLabels) != 0 ||
				screen.selection != (openList{}) {
				t.Fatalf("unfiltered group result pending=%t err=%v total=%d books=%d labels=%d selection=%+v",
					screen.pending, screen.results.err, screen.results.total, len(screen.results.books),
					len(screen.results.bookLabels), screen.selection)
			}
			title := libraryResultsTitle(screen, 200)
			if !strings.Contains(title, "[Books: "+selectedName+"] "+fmt.Sprintf("%d", len(unfiltered))) ||
				strings.Contains(title, "Limit:") || strings.Contains(title, "shown") {
				t.Errorf("unfiltered large group title = %q, want exact uncapped count", title)
			}

			if !screen.edit(0, 'x') || screen.query != "x" ||
				!reflect.DeepEqual(screen.results, librarySearchResult{}) || screen.selection != (openList{}) {
				t.Fatalf("group query edit left query=%q results=%+v selection=%+v",
					screen.query, screen.results, screen.selection)
			}
			screen.requestSearch(0, library.EntryID{}, enqueue)
			source.expectGroupCall(t, "x", selectedName, tc.scope, inheritedOrder)
			filtered := groupScenarioBooks("filtered", 2)
			source.reply(t, matchWorkflowReply{books: filtered})
			applyFilter := receiveLibraryScreenEvent(t, callbacks)
			applyFilter()
			if !reflect.DeepEqual(screen.results.books, filtered) || screen.query != "x" {
				t.Fatalf("filtered group results query=%q books=%+v, want %+v", screen.query, screen.results.books, filtered)
			}
			screen.resultsFocused = true
			screen.move(1)
			if screen.selection.selected != 1 {
				t.Fatalf("group selection = %d, want 1", screen.selection.selected)
			}

			screen.applySortOrder(changedOrder, enqueue)
			if screen.order != changedOrder {
				t.Fatalf("group order = %d, want %d", screen.order, changedOrder)
			}
			source.expectGroupCall(t, "x", selectedName, tc.scope, changedOrder)
			sorted := []library.Entry{filtered[1], filtered[0]}
			source.reply(t, matchWorkflowReply{books: sorted})
			applySort := receiveLibraryScreenEvent(t, callbacks)
			applySort()
			if screen.query != "x" || screen.group == nil || screen.group.name != selectedName ||
				screen.group.scope != tc.scope || screen.order != changedOrder ||
				!reflect.DeepEqual(screen.results.books, sorted) {
				t.Fatalf("sorted group query=%q group=%+v order=%d books=%+v",
					screen.query, screen.group, screen.order, screen.results.books)
			}

			r := reader{libraryScreen: screen}
			if err := r.escapeLibraryScreen(nil); err != nil {
				t.Fatal(err)
			}
			if screen.group != nil || screen.pending || screen.timer != nil || screen.cancel != nil ||
				screen.mode != tc.mode || screen.query != parentQuery ||
				screen.selection != parentSelection || screen.order != inheritedOrder ||
				!screen.resultsFocused || screen.openErr != nil || screen.results.err != nil ||
				!slices.Equal(screen.results.names, names) || len(screen.results.books) != 0 ||
				&screen.results.names[0] != &names[0] {
				t.Fatalf("group Esc left group=%+v pending=%t timer=%v cancel=%v mode=%v query=%q selection=%+v order=%d focused=%t results=%+v",
					screen.group, screen.pending, screen.timer, screen.cancel, screen.mode, screen.query,
					screen.selection, screen.order, screen.resultsFocused, screen.results)
			}
			select {
			case call := <-source.calls:
				t.Fatalf("group Esc enqueued unexpected source call %+v", call)
			default:
			}
		})
	}
}

func TestLibraryGroupFiltersAndClears(t *testing.T) {
	for _, tc := range []struct {
		name  string
		mode  librarySearchMode
		scope library.BookScope
		group string
		names []string
		order library.BookOrder
	}{
		{
			name:  "author",
			mode:  librarySearchAuthors,
			scope: library.BookScopeAuthor,
			group: "Группа Автор",
			names: []string{"Группа Автор", "Другой Автор"},
			order: libraryDefaultOrder,
		},
		{
			name:  "series",
			mode:  librarySearchSeries,
			scope: library.BookScopeSeries,
			group: "Цикл",
			names: []string{"Цикл", "Другой Цикл"},
			order: library.BookOrderTitle,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status := library.IndexStatus{SkippedINPXFiles: 1, SkippedINPXRows: 2}
			allBooks := []library.Entry{
				{
					ID: library.EntryID{Source: "stub", Key: "wind-title.fb2"},
					Metadata: book.Metadata{
						Authors: []string{tc.group},
						Series:  "Цикл",
						Title:   "Wind Chaser",
					},
				},
				{
					ID: library.EntryID{Source: "stub", Key: "wind-author.fb2"},
					Metadata: book.Metadata{
						Authors: []string{tc.group, "Wind Writer"},
						Series:  "Цикл",
						Title:   "Calm",
					},
				},
				{
					ID: library.EntryID{Source: "stub", Key: "other.fb2"},
					Metadata: book.Metadata{
						Authors: []string{tc.group},
						Series:  "Цикл",
						Title:   "Other",
					},
				},
			}
			source, stub := newMatchWorkflowSource()
			stub.status = func() library.IndexStatus { return status }
			enqueue, callbacks := librarySortCallbacks()
			screen := &libraryScreen{
				source:    stub,
				mode:      tc.mode,
				query:     "г",
				order:     tc.order,
				results:   librarySearchResult{names: tc.names, total: len(tc.names)},
				selection: openList{selected: 0},
			}
			defer screen.cancelSearch()

			screen.openGroup(enqueue)
			source.expectCall(t, "books", tc.group, tc.scope, tc.order)
			source.reply(t, matchWorkflowReply{books: allBooks})
			receiveLibraryScreenEvent(t, callbacks)()
			if screen.group == nil || screen.group.name != tc.group || len(screen.results.books) != len(allBooks) {
				t.Fatalf("group setup = %+v results=%+v", screen.group, screen.results)
			}

			replaceGroupQuery(t, screen, "  Wind ")
			if screen.results.books != nil || screen.results.err != nil || len(screen.results.bookLabels) != 0 {
				t.Fatalf("typing did not reset group results: %+v", screen.results)
			}
			screen.scheduleSearch(enqueue)
			source.expectGroupCall(t, "  Wind ", tc.group, tc.scope, tc.order)
			if !screen.pending || len(screen.results.books) != 0 {
				t.Fatalf("filtered group request pending=%t results=%+v", screen.pending, screen.results)
			}
			filtered := allBooks[:2]
			source.reply(t, matchWorkflowReply{books: filtered})
			applyFilter := receiveLibraryScreenEvent(t, callbacks)
			applyFilter()
			if screen.pending || screen.results.err != nil || !reflect.DeepEqual(screen.results.books, filtered) ||
				screen.results.total != len(filtered) || screen.results.status != status {
				t.Fatalf("filtered group result pending=%t err=%v total=%d status=%+v books=%+v",
					screen.pending, screen.results.err, screen.results.total, screen.results.status, screen.results.books)
			}
			wantLabels := expectedBookLabels(t, "  Wind ", library.BookScopeAll, filtered)
			requireWorkflowLabels(t, screen.results.bookLabels, wantLabels, "group filtered")
			requireWorkflowHighlightTexts(t, screen.results.bookLabels[0], "Wind")
			requireWorkflowHighlightTexts(t, screen.results.bookLabels[1], "Wind")

			// Clearing the field reloads the full exact group without annotations.
			replaceGroupQuery(t, screen, "")
			screen.scheduleSearch(enqueue)
			source.expectCall(t, "books", tc.group, tc.scope, tc.order)
			source.reply(t, matchWorkflowReply{books: allBooks})
			receiveLibraryScreenEvent(t, callbacks)()
			if screen.query != "" || screen.pending || screen.results.err != nil ||
				!reflect.DeepEqual(screen.results.books, allBooks) || len(screen.results.bookLabels) != 0 ||
				screen.results.status != status {
				t.Fatalf("cleared group reload query=%q pending=%t err=%v labels=%d status=%+v books=%+v",
					screen.query, screen.pending, screen.results.err, len(screen.results.bookLabels),
					screen.results.status, screen.results.books)
			}

			// Whitespace-only input also reloads the full unannotated group.
			replaceGroupQuery(t, screen, "   ")
			screen.scheduleSearch(enqueue)
			source.expectCall(t, "books", tc.group, tc.scope, tc.order)
			source.reply(t, matchWorkflowReply{books: allBooks})
			receiveLibraryScreenEvent(t, callbacks)()
			if screen.query != "   " || screen.pending || !reflect.DeepEqual(screen.results.books, allBooks) ||
				len(screen.results.bookLabels) != 0 {
				t.Fatalf("whitespace group reload query=%q pending=%t labels=%d books=%+v",
					screen.query, screen.pending, len(screen.results.bookLabels), screen.results.books)
			}

			for _, query := range []string{" ...!! ", "missing"} {
				replaceGroupQuery(t, screen, query)
				screen.scheduleSearch(enqueue)
				source.expectGroupCall(t, query, tc.group, tc.scope, tc.order)
				source.reply(t, matchWorkflowReply{})
				receiveLibraryScreenEvent(t, callbacks)()
				if screen.pending || screen.results.err != nil || len(screen.results.books) != 0 {
					t.Fatalf("query %q result pending=%t err=%v books=%+v", query, screen.pending, screen.results.err, screen.results.books)
				}
				g := newLibraryScreenGUI(t)
				if err := drawLibraryResultsPane(g, libraryLoadingTheme(), screen, 2, 4, 40, 6); err != nil {
					t.Fatalf("draw no-results pane: %v", err)
				}
				view, err := g.View(libraryResultsView)
				if err != nil {
					t.Fatal(err)
				}
				rendered := strings.Join(view.BufferLines(), "\n")
				if !strings.Contains(rendered, "No results") {
					t.Errorf("query %q pane = %q, want No results", query, rendered)
				}
			}

			// Source errors display and a later edit clears them and retries.
			searchErr := errors.New("group search failed")
			replaceGroupQuery(t, screen, "boom")
			screen.scheduleSearch(enqueue)
			source.expectGroupCall(t, "boom", tc.group, tc.scope, tc.order)
			source.reply(t, matchWorkflowReply{err: searchErr})
			receiveLibraryScreenEvent(t, callbacks)()
			if screen.pending || !errors.Is(screen.results.err, searchErr) || len(screen.results.books) != 0 {
				t.Fatalf("error result pending=%t err=%v books=%+v", screen.pending, screen.results.err, screen.results.books)
			}
			g := newLibraryScreenGUI(t)
			if err := drawLibraryResultsPane(g, libraryLoadingTheme(), screen, 2, 4, 40, 6); err != nil {
				t.Fatalf("draw error pane: %v", err)
			}
			view, err := g.View(libraryResultsView)
			if err != nil {
				t.Fatal(err)
			}
			if rendered := strings.Join(view.BufferLines(), "\n"); !strings.Contains(rendered, searchErr.Error()) {
				t.Errorf("error pane = %q, want %q", rendered, searchErr.Error())
			}

			replaceGroupQuery(t, screen, "wind")
			if !reflect.DeepEqual(screen.results, librarySearchResult{}) || screen.selection != (openList{}) {
				t.Fatalf("edit after error left results=%+v selection=%+v", screen.results, screen.selection)
			}
			screen.scheduleSearch(enqueue)
			source.expectGroupCall(t, "wind", tc.group, tc.scope, tc.order)
			source.reply(t, matchWorkflowReply{books: filtered})
			receiveLibraryScreenEvent(t, callbacks)()
			if screen.pending || screen.results.err != nil || !reflect.DeepEqual(screen.results.books, filtered) ||
				screen.results.status != status {
				t.Fatalf("recovered group result pending=%t err=%v status=%+v books=%+v",
					screen.pending, screen.results.err, screen.results.status, screen.results.books)
			}
			wantRecovered := expectedBookLabels(t, "wind", library.BookScopeAll, filtered)
			requireWorkflowLabels(t, screen.results.bookLabels, wantRecovered, "group recovered")
		})
	}
}

func TestLibraryGroupIgnoresStaleSearchOnReturn(t *testing.T) {
	names := []string{"Первый", "Второй"}
	groupA := []library.Entry{{ID: library.EntryID{Source: "stub", Key: "a.fb2"}}}
	groupB := []library.Entry{{ID: library.EntryID{Source: "stub", Key: "b.fb2"}}}
	filteredA := []library.Entry{{ID: library.EntryID{Source: "stub", Key: "a-filtered.fb2"}}}

	source, stub := newMatchWorkflowSource()
	enqueue, callbacks := librarySortCallbacks()
	parentSelection := openList{selected: 0}
	screen := &libraryScreen{
		source:    stub,
		mode:      librarySearchAuthors,
		query:     "запрос",
		order:     libraryDefaultOrder,
		results:   librarySearchResult{names: names, total: len(names)},
		selection: parentSelection,
	}
	defer screen.cancelSearch()
	r := reader{libraryScreen: screen}

	screen.openGroup(enqueue)
	source.expectCall(t, "books", names[0], library.BookScopeAuthor, libraryDefaultOrder)
	source.reply(t, matchWorkflowReply{books: groupA})
	receiveLibraryScreenEvent(t, callbacks)()

	// Deliver one stale filtered completion after Esc while the name tab is restored.
	replaceGroupQuery(t, screen, "old")
	screen.requestSearch(0, library.EntryID{}, enqueue)
	staleCall := source.expectGroupCall(t, "old", names[0], library.BookScopeAuthor, libraryDefaultOrder)
	source.reply(t, matchWorkflowReply{books: filteredA})
	applyStale := receiveLibraryScreenEvent(t, callbacks)
	if err := r.escapeLibraryScreen(nil); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(staleCall.ctx.Err(), context.Canceled) {
		t.Fatalf("group Esc left filtered context err = %v, want context.Canceled", staleCall.ctx.Err())
	}
	if screen.group != nil || screen.pending || screen.mode != librarySearchAuthors ||
		screen.query != "запрос" || !slices.Equal(screen.results.names, names) ||
		screen.selection != parentSelection || len(screen.results.books) != 0 {
		t.Fatalf("restored names before stale callback: group=%+v pending=%t mode=%v query=%q selection=%+v results=%+v",
			screen.group, screen.pending, screen.mode, screen.query, screen.selection, screen.results)
	}
	applyStale()
	if screen.group != nil || screen.pending || screen.mode != librarySearchAuthors ||
		screen.query != "запрос" || !slices.Equal(screen.results.names, names) ||
		screen.selection != parentSelection || len(screen.results.books) != 0 {
		t.Fatalf("stale group callback changed restored names: group=%+v pending=%t mode=%v query=%q selection=%+v results=%+v",
			screen.group, screen.pending, screen.mode, screen.query, screen.selection, screen.results)
	}

	// Queue a second filtered completion, Esc, and open another group before delivery.
	screen.openGroup(enqueue)
	source.expectCall(t, "books", names[0], library.BookScopeAuthor, libraryDefaultOrder)
	source.reply(t, matchWorkflowReply{books: groupA})
	receiveLibraryScreenEvent(t, callbacks)()
	replaceGroupQuery(t, screen, "old-again")
	screen.requestSearch(0, library.EntryID{}, enqueue)
	staleCall2 := source.expectGroupCall(t, "old-again", names[0], library.BookScopeAuthor, libraryDefaultOrder)
	source.reply(t, matchWorkflowReply{books: filteredA})
	applyStale2 := receiveLibraryScreenEvent(t, callbacks)
	if err := r.escapeLibraryScreen(nil); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(staleCall2.ctx.Err(), context.Canceled) {
		t.Fatalf("second group Esc left filtered context err = %v, want context.Canceled", staleCall2.ctx.Err())
	}

	screen.move(1)
	newSelection := screen.selection
	screen.openGroup(enqueue)
	if screen.group == nil || screen.group.name != names[1] || !screen.pending {
		t.Fatalf("new group = %+v pending=%t, want pending %q", screen.group, screen.pending, names[1])
	}
	source.expectCall(t, "books", names[1], library.BookScopeAuthor, libraryDefaultOrder)
	applyStale2()
	if screen.group == nil || screen.group.name != names[1] || !screen.pending ||
		len(screen.results.books) != 0 || len(screen.results.names) != 0 ||
		!slices.Equal(screen.group.parentResults.names, names) ||
		screen.group.parentSelection != newSelection {
		t.Fatalf("stale callback changed new group: group=%+v pending=%t results=%+v",
			screen.group, screen.pending, screen.results)
	}
	source.reply(t, matchWorkflowReply{books: groupB})
	applyNew := receiveLibraryScreenEvent(t, callbacks)
	applyNew()
	if screen.group == nil || screen.group.name != names[1] || screen.pending || screen.results.err != nil ||
		!reflect.DeepEqual(screen.results.books, groupB) ||
		!slices.Equal(screen.group.parentResults.names, names) ||
		screen.group.parentSelection != newSelection {
		t.Fatalf("new group result group=%+v pending=%t results=%+v", screen.group, screen.pending, screen.results)
	}
	applyStale2()
	if screen.group == nil || screen.group.name != names[1] ||
		!reflect.DeepEqual(screen.results.books, groupB) ||
		!slices.Equal(screen.group.parentResults.names, names) {
		t.Fatalf("reapplied stale callback overwrote new group: group=%+v results=%+v", screen.group, screen.results)
	}
}

func TestLibraryGroupSortPreservesMatchingBook(t *testing.T) {
	for _, tc := range []struct {
		name  string
		mode  librarySearchMode
		scope library.BookScope
		group string
	}{
		{name: "author", mode: librarySearchAuthors, scope: library.BookScopeAuthor, group: "Group Author"},
		{name: "series", mode: librarySearchSeries, scope: library.BookScopeSeries, group: "Group Series"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bookA := library.Entry{
				ID:       library.EntryID{Source: "stub", Key: "a.fb2"},
				Metadata: book.Metadata{Title: "Wind Alpha", Authors: []string{tc.group}, Series: tc.group},
			}
			bookB := library.Entry{
				ID:       library.EntryID{Source: "stub", Key: "b.fb2"},
				Metadata: book.Metadata{Title: "Wind Beta", Authors: []string{tc.group}, Series: tc.group},
			}
			bookC := library.Entry{
				ID:       library.EntryID{Source: "stub", Key: "c.fb2"},
				Metadata: book.Metadata{Title: "Wind Gamma", Authors: []string{tc.group}, Series: tc.group},
			}
			source, stub := newMatchWorkflowSource()
			enqueue, callbacks := librarySortCallbacks()
			screen := &libraryScreen{
				source:    stub,
				mode:      tc.mode,
				query:     "parent",
				order:     library.BookOrderAuthor,
				results:   librarySearchResult{names: []string{tc.group}, total: 1},
				selection: openList{selected: 0},
			}
			defer screen.cancelSearch()

			screen.openGroup(enqueue)
			source.expectCall(t, "books", tc.group, tc.scope, library.BookOrderAuthor)
			source.reply(t, matchWorkflowReply{books: []library.Entry{bookA, bookB, bookC}})
			receiveLibraryScreenEvent(t, callbacks)()

			replaceGroupQuery(t, screen, "wind")
			screen.requestSearch(0, library.EntryID{}, enqueue)
			source.expectGroupCall(t, "wind", tc.group, tc.scope, library.BookOrderAuthor)
			source.reply(t, matchWorkflowReply{books: []library.Entry{bookA, bookB, bookC}})
			receiveLibraryScreenEvent(t, callbacks)()
			screen.resultsFocused = true
			screen.move(1)
			if entry, ok := screen.selectedBook(); !ok || entry.ID != bookB.ID {
				t.Fatalf("selected group book = %v (%t), want %v", entry.ID, ok, bookB.ID)
			}

			screen.applySortOrder(library.BookOrderTitle, enqueue)
			source.expectGroupCall(t, "wind", tc.group, tc.scope, library.BookOrderTitle)
			if screen.query != "wind" || screen.group == nil || screen.group.name != tc.group ||
				screen.group.scope != tc.scope || screen.group.parentOrder != library.BookOrderAuthor {
				t.Fatalf("sort retained query=%q group=%+v", screen.query, screen.group)
			}
			reordered := []library.Entry{bookC, bookA, bookB}
			source.reply(t, matchWorkflowReply{books: reordered})
			receiveLibraryScreenEvent(t, callbacks)()
			if screen.order != library.BookOrderTitle || screen.query != "wind" ||
				screen.group == nil || screen.group.name != tc.group || screen.group.scope != tc.scope ||
				screen.group.parentOrder != library.BookOrderAuthor ||
				screen.selection.selected != 2 {
				t.Fatalf("title sort state order=%d query=%q selection=%d group=%+v",
					screen.order, screen.query, screen.selection.selected, screen.group)
			}
			if entry, ok := screen.selectedBook(); !ok || entry.ID != bookB.ID {
				t.Fatalf("sorted group selected book = %v (%t), want preserved %v", entry.ID, ok, bookB.ID)
			}
			wantLabels := expectedBookLabels(t, "wind", library.BookScopeAll, reordered)
			requireWorkflowLabels(t, screen.results.bookLabels, wantLabels, "group sorted")

			screen.applySortOrder(library.BookOrderSeries, enqueue)
			source.expectGroupCall(t, "wind", tc.group, tc.scope, library.BookOrderSeries)
			source.reply(t, matchWorkflowReply{books: []library.Entry{bookA, bookC}})
			receiveLibraryScreenEvent(t, callbacks)()
			if screen.order != library.BookOrderSeries || screen.selection.selected != 0 ||
				screen.selection.top != 0 || screen.query != "wind" ||
				screen.group == nil || screen.group.name != tc.group || screen.group.scope != tc.scope ||
				screen.group.parentOrder != library.BookOrderAuthor {
				t.Fatalf("missing selection sort state order=%d selection=%+v query=%q group=%+v",
					screen.order, screen.selection, screen.query, screen.group)
			}
			if entry, ok := screen.selectedBook(); !ok || entry.ID != bookA.ID {
				t.Fatalf("missing selected book reset to %v (%t), want first row %v", entry.ID, ok, bookA.ID)
			}

			capped := make([]library.Entry, library.SearchResultLimit)
			for i := range capped {
				capped[i] = library.Entry{
					ID:       library.EntryID{Source: "stub", Key: fmt.Sprintf("cap-%03d.fb2", i)},
					Metadata: book.Metadata{Title: fmt.Sprintf("Wind Cap %03d", i)},
				}
			}
			screen.applySortOrder(library.BookOrderAuthor, enqueue)
			source.expectGroupCall(t, "wind", tc.group, tc.scope, library.BookOrderAuthor)
			source.reply(t, matchWorkflowReply{books: capped, total: library.SearchResultLimit + 20})
			receiveLibraryScreenEvent(t, callbacks)()
			if screen.results.total != library.SearchResultLimit+20 ||
				len(screen.results.books) != library.SearchResultLimit {
				t.Fatalf("capped group total=%d books=%d, want %d / %d",
					screen.results.total, len(screen.results.books), library.SearchResultLimit+20, library.SearchResultLimit)
			}
			title := libraryResultsTitle(screen, 200)
			wantTitle := "[Books: " + tc.group + "] 520 · 500 shown"
			if !strings.Contains(title, wantTitle) {
				t.Errorf("capped group title = %q, want %q", title, wantTitle)
			}
		})
	}
}
