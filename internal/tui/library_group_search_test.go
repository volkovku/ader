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

func scopeForMode(mode LibrarySearchMode) library.BookScope {
	if mode == LibrarySearchSeries {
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

func replaceGroupQuery(t *testing.T, screen *LibrarySearchPresenter, query string) {
	t.Helper()
	for screen.Edit(gocui.KeyBackspace2, 0) {
	}
	if screen.Query != "" {
		t.Fatalf("clearing group query left %q", screen.Query)
	}
	for _, ch := range query {
		if ch == ' ' {
			if !screen.Edit(gocui.KeySpace, 0) {
				t.Fatal("group editor rejected space")
			}
			continue
		}
		if !screen.Edit(0, ch) {
			t.Fatalf("group editor rejected %q", ch)
		}
	}
	if screen.Query != query {
		t.Fatalf("group query = %q, want %q", screen.Query, query)
	}
}

func TestLibraryGroupEntryAndReturn(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mode   LibrarySearchMode
		scope  library.BookScope
		lookup string
	}{
		{name: "author", mode: LibrarySearchAuthors, scope: library.BookScopeAuthor, lookup: "books"},
		{name: "series", mode: LibrarySearchSeries, scope: library.BookScopeSeries, lookup: "books"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const parentQuery = "имя"
			const inheritedOrder = library.BookOrderTitle
			const changedOrder = library.BookOrderSeries
			names := []string{"Первый", "Второй", "Целевое Имя", "Четвертый"}
			selectedIndex := 2
			selectedName := names[selectedIndex]
			parentSelection := OpenList{Selected: selectedIndex, Top: 1}
			parentResults := LibrarySearchResult{Names: names, Total: len(names)}

			source, stub := newMatchWorkflowSource()
			enqueue, callbacks := librarySortCallbacks()
			screen := &LibrarySearchPresenter{
				Source:         stub,
				Mode:           tc.mode,
				Query:          parentQuery,
				Order:          inheritedOrder,
				Results:        parentResults,
				Selection:      parentSelection,
				ResultsFocused: true,
				OpenErr:        errors.New("старая ошибка"),
			}
			defer screen.CancelSearch()

			screen.OpenGroup(enqueue)
			if screen.Group == nil || screen.Group.Name != selectedName || screen.Group.Scope != tc.scope {
				t.Fatalf("opened group = %+v, want %q scope %d", screen.Group, selectedName, tc.scope)
			}
			if screen.Group.ParentMode != tc.mode || screen.Group.ParentQuery != parentQuery ||
				screen.Group.ParentOrder != inheritedOrder || !screen.Group.ParentResultsFocused ||
				screen.Group.ParentSelection != parentSelection ||
				&screen.Group.ParentResults.Names[0] != &names[0] ||
				screen.Group.ParentResults.Total != len(names) {
				t.Fatalf("saved parent state = %+v, want original tab state without copying result slices", screen.Group)
			}
			if screen.Query != "" || screen.Mode != LibrarySearchAll || screen.ResultsFocused ||
				screen.Selection != (OpenList{}) || screen.OpenErr != nil || !screen.Pending ||
				len(screen.Results.Books) != 0 || len(screen.Results.Names) != 0 {
				t.Fatalf("group open state query=%q mode=%v focused=%t selection=%+v openErr=%v pending=%t results=%+v",
					screen.Query, screen.Mode, screen.ResultsFocused, screen.Selection, screen.OpenErr,
					screen.Pending, screen.Results)
			}
			source.expectCall(t, tc.lookup, selectedName, tc.scope, inheritedOrder)

			unfiltered := groupScenarioBooks("all", library.SearchResultLimit+20)
			source.reply(t, matchWorkflowReply{books: unfiltered})
			applyUnfiltered := receiveLibraryScreenEvent(t, callbacks)
			if !screen.Pending || len(screen.Results.Books) != 0 {
				t.Fatal("unfiltered group result applied before its callback")
			}
			applyUnfiltered()
			if screen.Pending || screen.Results.Err != nil || !reflect.DeepEqual(screen.Results.Books, unfiltered) ||
				screen.Results.Total != len(unfiltered) || len(screen.Results.BookLabels) != 0 ||
				screen.Selection != (OpenList{}) {
				t.Fatalf("unfiltered group result pending=%t err=%v total=%d books=%d labels=%d selection=%+v",
					screen.Pending, screen.Results.Err, screen.Results.Total, len(screen.Results.Books),
					len(screen.Results.BookLabels), screen.Selection)
			}
			title := LibraryResultsTitle(screen, 200)
			if !strings.Contains(title, "[Books: "+selectedName+"] "+fmt.Sprintf("%d", len(unfiltered))) ||
				strings.Contains(title, "Limit:") || strings.Contains(title, "shown") {
				t.Errorf("unfiltered large group title = %q, want exact uncapped count", title)
			}

			if !screen.Edit(0, 'x') || screen.Query != "x" ||
				!reflect.DeepEqual(screen.Results, LibrarySearchResult{}) || screen.Selection != (OpenList{}) {
				t.Fatalf("group query edit left query=%q results=%+v selection=%+v",
					screen.Query, screen.Results, screen.Selection)
			}
			screen.RequestSearch(0, library.EntryID{}, enqueue)
			source.expectGroupCall(t, "x", selectedName, tc.scope, inheritedOrder)
			filtered := groupScenarioBooks("filtered", 2)
			source.reply(t, matchWorkflowReply{books: filtered})
			applyFilter := receiveLibraryScreenEvent(t, callbacks)
			applyFilter()
			if !reflect.DeepEqual(screen.Results.Books, filtered) || screen.Query != "x" {
				t.Fatalf("filtered group results query=%q books=%+v, want %+v", screen.Query, screen.Results.Books, filtered)
			}
			screen.ResultsFocused = true
			screen.Move(1)
			if screen.Selection.Selected != 1 {
				t.Fatalf("group selection = %d, want 1", screen.Selection.Selected)
			}

			screen.ApplySortOrder(changedOrder, enqueue)
			if screen.Order != changedOrder {
				t.Fatalf("group order = %d, want %d", screen.Order, changedOrder)
			}
			source.expectGroupCall(t, "x", selectedName, tc.scope, changedOrder)
			sorted := []library.Entry{filtered[1], filtered[0]}
			source.reply(t, matchWorkflowReply{books: sorted})
			applySort := receiveLibraryScreenEvent(t, callbacks)
			applySort()
			if screen.Query != "x" || screen.Group == nil || screen.Group.Name != selectedName ||
				screen.Group.Scope != tc.scope || screen.Order != changedOrder ||
				!reflect.DeepEqual(screen.Results.Books, sorted) {
				t.Fatalf("sorted group query=%q group=%+v order=%d books=%+v",
					screen.Query, screen.Group, screen.Order, screen.Results.Books)
			}

			r := AppPresenter{libraryScreen: screen}
			if err := terminalForTest(&r).escapeLibraryScreen(nil); err != nil {
				t.Fatal(err)
			}
			if screen.Group != nil || screen.Pending || screen.Timer != nil || screen.Cancel != nil ||
				screen.Mode != tc.mode || screen.Query != parentQuery ||
				screen.Selection != parentSelection || screen.Order != inheritedOrder ||
				!screen.ResultsFocused || screen.OpenErr != nil || screen.Results.Err != nil ||
				!slices.Equal(screen.Results.Names, names) || len(screen.Results.Books) != 0 ||
				&screen.Results.Names[0] != &names[0] {
				t.Fatalf("group Esc left group=%+v pending=%t timer=%v cancel=%v mode=%v query=%q selection=%+v order=%d focused=%t results=%+v",
					screen.Group, screen.Pending, screen.Timer, screen.Cancel, screen.Mode, screen.Query,
					screen.Selection, screen.Order, screen.ResultsFocused, screen.Results)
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
		mode  LibrarySearchMode
		scope library.BookScope
		group string
		names []string
		order library.BookOrder
	}{
		{
			name:  "author",
			mode:  LibrarySearchAuthors,
			scope: library.BookScopeAuthor,
			group: "Группа Автор",
			names: []string{"Группа Автор", "Другой Автор"},
			order: LibraryDefaultOrder,
		},
		{
			name:  "series",
			mode:  LibrarySearchSeries,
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
			screen := &LibrarySearchPresenter{
				Source:    stub,
				Mode:      tc.mode,
				Query:     "г",
				Order:     tc.order,
				Results:   LibrarySearchResult{Names: tc.names, Total: len(tc.names)},
				Selection: OpenList{Selected: 0},
			}
			defer screen.CancelSearch()

			screen.OpenGroup(enqueue)
			source.expectCall(t, "books", tc.group, tc.scope, tc.order)
			source.reply(t, matchWorkflowReply{books: allBooks})
			receiveLibraryScreenEvent(t, callbacks)()
			if screen.Group == nil || screen.Group.Name != tc.group || len(screen.Results.Books) != len(allBooks) {
				t.Fatalf("group setup = %+v results=%+v", screen.Group, screen.Results)
			}

			replaceGroupQuery(t, screen, "  Wind ")
			if screen.Results.Books != nil || screen.Results.Err != nil || len(screen.Results.BookLabels) != 0 {
				t.Fatalf("typing did not reset group results: %+v", screen.Results)
			}
			screen.ScheduleSearch(enqueue)
			source.expectGroupCall(t, "  Wind ", tc.group, tc.scope, tc.order)
			if !screen.Pending || len(screen.Results.Books) != 0 {
				t.Fatalf("filtered group request pending=%t results=%+v", screen.Pending, screen.Results)
			}
			filtered := allBooks[:2]
			source.reply(t, matchWorkflowReply{books: filtered})
			applyFilter := receiveLibraryScreenEvent(t, callbacks)
			applyFilter()
			if screen.Pending || screen.Results.Err != nil || !reflect.DeepEqual(screen.Results.Books, filtered) ||
				screen.Results.Total != len(filtered) || screen.Results.Status != status {
				t.Fatalf("filtered group result pending=%t err=%v total=%d status=%+v books=%+v",
					screen.Pending, screen.Results.Err, screen.Results.Total, screen.Results.Status, screen.Results.Books)
			}
			wantLabels := expectedBookLabels(t, "  Wind ", library.BookScopeAll, filtered)
			requireWorkflowLabels(t, screen.Results.BookLabels, wantLabels, "group filtered")
			requireWorkflowHighlightTexts(t, screen.Results.BookLabels[0], "Wind")
			requireWorkflowHighlightTexts(t, screen.Results.BookLabels[1], "Wind")

			// Clearing the field reloads the full exact group without annotations.
			replaceGroupQuery(t, screen, "")
			screen.ScheduleSearch(enqueue)
			source.expectCall(t, "books", tc.group, tc.scope, tc.order)
			source.reply(t, matchWorkflowReply{books: allBooks})
			receiveLibraryScreenEvent(t, callbacks)()
			if screen.Query != "" || screen.Pending || screen.Results.Err != nil ||
				!reflect.DeepEqual(screen.Results.Books, allBooks) || len(screen.Results.BookLabels) != 0 ||
				screen.Results.Status != status {
				t.Fatalf("cleared group reload query=%q pending=%t err=%v labels=%d status=%+v books=%+v",
					screen.Query, screen.Pending, screen.Results.Err, len(screen.Results.BookLabels),
					screen.Results.Status, screen.Results.Books)
			}

			// Whitespace-only input also reloads the full unannotated group.
			replaceGroupQuery(t, screen, "   ")
			screen.ScheduleSearch(enqueue)
			source.expectCall(t, "books", tc.group, tc.scope, tc.order)
			source.reply(t, matchWorkflowReply{books: allBooks})
			receiveLibraryScreenEvent(t, callbacks)()
			if screen.Query != "   " || screen.Pending || !reflect.DeepEqual(screen.Results.Books, allBooks) ||
				len(screen.Results.BookLabels) != 0 {
				t.Fatalf("whitespace group reload query=%q pending=%t labels=%d books=%+v",
					screen.Query, screen.Pending, len(screen.Results.BookLabels), screen.Results.Books)
			}

			for _, query := range []string{" ...!! ", "missing"} {
				replaceGroupQuery(t, screen, query)
				screen.ScheduleSearch(enqueue)
				source.expectGroupCall(t, query, tc.group, tc.scope, tc.order)
				source.reply(t, matchWorkflowReply{})
				receiveLibraryScreenEvent(t, callbacks)()
				if screen.Pending || screen.Results.Err != nil || len(screen.Results.Books) != 0 {
					t.Fatalf("query %q result pending=%t err=%v books=%+v", query, screen.Pending, screen.Results.Err, screen.Results.Books)
				}
				g := newLibraryScreenGUI(t)
				if err := DrawLibraryResultsPane(g, libraryLoadingTheme(), screen, 2, 4, 40, 6); err != nil {
					t.Fatalf("draw no-results pane: %v", err)
				}
				view, err := g.View(LibraryResultsView)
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
			screen.ScheduleSearch(enqueue)
			source.expectGroupCall(t, "boom", tc.group, tc.scope, tc.order)
			source.reply(t, matchWorkflowReply{err: searchErr})
			receiveLibraryScreenEvent(t, callbacks)()
			if screen.Pending || !errors.Is(screen.Results.Err, searchErr) || len(screen.Results.Books) != 0 {
				t.Fatalf("error result pending=%t err=%v books=%+v", screen.Pending, screen.Results.Err, screen.Results.Books)
			}
			g := newLibraryScreenGUI(t)
			if err := DrawLibraryResultsPane(g, libraryLoadingTheme(), screen, 2, 4, 40, 6); err != nil {
				t.Fatalf("draw error pane: %v", err)
			}
			view, err := g.View(LibraryResultsView)
			if err != nil {
				t.Fatal(err)
			}
			if rendered := strings.Join(view.BufferLines(), "\n"); !strings.Contains(rendered, searchErr.Error()) {
				t.Errorf("error pane = %q, want %q", rendered, searchErr.Error())
			}

			replaceGroupQuery(t, screen, "wind")
			if !reflect.DeepEqual(screen.Results, LibrarySearchResult{}) || screen.Selection != (OpenList{}) {
				t.Fatalf("edit after error left results=%+v selection=%+v", screen.Results, screen.Selection)
			}
			screen.ScheduleSearch(enqueue)
			source.expectGroupCall(t, "wind", tc.group, tc.scope, tc.order)
			source.reply(t, matchWorkflowReply{books: filtered})
			receiveLibraryScreenEvent(t, callbacks)()
			if screen.Pending || screen.Results.Err != nil || !reflect.DeepEqual(screen.Results.Books, filtered) ||
				screen.Results.Status != status {
				t.Fatalf("recovered group result pending=%t err=%v status=%+v books=%+v",
					screen.Pending, screen.Results.Err, screen.Results.Status, screen.Results.Books)
			}
			wantRecovered := expectedBookLabels(t, "wind", library.BookScopeAll, filtered)
			requireWorkflowLabels(t, screen.Results.BookLabels, wantRecovered, "group recovered")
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
	parentSelection := OpenList{Selected: 0}
	screen := &LibrarySearchPresenter{
		Source:    stub,
		Mode:      LibrarySearchAuthors,
		Query:     "запрос",
		Order:     LibraryDefaultOrder,
		Results:   LibrarySearchResult{Names: names, Total: len(names)},
		Selection: parentSelection,
	}
	defer screen.CancelSearch()
	r := AppPresenter{libraryScreen: screen}

	screen.OpenGroup(enqueue)
	source.expectCall(t, "books", names[0], library.BookScopeAuthor, LibraryDefaultOrder)
	source.reply(t, matchWorkflowReply{books: groupA})
	receiveLibraryScreenEvent(t, callbacks)()

	// Deliver one stale filtered completion after Esc while the name tab is restored.
	replaceGroupQuery(t, screen, "old")
	screen.RequestSearch(0, library.EntryID{}, enqueue)
	staleCall := source.expectGroupCall(t, "old", names[0], library.BookScopeAuthor, LibraryDefaultOrder)
	source.reply(t, matchWorkflowReply{books: filteredA})
	applyStale := receiveLibraryScreenEvent(t, callbacks)
	if err := terminalForTest(&r).escapeLibraryScreen(nil); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(staleCall.ctx.Err(), context.Canceled) {
		t.Fatalf("group Esc left filtered context err = %v, want context.Canceled", staleCall.ctx.Err())
	}
	if screen.Group != nil || screen.Pending || screen.Mode != LibrarySearchAuthors ||
		screen.Query != "запрос" || !slices.Equal(screen.Results.Names, names) ||
		screen.Selection != parentSelection || len(screen.Results.Books) != 0 {
		t.Fatalf("restored names before stale callback: group=%+v pending=%t mode=%v query=%q selection=%+v results=%+v",
			screen.Group, screen.Pending, screen.Mode, screen.Query, screen.Selection, screen.Results)
	}
	applyStale()
	if screen.Group != nil || screen.Pending || screen.Mode != LibrarySearchAuthors ||
		screen.Query != "запрос" || !slices.Equal(screen.Results.Names, names) ||
		screen.Selection != parentSelection || len(screen.Results.Books) != 0 {
		t.Fatalf("stale group callback changed restored names: group=%+v pending=%t mode=%v query=%q selection=%+v results=%+v",
			screen.Group, screen.Pending, screen.Mode, screen.Query, screen.Selection, screen.Results)
	}

	// Queue a second filtered completion, Esc, and open another group before delivery.
	screen.OpenGroup(enqueue)
	source.expectCall(t, "books", names[0], library.BookScopeAuthor, LibraryDefaultOrder)
	source.reply(t, matchWorkflowReply{books: groupA})
	receiveLibraryScreenEvent(t, callbacks)()
	replaceGroupQuery(t, screen, "old-again")
	screen.RequestSearch(0, library.EntryID{}, enqueue)
	staleCall2 := source.expectGroupCall(t, "old-again", names[0], library.BookScopeAuthor, LibraryDefaultOrder)
	source.reply(t, matchWorkflowReply{books: filteredA})
	applyStale2 := receiveLibraryScreenEvent(t, callbacks)
	if err := terminalForTest(&r).escapeLibraryScreen(nil); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(staleCall2.ctx.Err(), context.Canceled) {
		t.Fatalf("second group Esc left filtered context err = %v, want context.Canceled", staleCall2.ctx.Err())
	}

	screen.Move(1)
	newSelection := screen.Selection
	screen.OpenGroup(enqueue)
	if screen.Group == nil || screen.Group.Name != names[1] || !screen.Pending {
		t.Fatalf("new group = %+v pending=%t, want pending %q", screen.Group, screen.Pending, names[1])
	}
	source.expectCall(t, "books", names[1], library.BookScopeAuthor, LibraryDefaultOrder)
	applyStale2()
	if screen.Group == nil || screen.Group.Name != names[1] || !screen.Pending ||
		len(screen.Results.Books) != 0 || len(screen.Results.Names) != 0 ||
		!slices.Equal(screen.Group.ParentResults.Names, names) ||
		screen.Group.ParentSelection != newSelection {
		t.Fatalf("stale callback changed new group: group=%+v pending=%t results=%+v",
			screen.Group, screen.Pending, screen.Results)
	}
	source.reply(t, matchWorkflowReply{books: groupB})
	applyNew := receiveLibraryScreenEvent(t, callbacks)
	applyNew()
	if screen.Group == nil || screen.Group.Name != names[1] || screen.Pending || screen.Results.Err != nil ||
		!reflect.DeepEqual(screen.Results.Books, groupB) ||
		!slices.Equal(screen.Group.ParentResults.Names, names) ||
		screen.Group.ParentSelection != newSelection {
		t.Fatalf("new group result group=%+v pending=%t results=%+v", screen.Group, screen.Pending, screen.Results)
	}
	applyStale2()
	if screen.Group == nil || screen.Group.Name != names[1] ||
		!reflect.DeepEqual(screen.Results.Books, groupB) ||
		!slices.Equal(screen.Group.ParentResults.Names, names) {
		t.Fatalf("reapplied stale callback overwrote new group: group=%+v results=%+v", screen.Group, screen.Results)
	}
}

func TestLibraryGroupSortPreservesMatchingBook(t *testing.T) {
	for _, tc := range []struct {
		name  string
		mode  LibrarySearchMode
		scope library.BookScope
		group string
	}{
		{name: "author", mode: LibrarySearchAuthors, scope: library.BookScopeAuthor, group: "Group Author"},
		{name: "series", mode: LibrarySearchSeries, scope: library.BookScopeSeries, group: "Group Series"},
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
			screen := &LibrarySearchPresenter{
				Source:    stub,
				Mode:      tc.mode,
				Query:     "parent",
				Order:     library.BookOrderAuthor,
				Results:   LibrarySearchResult{Names: []string{tc.group}, Total: 1},
				Selection: OpenList{Selected: 0},
			}
			defer screen.CancelSearch()

			screen.OpenGroup(enqueue)
			source.expectCall(t, "books", tc.group, tc.scope, library.BookOrderAuthor)
			source.reply(t, matchWorkflowReply{books: []library.Entry{bookA, bookB, bookC}})
			receiveLibraryScreenEvent(t, callbacks)()

			replaceGroupQuery(t, screen, "wind")
			screen.RequestSearch(0, library.EntryID{}, enqueue)
			source.expectGroupCall(t, "wind", tc.group, tc.scope, library.BookOrderAuthor)
			source.reply(t, matchWorkflowReply{books: []library.Entry{bookA, bookB, bookC}})
			receiveLibraryScreenEvent(t, callbacks)()
			screen.ResultsFocused = true
			screen.Move(1)
			if entry, ok := screen.SelectedBook(); !ok || entry.ID != bookB.ID {
				t.Fatalf("selected group book = %v (%t), want %v", entry.ID, ok, bookB.ID)
			}

			screen.ApplySortOrder(library.BookOrderTitle, enqueue)
			source.expectGroupCall(t, "wind", tc.group, tc.scope, library.BookOrderTitle)
			if screen.Query != "wind" || screen.Group == nil || screen.Group.Name != tc.group ||
				screen.Group.Scope != tc.scope || screen.Group.ParentOrder != library.BookOrderAuthor {
				t.Fatalf("sort retained query=%q group=%+v", screen.Query, screen.Group)
			}
			reordered := []library.Entry{bookC, bookA, bookB}
			source.reply(t, matchWorkflowReply{books: reordered})
			receiveLibraryScreenEvent(t, callbacks)()
			if screen.Order != library.BookOrderTitle || screen.Query != "wind" ||
				screen.Group == nil || screen.Group.Name != tc.group || screen.Group.Scope != tc.scope ||
				screen.Group.ParentOrder != library.BookOrderAuthor ||
				screen.Selection.Selected != 2 {
				t.Fatalf("title sort state order=%d query=%q selection=%d group=%+v",
					screen.Order, screen.Query, screen.Selection.Selected, screen.Group)
			}
			if entry, ok := screen.SelectedBook(); !ok || entry.ID != bookB.ID {
				t.Fatalf("sorted group selected book = %v (%t), want preserved %v", entry.ID, ok, bookB.ID)
			}
			wantLabels := expectedBookLabels(t, "wind", library.BookScopeAll, reordered)
			requireWorkflowLabels(t, screen.Results.BookLabels, wantLabels, "group sorted")

			screen.ApplySortOrder(library.BookOrderSeries, enqueue)
			source.expectGroupCall(t, "wind", tc.group, tc.scope, library.BookOrderSeries)
			source.reply(t, matchWorkflowReply{books: []library.Entry{bookA, bookC}})
			receiveLibraryScreenEvent(t, callbacks)()
			if screen.Order != library.BookOrderSeries || screen.Selection.Selected != 0 ||
				screen.Selection.Top != 0 || screen.Query != "wind" ||
				screen.Group == nil || screen.Group.Name != tc.group || screen.Group.Scope != tc.scope ||
				screen.Group.ParentOrder != library.BookOrderAuthor {
				t.Fatalf("missing selection sort state order=%d selection=%+v query=%q group=%+v",
					screen.Order, screen.Selection, screen.Query, screen.Group)
			}
			if entry, ok := screen.SelectedBook(); !ok || entry.ID != bookA.ID {
				t.Fatalf("missing selected book reset to %v (%t), want first row %v", entry.ID, ok, bookA.ID)
			}

			capped := make([]library.Entry, library.SearchResultLimit)
			for i := range capped {
				capped[i] = library.Entry{
					ID:       library.EntryID{Source: "stub", Key: fmt.Sprintf("cap-%03d.fb2", i)},
					Metadata: book.Metadata{Title: fmt.Sprintf("Wind Cap %03d", i)},
				}
			}
			screen.ApplySortOrder(library.BookOrderAuthor, enqueue)
			source.expectGroupCall(t, "wind", tc.group, tc.scope, library.BookOrderAuthor)
			source.reply(t, matchWorkflowReply{books: capped, total: library.SearchResultLimit + 20})
			receiveLibraryScreenEvent(t, callbacks)()
			if screen.Results.Total != library.SearchResultLimit+20 ||
				len(screen.Results.Books) != library.SearchResultLimit {
				t.Fatalf("capped group total=%d books=%d, want %d / %d",
					screen.Results.Total, len(screen.Results.Books), library.SearchResultLimit+20, library.SearchResultLimit)
			}
			title := LibraryResultsTitle(screen, 200)
			wantTitle := "[Books: " + tc.group + "] 520 · 500 shown"
			if !strings.Contains(title, wantTitle) {
				t.Errorf("capped group title = %q, want %q", title, wantTitle)
			}
		})
	}
}
