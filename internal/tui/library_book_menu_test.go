package tui

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"ader/internal/book"
	"ader/internal/history"
	"ader/internal/library"

	"github.com/jroimartin/gocui"
)

func openLibraryBookMenuHeadless(t *testing.T, r *reader) *libraryBookMenu {
	t.Helper()
	if err := r.openLibraryResult(nil); err != nil {
		t.Fatalf("openLibraryResult(nil): %v", err)
	}
	if r.libraryScreen == nil || r.libraryScreen.bookMenu == nil {
		t.Fatalf("openLibraryResult on selected book left screen=%+v, want open book menu", r.libraryScreen)
	}
	return r.libraryScreen.bookMenu
}

func ensureLibrarySearchViewForBookMenuTest(t *testing.T, g *gocui.Gui) {
	t.Helper()
	if g == nil {
		return
	}
	if _, err := g.View(librarySearchView); err == nil {
		return
	} else if err != gocui.ErrUnknownView {
		t.Fatalf("view %s: %v", librarySearchView, err)
	}
	if _, err := g.SetView(librarySearchView, 0, 0, 21, 4); err != nil && err != gocui.ErrUnknownView {
		t.Fatalf("create %s view: %v", librarySearchView, err)
	}
}

// activateLibraryBookFromMenu drives the new two-step book activation: Enter
// opens the action menu and selecting its initial Open book item activates the
// captured result.
func activateLibraryBookFromMenu(t *testing.T, r *reader, g *gocui.Gui) {
	t.Helper()
	menu := openLibraryBookMenuHeadless(t, r)
	if menu.selection != (openList{}) {
		t.Fatalf("book menu initial selection = %+v, want Open book at zero", menu.selection)
	}
	ensureLibrarySearchViewForBookMenuTest(t, g)
	if err := r.finishLibraryBookMenu(g, true); err != nil {
		t.Fatalf("select Open book from book menu: %v", err)
	}
}

func TestTC01_LibraryBookMenuDestinations(t *testing.T) {
	entry := library.Entry{
		ID: library.EntryID{Source: "stub", Key: "destinations.fb2"},
		Metadata: book.Metadata{
			Authors: []string{
				"  Lev   Tolstoy ",
				"lev tolstoy",
				"   ",
				"\t\n",
				"Лев  Толстой",
				"LEV\tTOLSTOY",
				"Ann Lee",
				"  Ann   Lee  ",
				"Лев Толстой",
				"Mary  Shelley",
			},
			Series: "  Lev   Tolstoy ",
		},
	}
	menu := newLibraryBookMenu(entry)
	if menu == nil {
		t.Fatal("newLibraryBookMenu returned nil")
	}
	if menu.entryID != entry.ID {
		t.Errorf("menu entry ID = %+v, want %+v", menu.entryID, entry.ID)
	}
	if menu.selection != (openList{}) {
		t.Errorf("menu initial selection = %+v, want zero for Open book", menu.selection)
	}
	want := []libraryBookDestination{
		{name: "Lev Tolstoy", scope: library.BookScopeAuthor},
		{name: "Лев Толстой", scope: library.BookScopeAuthor},
		{name: "Ann Lee", scope: library.BookScopeAuthor},
		{name: "Mary Shelley", scope: library.BookScopeAuthor},
		{name: "Lev Tolstoy", scope: library.BookScopeSeries},
	}
	if !slices.Equal(menu.destinations, want) {
		t.Fatalf("destinations = %+v, want %+v", menu.destinations, want)
	}

	for _, tc := range []struct {
		name     string
		metadata book.Metadata
		want     []libraryBookDestination
	}{
		{
			name:     "no metadata",
			metadata: book.Metadata{},
			want:     nil,
		},
		{
			name: "blank fields",
			metadata: book.Metadata{
				Authors: []string{"", "   ", "\t\n", "  \u00a0 "},
				Series:  " \t ",
			},
			want: nil,
		},
		{
			name: "series only normalized",
			metadata: book.Metadata{
				Authors: []string{"   ", ""},
				Series:  "  Cycle\tOne   Name ",
			},
			want: []libraryBookDestination{{name: "Cycle One Name", scope: library.BookScopeSeries}},
		},
		{
			name: "author and identical series kept separately",
			metadata: book.Metadata{
				Authors: []string{"  Same   Name ", "same name"},
				Series:  " same  name ",
			},
			want: []libraryBookDestination{
				{name: "Same Name", scope: library.BookScopeAuthor},
				{name: "same name", scope: library.BookScopeSeries},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := library.Entry{
				ID:       library.EntryID{Source: "stub", Key: tc.name + ".fb2"},
				Metadata: tc.metadata,
			}
			got := newLibraryBookMenu(item)
			if got == nil {
				t.Fatal("newLibraryBookMenu returned nil")
			}
			if got.entryID != item.ID {
				t.Errorf("entry ID = %+v, want %+v", got.entryID, item.ID)
			}
			if len(got.destinations) != len(tc.want) || !slices.Equal(got.destinations, tc.want) {
				t.Fatalf("destinations = %+v, want %+v", got.destinations, tc.want)
			}
			if len(tc.want) == 0 && got.selection != (openList{}) {
				t.Errorf("open-only selection = %+v, want zero so Open book is the sole item", got.selection)
			}
		})
	}
}

func TestTC02_LibraryBookMenuEligibilityAndDismissal(t *testing.T) {
	entries := []library.Entry{
		{
			ID:       library.EntryID{Source: "stub", Key: "first.fb2"},
			Metadata: book.Metadata{Title: "First", Authors: []string{"Alpha"}, Series: "Alpha Series"},
		},
		{
			ID:       library.EntryID{Source: "stub", Key: "second.fb2"},
			Metadata: book.Metadata{Title: "Second", Authors: []string{"Beta"}, Series: "Beta Series"},
		},
	}

	t.Run("enter then esc preserves originating state", func(t *testing.T) {
		for _, tc := range []struct {
			name           string
			mode           librarySearchMode
			query          string
			resultsFocused bool
			selected       int
			group          bool
		}{
			{name: "all", mode: librarySearchAll, query: "all query", resultsFocused: true, selected: 1},
			{name: "title", mode: librarySearchTitles, query: "title query", resultsFocused: false, selected: 0},
			{name: "group", mode: librarySearchAll, query: "group filter", resultsFocused: true, selected: 1, group: true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				log := &libraryScreenCallLog{}
				source := libraryScreenTestSource(log, nil, nil, nil)
				openErr := errors.New("book open error")
				results := librarySearchResult{
					books:  entries,
					total:  len(entries),
					status: library.IndexStatus{BookCount: 8, SkippedINPXRows: 1},
				}
				var outer *libraryGroupView
				var group *libraryGroupView
				if tc.group {
					outer = &libraryGroupView{name: "Outer Group", scope: library.BookScopeAuthor}
					group = &libraryGroupView{
						name:          "Existing Group",
						scope:         library.BookScopeSeries,
						parentGroup:   outer,
						parentOpenErr: errors.New("outer open error"),
						parentMode:    librarySearchAuthors,
						parentQuery:   "outer query",
						parentResults: librarySearchResult{names: []string{"Outer"}},
					}
				}
				selection := openList{selected: tc.selected, top: 1}
				screen := &libraryScreen{
					source:         source,
					mode:           tc.mode,
					query:          tc.query,
					results:        results,
					selection:      selection,
					order:          library.BookOrderSeries,
					openErr:        openErr,
					resultsFocused: tc.resultsFocused,
					group:          group,
				}
				r := reader{libraryScreen: screen}
				if err := r.openLibraryResult(nil); err != nil {
					t.Fatalf("openLibraryResult(nil): %v", err)
				}
				if screen.bookMenu == nil {
					t.Fatal("Enter on selected book did not open the book menu")
				}
				menu := screen.bookMenu
				selected := entries[tc.selected]
				if menu.entryID != selected.ID {
					t.Errorf("menu entry ID = %+v, want selected result %+v", menu.entryID, selected.ID)
				}
				wantDestinations := []libraryBookDestination{
					{name: selected.Metadata.Authors[0], scope: library.BookScopeAuthor},
					{name: selected.Metadata.Series, scope: library.BookScopeSeries},
				}
				if !slices.Equal(menu.destinations, wantDestinations) {
					t.Errorf("menu destinations = %+v, want selected result destinations %+v", menu.destinations, wantDestinations)
				}
				if menu.selection != (openList{}) {
					t.Errorf("menu initial selection = %+v, want Open book at zero", menu.selection)
				}
				if got := log.list(); len(got) != 0 {
					t.Fatalf("opening menu called source: %q", got)
				}
				checkPreserved := func(label string) {
					t.Helper()
					if screen.mode != tc.mode || screen.query != tc.query ||
						!reflect.DeepEqual(screen.results, results) ||
						(len(results.books) > 0 && &screen.results.books[0] != &entries[0]) ||
						screen.selection != selection || screen.order != library.BookOrderSeries ||
						!errors.Is(screen.openErr, openErr) || screen.resultsFocused != tc.resultsFocused ||
						screen.group != group || screen.pending || screen.timer != nil || screen.cancel != nil {
						t.Fatalf("%s changed originating state: mode=%v query=%q results=%+v selection=%+v order=%d openErr=%v focused=%t group=%+v pending=%t timer=%v cancel=%v",
							label, screen.mode, screen.query, screen.results, screen.selection,
							screen.order, screen.openErr, screen.resultsFocused, screen.group,
							screen.pending, screen.timer, screen.cancel)
					}
					if group != nil && (group.parentGroup != outer || group.parentOpenErr == nil ||
						group.parentMode != librarySearchAuthors || group.parentQuery != "outer query") {
						t.Fatalf("%s changed existing group: %+v", label, group)
					}
					if got := log.list(); len(got) != 0 {
						t.Fatalf("%s called source: %q", label, got)
					}
				}
				checkPreserved("opening menu")

				g := newLibraryScreenGUI(t)
				ensureLibrarySearchViewForBookMenuTest(t, g)
				for _, view := range []struct {
					name           string
					x0, y0, x1, y1 int
				}{
					{libraryBookMenuView, 2, 2, 12, 7},
					{libraryBookMenuView + "-frame", 1, 1, 13, 8},
				} {
					if _, err := g.SetView(view.name, view.x0, view.y0, view.x1, view.y1); err != nil && err != gocui.ErrUnknownView {
						t.Fatalf("create %s: %v", view.name, err)
					}
				}
				if _, err := g.SetCurrentView(libraryBookMenuView); err != nil {
					t.Fatal(err)
				}
				g.Cursor = false

				if err := r.escapeLibraryScreen(g); err != nil {
					t.Fatalf("escapeLibraryScreen(g): %v", err)
				}
				if screen.bookMenu != nil {
					t.Fatalf("Esc left book menu open: %+v", screen.bookMenu)
				}
				if r.libraryScreen != screen {
					t.Fatal("Esc from book menu closed the library screen")
				}
				checkPreserved("Esc dismissal")
				for _, name := range []string{libraryBookMenuView, libraryBookMenuView + "-frame"} {
					if _, err := g.View(name); err != gocui.ErrUnknownView {
						t.Errorf("Esc left view %q: %v", name, err)
					}
				}
				if current := g.CurrentView(); current == nil || current.Name() != librarySearchView {
					t.Fatalf("Esc focus = %v, want %s", current, librarySearchView)
				}
				if g.Cursor != !tc.resultsFocused {
					t.Errorf("Esc cursor = %t, want %t for logical results focus %t",
						g.Cursor, !tc.resultsFocused, tc.resultsFocused)
				}
			})
		}
	})

	t.Run("nil gui headless open and dismiss", func(t *testing.T) {
		log := &libraryScreenCallLog{}
		source := libraryScreenTestSource(log, nil, nil, nil)
		results := librarySearchResult{books: entries, total: len(entries)}
		screen := &libraryScreen{
			source:    source,
			mode:      librarySearchAll,
			query:     "headless",
			results:   results,
			selection: openList{selected: 1},
			order:     library.BookOrderTitle,
		}
		r := reader{libraryScreen: screen}
		if err := r.openLibraryResult(nil); err != nil {
			t.Fatal(err)
		}
		if screen.bookMenu == nil || screen.bookMenu.entryID != entries[1].ID {
			t.Fatalf("headless Enter left menu=%+v, want menu for %v", screen.bookMenu, entries[1].ID)
		}
		if err := r.escapeLibraryScreen(nil); err != nil {
			t.Fatal(err)
		}
		if screen.bookMenu != nil || r.libraryScreen != screen || screen.query != "headless" ||
			screen.selection != (openList{selected: 1}) || !reflect.DeepEqual(screen.results, results) ||
			screen.order != library.BookOrderTitle {
			t.Fatalf("headless dismissal changed state: menu=%+v screen=%+v", screen.bookMenu, screen)
		}
		if got := log.list(); len(got) != 0 {
			t.Fatalf("headless open/dismiss called source: %q", got)
		}
	})

	t.Run("ineligible states do not open menu", func(t *testing.T) {
		type setupResult struct {
			cleanup func()
			check   func(t *testing.T, screen *libraryScreen, log *libraryScreenCallLog)
		}
		newScreen := func() (*libraryScreen, *libraryScreenCallLog) {
			log := &libraryScreenCallLog{}
			source := libraryScreenTestSource(log, nil, nil, nil)
			screen := &libraryScreen{
				source:    source,
				mode:      librarySearchAll,
				query:     "query",
				results:   librarySearchResult{books: entries, total: len(entries)},
				selection: openList{selected: 0},
				order:     libraryDefaultOrder,
			}
			return screen, log
		}
		cases := []struct {
			name  string
			setup func(t *testing.T, screen *libraryScreen, log *libraryScreenCallLog) setupResult
		}{
			{
				name: "pending",
				setup: func(t *testing.T, screen *libraryScreen, log *libraryScreenCallLog) setupResult {
					ctx, cancel := context.WithCancel(context.Background())
					timer := time.AfterFunc(time.Hour, func() {})
					screen.pending = true
					screen.timer = timer
					screen.cancel = cancel
					return setupResult{
						cleanup: func() { cancel(); timer.Stop() },
						check: func(t *testing.T, screen *libraryScreen, log *libraryScreenCallLog) {
							if screen.bookMenu != nil || !screen.pending || screen.timer != timer ||
								screen.cancel == nil || ctx.Err() != nil {
								t.Fatalf("pending state changed: menu=%+v pending=%t timer=%v cancel=%v ctx=%v",
									screen.bookMenu, screen.pending, screen.timer, screen.cancel, ctx.Err())
							}
						},
					}
				},
			},
			{
				name: "indexing",
				setup: func(t *testing.T, screen *libraryScreen, log *libraryScreenCallLog) setupResult {
					loading := &libraryLoading{cancel: func() {}}
					screen.loading = loading
					return setupResult{
						cleanup: func() { screen.loading = nil },
						check: func(t *testing.T, screen *libraryScreen, log *libraryScreenCallLog) {
							if screen.bookMenu != nil || screen.loading != loading {
								t.Fatalf("indexing state changed: menu=%+v loading=%+v", screen.bookMenu, screen.loading)
							}
						},
					}
				},
			},
			{
				name: "index error",
				setup: func(t *testing.T, screen *libraryScreen, log *libraryScreenCallLog) setupResult {
					indexErr := errors.New("index failed")
					screen.indexErr = indexErr
					return setupResult{
						check: func(t *testing.T, screen *libraryScreen, log *libraryScreenCallLog) {
							if screen.bookMenu != nil || !errors.Is(screen.indexErr, indexErr) {
								t.Fatalf("index error state changed: menu=%+v indexErr=%v", screen.bookMenu, screen.indexErr)
							}
						},
					}
				},
			},
			{
				name: "search error",
				setup: func(t *testing.T, screen *libraryScreen, log *libraryScreenCallLog) setupResult {
					searchErr := errors.New("search failed")
					screen.results.err = searchErr
					return setupResult{
						check: func(t *testing.T, screen *libraryScreen, log *libraryScreenCallLog) {
							if screen.bookMenu != nil || !errors.Is(screen.results.err, searchErr) {
								t.Fatalf("search error state changed: menu=%+v err=%v", screen.bookMenu, screen.results.err)
							}
						},
					}
				},
			},
			{
				name: "missing selection",
				setup: func(t *testing.T, screen *libraryScreen, log *libraryScreenCallLog) setupResult {
					screen.selection = openList{selected: len(entries), top: 1}
					return setupResult{
						check: func(t *testing.T, screen *libraryScreen, log *libraryScreenCallLog) {
							if screen.bookMenu != nil || screen.selection != (openList{selected: len(entries), top: 1}) {
								t.Fatalf("missing selection changed: menu=%+v selection=%+v", screen.bookMenu, screen.selection)
							}
						},
					}
				},
			},
			{
				name: "empty results",
				setup: func(t *testing.T, screen *libraryScreen, log *libraryScreenCallLog) setupResult {
					screen.results = librarySearchResult{}
					screen.selection = openList{}
					return setupResult{
						check: func(t *testing.T, screen *libraryScreen, log *libraryScreenCallLog) {
							if screen.bookMenu != nil {
								t.Fatalf("empty results opened menu %+v", screen.bookMenu)
							}
						},
					}
				},
			},
			{
				name: "sort menu open",
				setup: func(t *testing.T, screen *libraryScreen, log *libraryScreenCallLog) setupResult {
					menu := &librarySortMenu{selected: library.BookOrderTitle}
					screen.sortMenu = menu
					return setupResult{
						check: func(t *testing.T, screen *libraryScreen, log *libraryScreenCallLog) {
							if screen.bookMenu != nil || screen.sortMenu != menu {
								t.Fatalf("sort menu state changed: bookMenu=%+v sortMenu=%+v",
									screen.bookMenu, screen.sortMenu)
							}
						},
					}
				},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				screen, log := newScreen()
				result := tc.setup(t, screen, log)
				if result.cleanup != nil {
					defer result.cleanup()
				}
				r := reader{libraryScreen: screen}
				if err := r.openLibraryResult(nil); err != nil {
					t.Fatalf("openLibraryResult(nil): %v", err)
				}
				result.check(t, screen, log)
				if got := log.list(); len(got) != 0 {
					t.Fatalf("ineligible state called source: %q", got)
				}
			})
		}

		t.Run("no screen", func(t *testing.T) {
			r := reader{}
			if err := r.openLibraryResult(nil); err != nil {
				t.Fatal(err)
			}
			g := &gocui.Gui{}
			if err := r.openLibraryResult(g); err != nil {
				t.Fatalf("openLibraryResult with no screen: %v", err)
			}
			if len(g.Views()) != 0 {
				t.Fatalf("no-screen activation created views: %v", g.Views())
			}
		})

		t.Run("no source", func(t *testing.T) {
			screen, log := newScreen()
			screen.source = nil
			r := reader{libraryScreen: screen}
			if err := r.openLibraryResult(nil); err != nil {
				t.Fatal(err)
			}
			if screen.bookMenu != nil {
				t.Fatalf("no-source screen opened menu %+v", screen.bookMenu)
			}
			if got := log.list(); len(got) != 0 {
				t.Fatalf("no-source screen called source: %q", got)
			}
		})

		t.Run("menu already open", func(t *testing.T) {
			screen, log := newScreen()
			r := reader{libraryScreen: screen}
			if err := r.openLibraryResult(nil); err != nil {
				t.Fatal(err)
			}
			if screen.bookMenu == nil {
				t.Fatal("initial Enter did not open menu")
			}
			menu := screen.bookMenu
			menu.selection = openList{selected: 1, top: 0}
			if err := r.openLibraryResult(&gocui.Gui{}); err != nil {
				t.Fatalf("second openLibraryResult while menu open: %v", err)
			}
			if screen.bookMenu != menu || screen.bookMenu.selection != (openList{selected: 1}) ||
				len(log.list()) != 0 {
				t.Fatalf("second Enter changed open menu: menu=%+v selection=%+v calls=%q",
					screen.bookMenu, screen.bookMenu.selection, log.list())
			}
		})

		t.Run("escape dismisses menu before group and screen", func(t *testing.T) {
			log := &libraryScreenCallLog{}
			source := libraryScreenTestSource(log, nil, nil, nil)
			parentNames := []string{"Stored Name"}
			parentResults := librarySearchResult{names: parentNames, total: len(parentNames)}
			group := &libraryGroupView{
				name:                 "Book Group",
				scope:                library.BookScopeAuthor,
				parentMode:           librarySearchAuthors,
				parentQuery:          "stored query",
				parentResults:        parentResults,
				parentSelection:      openList{selected: 0, top: 0},
				parentOrder:          library.BookOrderSeries,
				parentResultsFocused: true,
				parentOpenErr:        nil,
			}
			results := librarySearchResult{books: entries, total: len(entries)}
			screen := &libraryScreen{
				source:         source,
				mode:           librarySearchAll,
				query:          "group filter",
				results:        results,
				selection:      openList{selected: 1, top: 0},
				order:          library.BookOrderTitle,
				openErr:        errors.New("book error"),
				resultsFocused: true,
				group:          group,
			}
			r := reader{libraryScreen: screen}
			if err := r.openLibraryResult(nil); err != nil {
				t.Fatal(err)
			}
			if screen.bookMenu == nil {
				t.Fatal("Enter did not open menu in group")
			}
			if err := r.escapeLibraryScreen(nil); err != nil {
				t.Fatal(err)
			}
			if screen.bookMenu != nil || screen.group != group || r.libraryScreen != screen ||
				screen.mode != librarySearchAll || screen.query != "group filter" ||
				!reflect.DeepEqual(screen.results.books, entries) || screen.selection != (openList{selected: 1}) ||
				screen.order != library.BookOrderTitle || screen.openErr == nil || !screen.resultsFocused {
				t.Fatalf("first Esc did not dismiss only menu: menu=%+v group=%+v screen=%+v",
					screen.bookMenu, screen.group, screen)
			}
			if err := r.escapeLibraryScreen(nil); err != nil {
				t.Fatal(err)
			}
			if screen.group != nil || r.libraryScreen != screen ||
				screen.mode != librarySearchAuthors || screen.query != "stored query" ||
				!slices.Equal(screen.results.names, parentNames) || len(screen.results.books) != 0 ||
				screen.selection != (openList{selected: 0, top: 0}) ||
				screen.order != library.BookOrderSeries || screen.openErr != nil || !screen.resultsFocused {
				t.Fatalf("second Esc did not restore stored parent: screen=%+v", screen)
			}
			if err := r.escapeLibraryScreen(nil); err != nil {
				t.Fatal(err)
			}
			if r.libraryScreen != nil {
				t.Fatalf("third Esc left screen active: %+v", r.libraryScreen)
			}
			if got := log.list(); len(got) != 0 {
				t.Fatalf("Esc unwinding called source: %q", got)
			}
		})
	})
}

func TestTC03_LibraryBookMenuOpenAndRetry(t *testing.T) {
	isolateLibraryScreenHistory(t)
	log := &libraryScreenCallLog{}
	openErr := errors.New("first open failed")
	openedPath := filepath.Join(t.TempDir(), "retry.fb2")
	openedMember := "retry-member.fb2"
	openedBook := &book.Book{
		Title:   "Retry Book",
		Authors: []string{"Retry Author"},
		Contents: []book.Block{{
			Kind:    book.Paragraph,
			Inlines: []book.Inline{{Kind: book.Text, Text: "Retry content"}},
		}},
	}
	entries := []library.Entry{
		{
			ID:       library.EntryID{Source: "stub", Key: "other.fb2"},
			Metadata: book.Metadata{Title: "Other", Authors: []string{"Other Author"}, Series: "Other Series"},
		},
		{
			ID:       library.EntryID{Source: "stub", Key: "chosen.fb2"},
			Metadata: book.Metadata{Title: "Chosen", Authors: []string{"Chosen Author"}, Series: "Chosen Series"},
		},
	}
	var openIDs []library.EntryID
	attempt := 0
	source := libraryScreenTestSource(log, nil, nil,
		func(_ context.Context, id library.EntryID) (*book.Book, book.Location, error) {
			openIDs = append(openIDs, id)
			attempt++
			if attempt == 1 {
				return nil, book.Location{}, openErr
			}
			return openedBook, book.Location{Path: openedPath, Member: openedMember}, nil
		},
	)
	results := librarySearchResult{books: entries, total: len(entries)}
	screen := &libraryScreen{
		source:    source,
		mode:      librarySearchAll,
		query:     "retry",
		results:   results,
		selection: openList{selected: 1, top: 0},
		order:     library.BookOrderTitle,
	}
	previousPath := filepath.Join(t.TempDir(), "previous.fb2")
	libraries := []library.RegistryEntry{{Name: "Lib", Path: "/library"}}
	r := reader{
		bookPath:  previousPath,
		bookLabel: "Previous Book",
		loaded:    true,
		opener: bookDialog{
			active:        true,
			tab:           librariesTab,
			tabs:          []bookTab{filesTab, librariesTab},
			libraries:     libraries,
			librariesList: openList{selected: 0, top: 0},
		},
		libraryScreen: screen,
	}

	menu := openLibraryBookMenuHeadless(t, &r)
	chosen := entries[1]
	if menu.entryID != chosen.ID {
		t.Fatalf("menu entry ID = %+v, want captured %+v", menu.entryID, chosen.ID)
	}
	if menu.selection != (openList{}) {
		t.Fatalf("initial menu selection = %+v, want Open book", menu.selection)
	}
	if len(openIDs) != 0 || len(log.list()) != 0 {
		t.Fatalf("opening menu called source: ids=%+v calls=%q", openIDs, log.list())
	}
	if r.libraryScreen != screen || !r.opener.active || r.bookPath != previousPath || !r.loaded {
		t.Fatalf("opening menu changed reader: screen=%+v opener=%+v path=%q loaded=%t",
			r.libraryScreen, r.opener, r.bookPath, r.loaded)
	}

	g := newLibraryScreenGUI(t)
	ensureLibrarySearchViewForBookMenuTest(t, g)
	if _, err := g.SetCurrentView(openView); err != nil {
		t.Fatal(err)
	}
	if err := r.finishLibraryBookMenu(g, true); err != nil {
		t.Fatalf("select Open book (failing open): %v", err)
	}
	if screen.bookMenu != nil {
		t.Fatalf("failed open left book menu open: %+v", screen.bookMenu)
	}
	if !errors.Is(screen.openErr, openErr) {
		t.Fatalf("failed open error = %v, want %v", screen.openErr, openErr)
	}
	if len(openIDs) != 1 || openIDs[0] != chosen.ID {
		t.Fatalf("OpenWithLocation IDs after failure = %+v, want only %+v", openIDs, chosen.ID)
	}
	if got, want := log.list(), []string{"open:stub:chosen.fb2"}; !slices.Equal(got, want) {
		t.Fatalf("source calls after failed open = %q, want %q", got, want)
	}
	if r.libraryScreen != screen || r.loaded != true || r.bookPath != previousPath ||
		r.bookLabel != "Previous Book" || r.session != nil || !r.opener.active ||
		r.opener.tab != librariesTab || !slices.Equal(r.opener.libraries, libraries) {
		t.Fatalf("failed open changed reader: screen=%+v loaded=%t path=%q label=%q session=%v opener=%+v",
			r.libraryScreen, r.loaded, r.bookPath, r.bookLabel, r.session, r.opener)
	}
	if screen.query != "retry" || !reflect.DeepEqual(screen.results, results) ||
		screen.selection != (openList{selected: 1, top: 0}) || screen.order != library.BookOrderTitle {
		t.Fatalf("failed open changed result state: query=%q results=%+v selection=%+v order=%d",
			screen.query, screen.results, screen.selection, screen.order)
	}
	if entry, ok := screen.selectedBook(); !ok || entry.ID != chosen.ID {
		t.Fatalf("selected book after failed open = %v (%t), want %v", entry.ID, ok, chosen.ID)
	}
	for _, name := range []string{libraryBookMenuView, libraryBookMenuView + "-frame"} {
		if _, err := g.View(name); err != gocui.ErrUnknownView {
			t.Errorf("failed open left view %q: %v", name, err)
		}
	}
	if current := g.CurrentView(); current == nil || current.Name() != librarySearchView {
		t.Fatalf("failed open focus = %v, want %s", current, librarySearchView)
	}

	menu = openLibraryBookMenuHeadless(t, &r)
	if menu.entryID != chosen.ID || menu.selection != (openList{}) {
		t.Fatalf("retry menu entry=%+v selection=%+v, want captured %+v with Open book selected",
			menu.entryID, menu.selection, chosen.ID)
	}
	if len(openIDs) != 1 || len(log.list()) != 1 {
		t.Fatalf("reopening menu for retry called source: ids=%+v calls=%q", openIDs, log.list())
	}
	// Changing the headless selection after capture must not retarget activation.
	screen.selection = openList{selected: 0, top: 0}
	if entry, ok := screen.selectedBook(); !ok || entry.ID != entries[0].ID {
		t.Fatalf("changed selection = %v (%t), want %v", entry.ID, ok, entries[0].ID)
	}
	if err := r.finishLibraryBookMenu(g, true); err != nil {
		t.Fatalf("select Open book (retry): %v", err)
	}
	if len(openIDs) != 2 || openIDs[0] != chosen.ID || openIDs[1] != chosen.ID {
		t.Fatalf("OpenWithLocation IDs after retry = %+v, want captured %+v twice", openIDs, chosen.ID)
	}
	if got, want := log.list(), []string{"open:stub:chosen.fb2", "open:stub:chosen.fb2"}; !slices.Equal(got, want) {
		t.Fatalf("source calls after retry = %q, want %q", got, want)
	}
	if r.libraryScreen != nil || screen.bookMenu != nil || r.opener.active {
		t.Fatalf("successful retry left library screen=%+v menu=%+v dialog=%+v",
			r.libraryScreen, screen.bookMenu, r.opener)
	}
	if r.session != nil {
		defer r.session.Close()
	}
	absPath, err := filepath.Abs(openedPath)
	if err != nil {
		t.Fatal(err)
	}
	if !r.loaded || r.bookPath != absPath || !strings.Contains(r.bookLabel, "Retry Book") ||
		r.session == nil || len(r.sourceLines) == 0 {
		t.Fatalf("successful retry left loaded=%t path=%q label=%q session=%v lines=%d",
			r.loaded, r.bookPath, r.bookLabel, r.session, len(r.sourceLines))
	}
	if current := g.CurrentView(); current == nil || current.Name() != "status" || g.Cursor {
		t.Fatalf("successful retry focus=%v cursor=%t, want status with hidden cursor", current, g.Cursor)
	}
	for _, name := range []string{
		librarySearchView, librarySearchView + "-frame",
		libraryResultsView, libraryResultsView + "-frame",
		librarySortView, librarySortView + "-frame",
		libraryBookMenuView, libraryBookMenuView + "-frame",
		openView, openView + "-frame",
	} {
		if _, err := g.View(name); err != gocui.ErrUnknownView {
			t.Errorf("successful retry left view %q: %v", name, err)
		}
	}
	startup, err := history.ReadStartup(nil)
	if err != nil {
		t.Fatal(err)
	}
	if startup.BookPath != absPath || startup.BookMember != openedMember {
		t.Fatalf("recorded location = path %q member %q, want %q member %q",
			startup.BookPath, startup.BookMember, absPath, openedMember)
	}
	recents, err := history.Recents()
	if err != nil {
		t.Fatal(err)
	}
	if len(recents) != 1 || recents[0].Path != absPath || recents[0].Member != openedMember ||
		recents[0].Title != "Retry Book" || recents[0].Author != "Retry Author" {
		t.Fatalf("recents = %+v, want loaded location %q member %q", recents, absPath, openedMember)
	}
}

func TestTC04_LibraryBookMenuNestedGroupReturn(t *testing.T) {
	for _, tc := range []struct {
		name       string
		scope      library.BookScope
		destName   string
		destIndex  int
		parentMode librarySearchMode
	}{
		{
			name:       "coauthor destination",
			scope:      library.BookScopeAuthor,
			destName:   "Coauthor Two",
			destIndex:  2,
			parentMode: librarySearchAuthors,
		},
		{
			name:       "series destination",
			scope:      library.BookScopeSeries,
			destName:   "Series One",
			destIndex:  3,
			parentMode: librarySearchSeries,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const (
				parentQuery  = "originating names"
				filteredText = "filtered"
			)
			nameResults := []string{"Original One", "Original Two"}
			parentResults := librarySearchResult{
				names:  nameResults,
				total:  len(nameResults),
				status: library.IndexStatus{BookCount: 5},
			}
			parentSelection := openList{selected: 1, top: 0}
			groupParentOrder := library.BookOrderAuthor
			groupParentFocused := true

			filteredBooks := []library.Entry{
				{
					ID:       library.EntryID{Source: "stub", Key: "filtered-0.fb2"},
					Metadata: book.Metadata{Title: "Filtered Zero", Authors: []string{"Other Author"}, Series: "Other Series"},
				},
				{
					ID: library.EntryID{Source: "stub", Key: "filtered-1.fb2"},
					Metadata: book.Metadata{
						Title:   "Filtered One",
						Authors: []string{"Coauthor One", "Coauthor Two"},
						Series:  "Series One",
					},
				},
				{
					ID:       library.EntryID{Source: "stub", Key: "filtered-2.fb2"},
					Metadata: book.Metadata{Title: "Filtered Two"},
				},
			}
			filteredResult := librarySearchResult{
				books:  filteredBooks,
				total:  40,
				status: library.IndexStatus{BookCount: 9, SkippedINPXRows: 1},
			}
			bookOpenErr := errors.New("group book open failed")
			existingGroup := &libraryGroupView{
				name:                 "Existing Group",
				scope:                library.BookScopeAuthor,
				parentGroup:          nil,
				parentOpenErr:        nil,
				parentMode:           tc.parentMode,
				parentQuery:          parentQuery,
				parentResults:        parentResults,
				parentSelection:      parentSelection,
				parentOrder:          groupParentOrder,
				parentResultsFocused: groupParentFocused,
			}
			workflow, baseStub := newMatchWorkflowSource()
			stub := baseStub
			openCalls := 0
			stub.open = func(context.Context, library.EntryID) (*book.Book, book.Location, error) {
				openCalls++
				return nil, book.Location{}, errors.New("unexpected OpenWithLocation")
			}
			screen := &libraryScreen{
				source:         stub,
				mode:           librarySearchAll,
				query:          filteredText,
				results:        filteredResult,
				selection:      openList{selected: 1, top: 1},
				order:          library.BookOrderTitle,
				openErr:        bookOpenErr,
				resultsFocused: true,
				group:          existingGroup,
			}
			r := reader{libraryScreen: screen}
			menu := openLibraryBookMenuHeadless(t, &r)
			if len(menu.destinations) != 3 {
				t.Fatalf("destinations = %+v, want three destinations", menu.destinations)
			}
			if menu.selection != (openList{}) || menu.entryID != filteredBooks[1].ID {
				t.Fatalf("menu entry=%+v selection=%+v, want %v with Open book selected",
					menu.entryID, menu.selection, filteredBooks[1].ID)
			}
			if menu.destinations[tc.destIndex-1] != (libraryBookDestination{name: tc.destName, scope: tc.scope}) {
				t.Fatalf("destination %d = %+v, want %q scope %d",
					tc.destIndex, menu.destinations[tc.destIndex-1], tc.destName, tc.scope)
			}
			menu.selection = openList{selected: tc.destIndex, top: 0}
			if err := r.finishLibraryBookMenu(nil, true); err != nil {
				t.Fatalf("activate destination: %v", err)
			}
			if screen.bookMenu != nil {
				t.Fatalf("destination activation left menu open: %+v", screen.bookMenu)
			}
			if openCalls != 0 {
				t.Fatalf("destination activation called OpenWithLocation %d times", openCalls)
			}
			call := workflow.expectCall(t, "books", tc.destName, tc.scope, library.BookOrderTitle)
			if screen.group == nil || screen.group == existingGroup ||
				screen.group.name != tc.destName || screen.group.scope != tc.scope {
				t.Fatalf("destination group = %+v, want new %q scope %d", screen.group, tc.destName, tc.scope)
			}
			newGroup := screen.group
			if newGroup.parentGroup != existingGroup {
				t.Errorf("nested group parentGroup = %+v, want existing %+v", newGroup.parentGroup, existingGroup)
			}
			if !errors.Is(newGroup.parentOpenErr, bookOpenErr) {
				t.Errorf("nested group parentOpenErr = %v, want %v", newGroup.parentOpenErr, bookOpenErr)
			}
			if newGroup.parentMode != librarySearchAll || newGroup.parentQuery != filteredText ||
				newGroup.parentSelection != (openList{selected: 1, top: 1}) ||
				newGroup.parentOrder != library.BookOrderTitle || !newGroup.parentResultsFocused ||
				newGroup.parentResults.total != filteredResult.total ||
				newGroup.parentResults.status != filteredResult.status ||
				len(newGroup.parentResults.books) != len(filteredBooks) ||
				&newGroup.parentResults.books[0] != &filteredBooks[0] {
				t.Fatalf("nested group saved parent = %+v, want filtered group state without copying results", newGroup)
			}
			if screen.mode != librarySearchAll || screen.query != "" || screen.openErr != nil ||
				screen.resultsFocused || !screen.pending || screen.timer != nil || screen.cancel == nil ||
				len(screen.results.books) != 0 || len(screen.results.names) != 0 ||
				screen.results.err != nil || screen.selection != (openList{}) ||
				screen.order != library.BookOrderTitle {
				t.Fatalf("new group active state mode=%v query=%q openErr=%v focused=%t pending=%t timer=%v cancel=%v results=%+v selection=%+v order=%d",
					screen.mode, screen.query, screen.openErr, screen.resultsFocused, screen.pending,
					screen.timer, screen.cancel, screen.results, screen.selection, screen.order)
			}

			if err := r.escapeLibraryScreen(nil); err != nil {
				t.Fatalf("Esc while destination pending: %v", err)
			}
			if !errors.Is(call.ctx.Err(), context.Canceled) {
				t.Fatalf("pending lookup context err = %v, want context.Canceled", call.ctx.Err())
			}
			if screen.group != existingGroup || screen.pending || screen.timer != nil || screen.cancel != nil ||
				screen.mode != librarySearchAll || screen.query != filteredText ||
				screen.selection != (openList{selected: 1, top: 1}) ||
				screen.order != library.BookOrderTitle || !screen.resultsFocused ||
				!errors.Is(screen.openErr, bookOpenErr) ||
				screen.results.total != filteredResult.total ||
				screen.results.status != filteredResult.status ||
				len(screen.results.books) != len(filteredBooks) ||
				&screen.results.books[0] != &filteredBooks[0] {
				t.Fatalf("Esc did not restore prior group: group=%+v pending=%t timer=%v cancel=%v mode=%v query=%q selection=%+v order=%d focused=%t openErr=%v results=%+v",
					screen.group, screen.pending, screen.timer, screen.cancel, screen.mode,
					screen.query, screen.selection, screen.order, screen.resultsFocused,
					screen.openErr, screen.results)
			}
			if r.libraryScreen != screen {
				t.Fatal("Esc from pending destination closed the library screen")
			}
			select {
			case next := <-workflow.calls:
				t.Fatalf("Esc made an unexpected source call: %+v", next)
			default:
			}

			if err := r.escapeLibraryScreen(nil); err != nil {
				t.Fatalf("Esc from restored group: %v", err)
			}
			if screen.group != nil || screen.pending || screen.timer != nil || screen.cancel != nil ||
				screen.mode != tc.parentMode || screen.query != parentQuery ||
				screen.selection != parentSelection || screen.order != groupParentOrder ||
				!screen.resultsFocused || screen.openErr != nil ||
				screen.results.total != parentResults.total ||
				screen.results.status != parentResults.status ||
				len(screen.results.names) != len(nameResults) ||
				&screen.results.names[0] != &nameResults[0] || len(screen.results.books) != 0 {
				t.Fatalf("second Esc did not restore originating name list: group=%+v mode=%v query=%q selection=%+v order=%d focused=%t openErr=%v results=%+v",
					screen.group, screen.mode, screen.query, screen.selection, screen.order,
					screen.resultsFocused, screen.openErr, screen.results)
			}
			if r.libraryScreen != screen {
				t.Fatal("second Esc closed the library screen")
			}
			select {
			case next := <-workflow.calls:
				t.Fatalf("second Esc made an unexpected source call: %+v", next)
			default:
			}
		})
	}
}

func TestTC05_LibraryBookMenuRejectsStaleGroupCompletion(t *testing.T) {
	parentEntry := library.Entry{
		ID: library.EntryID{Source: "stub", Key: "parent-book.fb2"},
		Metadata: book.Metadata{
			Title:   "Parent Book",
			Authors: []string{"First Destination", "Second Destination"},
			Series:  "Third Destination",
		},
	}
	parentBooks := []library.Entry{parentEntry}
	parentResults := librarySearchResult{books: parentBooks, total: len(parentBooks)}
	parentSelection := openList{selected: 0, top: 0}
	parentOpenErr := errors.New("parent open failed")
	firstBooks := []library.Entry{
		{ID: library.EntryID{Source: "stub", Key: "first-0.fb2"}, Metadata: book.Metadata{Title: "First Group Book"}},
		{ID: library.EntryID{Source: "stub", Key: "first-1.fb2"}, Metadata: book.Metadata{Title: "First Group Book 2"}},
	}
	secondBooks := []library.Entry{
		{ID: library.EntryID{Source: "stub", Key: "second-0.fb2"}, Metadata: book.Metadata{Title: "Second Group Book"}},
		{ID: library.EntryID{Source: "stub", Key: "second-1.fb2"}, Metadata: book.Metadata{Title: "Second Group Book 2"}},
	}
	thirdBooks := []library.Entry{
		{ID: library.EntryID{Source: "stub", Key: "third-0.fb2"}, Metadata: book.Metadata{Title: "Third Group Book"}},
	}
	workflow, stub := newMatchWorkflowSource()
	screen := &libraryScreen{
		source:         stub,
		mode:           librarySearchAll,
		query:          "parent query",
		results:        parentResults,
		selection:      parentSelection,
		order:          library.BookOrderTitle,
		openErr:        parentOpenErr,
		resultsFocused: true,
	}
	r := reader{libraryScreen: screen}
	menu := openLibraryBookMenuHeadless(t, &r)
	if len(menu.destinations) != 3 {
		t.Fatalf("menu destinations = %+v, want three (two authors and a series)", menu.destinations)
	}
	destinations := slices.Clone(menu.destinations)
	if err := r.finishLibraryBookMenu(nil, false); err != nil {
		t.Fatalf("dismiss menu before starting destination requests: %v", err)
	}
	if screen.bookMenu != nil {
		t.Fatalf("dismissal left book menu open: %+v", screen.bookMenu)
	}

	checkParentRestored := func(label string) {
		t.Helper()
		if screen.group != nil || screen.pending || screen.timer != nil || screen.cancel != nil ||
			screen.mode != librarySearchAll || screen.query != "parent query" ||
			!reflect.DeepEqual(screen.results, parentResults) ||
			(len(parentBooks) > 0 && &screen.results.books[0] != &parentBooks[0]) ||
			screen.selection != parentSelection || screen.order != library.BookOrderTitle ||
			!errors.Is(screen.openErr, parentOpenErr) || !screen.resultsFocused {
			t.Fatalf("%s did not preserve parent state: group=%+v pending=%t result=%+v selection=%+v openErr=%v focused=%t query=%q",
				label, screen.group, screen.pending, screen.results, screen.selection,
				screen.openErr, screen.resultsFocused, screen.query)
		}
	}

	enqueueFirst := make(chan func(), 1)
	screen.enterGroup(destinations[0].name, destinations[0].scope,
		func(apply func()) { enqueueFirst <- apply })
	if screen.group == nil || screen.group.name != destinations[0].name ||
		screen.group.scope != destinations[0].scope || !screen.pending {
		t.Fatalf("first destination left group=%+v pending=%t", screen.group, screen.pending)
	}
	firstCall := workflow.expectCall(t, "books", destinations[0].name, destinations[0].scope, library.BookOrderTitle)
	workflow.reply(t, matchWorkflowReply{books: firstBooks})
	firstApply := receiveLibraryScreenEvent(t, enqueueFirst)
	if !screen.pending || len(screen.results.books) != 0 {
		t.Fatal("first destination result applied before its queued callback")
	}

	if err := r.escapeLibraryScreen(nil); err != nil {
		t.Fatalf("Esc after first queued destination: %v", err)
	}
	if !errors.Is(firstCall.ctx.Err(), context.Canceled) {
		t.Fatalf("first destination context err = %v, want context.Canceled", firstCall.ctx.Err())
	}
	checkParentRestored("first Esc")

	enqueueSecond := make(chan func(), 1)
	screen.enterGroup(destinations[1].name, destinations[1].scope,
		func(apply func()) { enqueueSecond <- apply })
	if screen.group == nil || screen.group.name != destinations[1].name ||
		screen.group.scope != destinations[1].scope || !screen.pending ||
		screen.group.parentGroup != nil || !errors.Is(screen.group.parentOpenErr, parentOpenErr) ||
		screen.group.parentQuery != "parent query" ||
		len(screen.group.parentResults.books) != len(parentBooks) ||
		&screen.group.parentResults.books[0] != &parentBooks[0] {
		t.Fatalf("second destination group=%+v pending=%t", screen.group, screen.pending)
	}
	secondGroup := screen.group
	secondCall := workflow.expectCall(t, "books", destinations[1].name, destinations[1].scope, library.BookOrderTitle)
	workflow.reply(t, matchWorkflowReply{books: secondBooks})
	secondApply := receiveLibraryScreenEvent(t, enqueueSecond)
	if !screen.pending || len(screen.results.books) != 0 {
		t.Fatal("second destination result applied before its queued callback")
	}

	firstApply()
	if screen.group != secondGroup || screen.group == nil ||
		screen.group.name != destinations[1].name || screen.group.scope != destinations[1].scope ||
		!screen.pending || len(screen.results.books) != 0 || len(screen.results.names) != 0 ||
		screen.results.err != nil || secondCall.ctx.Err() != nil {
		t.Fatalf("stale first callback changed active second group: group=%+v pending=%t results=%+v second ctx err=%v",
			screen.group, screen.pending, screen.results, secondCall.ctx.Err())
	}
	if screen.group.parentResults.books[0].ID != parentEntry.ID ||
		len(screen.group.parentResults.books) != len(parentBooks) ||
		&screen.group.parentResults.books[0] != &parentBooks[0] ||
		screen.group.parentOpenErr != parentOpenErr {
		t.Fatalf("stale callback corrupted saved parent results: %+v", screen.group)
	}

	secondApply()
	if screen.group == nil || screen.group.name != destinations[1].name ||
		screen.group.scope != destinations[1].scope || screen.pending ||
		screen.results.err != nil || !reflect.DeepEqual(screen.results.books, secondBooks) ||
		screen.selection != (openList{}) {
		t.Fatalf("second callback did not update second group: group=%+v pending=%t results=%+v selection=%+v",
			screen.group, screen.pending, screen.results, screen.selection)
	}
	if screen.group.parentResults.books[0].ID != parentEntry.ID ||
		&screen.group.parentResults.books[0] != &parentBooks[0] ||
		screen.group.parentOpenErr != parentOpenErr {
		t.Fatalf("second callback corrupted saved parent results: %+v", screen.group)
	}
	select {
	case next := <-workflow.calls:
		t.Fatalf("unexpected additional source call: %+v", next)
	default:
	}

	if err := r.escapeLibraryScreen(nil); err != nil {
		t.Fatalf("Esc after second group: %v", err)
	}
	checkParentRestored("second Esc")

	// A canceled destination callback must also leave a reopened screen and
	// the previously restored parent untouched.
	enqueueThird := make(chan func(), 1)
	screen.enterGroup(destinations[2].name, destinations[2].scope,
		func(apply func()) { enqueueThird <- apply })
	thirdCall := workflow.expectCall(t, "books", destinations[2].name, destinations[2].scope, library.BookOrderTitle)
	workflow.reply(t, matchWorkflowReply{books: thirdBooks})
	thirdApply := receiveLibraryScreenEvent(t, enqueueThird)
	if !screen.pending || len(screen.results.books) != 0 {
		t.Fatal("third destination result applied before its queued callback")
	}
	if err := r.escapeLibraryScreen(nil); err != nil {
		t.Fatalf("Esc after third queued destination: %v", err)
	}
	if !errors.Is(thirdCall.ctx.Err(), context.Canceled) {
		t.Fatalf("third destination context err = %v, want context.Canceled", thirdCall.ctx.Err())
	}
	checkParentRestored("third Esc")
	if err := r.escapeLibraryScreen(nil); err != nil {
		t.Fatalf("Esc closing library screen: %v", err)
	}
	if r.libraryScreen != nil {
		t.Fatalf("closing library screen left %+v", r.libraryScreen)
	}
	reopenedEntry := library.Entry{
		ID:       library.EntryID{Source: "stub", Key: "reopened.fb2"},
		Metadata: book.Metadata{Title: "Reopened", Authors: []string{"Reopened Author"}},
	}
	reopenedBooks := []library.Entry{reopenedEntry}
	reopenedResults := librarySearchResult{books: reopenedBooks, total: len(reopenedBooks)}
	reopened := &libraryScreen{
		source:         stub,
		mode:           librarySearchTitles,
		query:          "reopened query",
		results:        reopenedResults,
		selection:      openList{selected: 0, top: 0},
		order:          library.BookOrderSeries,
		resultsFocused: true,
	}
	r.libraryScreen = reopened
	thirdApply()
	if r.libraryScreen != reopened || reopened.query != "reopened query" ||
		reopened.mode != librarySearchTitles || !reflect.DeepEqual(reopened.results, reopenedResults) ||
		reopened.selection != (openList{selected: 0, top: 0}) ||
		reopened.order != library.BookOrderSeries || !reopened.resultsFocused ||
		reopened.pending || reopened.group != nil || reopened.bookMenu != nil {
		t.Fatalf("stale callback mutated reopened screen: %+v", reopened)
	}
	if screen.query != "parent query" || len(screen.results.books) != len(parentBooks) ||
		&screen.results.books[0] != &parentBooks[0] || !errors.Is(screen.openErr, parentOpenErr) {
		t.Fatalf("stale callback mutated old parent screen: %+v", screen)
	}
}
