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

func openLibraryBookMenuHeadless(t *testing.T, r *AppPresenter) *LibraryBookMenu {
	t.Helper()
	if err := terminalForTest(r).openLibraryResult(nil); err != nil {
		t.Fatalf("openLibraryResult(nil): %v", err)
	}
	if r.libraryScreen == nil || r.libraryScreen.BookMenu == nil {
		t.Fatalf("openLibraryResult on selected book left screen=%+v, want open book menu", r.libraryScreen)
	}
	return r.libraryScreen.BookMenu
}

func ensureLibrarySearchViewForBookMenuTest(t *testing.T, g *gocui.Gui) {
	t.Helper()
	if g == nil {
		return
	}
	if _, err := g.View(LibrarySearchPane); err == nil {
		return
	} else if err != gocui.ErrUnknownView {
		t.Fatalf("view %s: %v", LibrarySearchPane, err)
	}
	if _, err := g.SetView(LibrarySearchPane, 0, 0, 21, 4); err != nil && err != gocui.ErrUnknownView {
		t.Fatalf("create %s view: %v", LibrarySearchPane, err)
	}
}

// activateLibraryBookFromMenu drives the new two-step book activation: Enter
// opens the action menu and selecting its initial Open book item activates the
// captured result.
func activateLibraryBookFromMenu(t *testing.T, r *AppPresenter, g *gocui.Gui) {
	t.Helper()
	menu := openLibraryBookMenuHeadless(t, r)
	if menu.Selection != (OpenList{}) {
		t.Fatalf("book menu initial selection = %+v, want Open book at zero", menu.Selection)
	}
	ensureLibrarySearchViewForBookMenuTest(t, g)
	if err := terminalForTest(r).finishLibraryBookMenu(g, true); err != nil {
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
	menu := NewLibraryBookMenu(entry)
	if menu == nil {
		t.Fatal("newLibraryBookMenu returned nil")
	}
	if menu.EntryID != entry.ID {
		t.Errorf("menu entry ID = %+v, want %+v", menu.EntryID, entry.ID)
	}
	if menu.Selection != (OpenList{}) {
		t.Errorf("menu initial selection = %+v, want zero for Open book", menu.Selection)
	}
	want := []LibraryBookDestination{
		{Name: "Lev Tolstoy", Scope: library.BookScopeAuthor},
		{Name: "Лев Толстой", Scope: library.BookScopeAuthor},
		{Name: "Ann Lee", Scope: library.BookScopeAuthor},
		{Name: "Mary Shelley", Scope: library.BookScopeAuthor},
		{Name: "Lev Tolstoy", Scope: library.BookScopeSeries},
	}
	if !slices.Equal(menu.Destinations, want) {
		t.Fatalf("destinations = %+v, want %+v", menu.Destinations, want)
	}

	for _, tc := range []struct {
		name     string
		metadata book.Metadata
		want     []LibraryBookDestination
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
			want: []LibraryBookDestination{{Name: "Cycle One Name", Scope: library.BookScopeSeries}},
		},
		{
			name: "author and identical series kept separately",
			metadata: book.Metadata{
				Authors: []string{"  Same   Name ", "same name"},
				Series:  " same  name ",
			},
			want: []LibraryBookDestination{
				{Name: "Same Name", Scope: library.BookScopeAuthor},
				{Name: "same name", Scope: library.BookScopeSeries},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := library.Entry{
				ID:       library.EntryID{Source: "stub", Key: tc.name + ".fb2"},
				Metadata: tc.metadata,
			}
			got := NewLibraryBookMenu(item)
			if got == nil {
				t.Fatal("newLibraryBookMenu returned nil")
			}
			if got.EntryID != item.ID {
				t.Errorf("entry ID = %+v, want %+v", got.EntryID, item.ID)
			}
			if len(got.Destinations) != len(tc.want) || !slices.Equal(got.Destinations, tc.want) {
				t.Fatalf("destinations = %+v, want %+v", got.Destinations, tc.want)
			}
			if len(tc.want) == 0 && got.Selection != (OpenList{}) {
				t.Errorf("open-only selection = %+v, want zero so Open book is the sole item", got.Selection)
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
			mode           LibrarySearchMode
			query          string
			resultsFocused bool
			selected       int
			group          bool
		}{
			{name: "all", mode: LibrarySearchAll, query: "all query", resultsFocused: true, selected: 1},
			{name: "title", mode: LibrarySearchTitles, query: "title query", resultsFocused: false, selected: 0},
			{name: "group", mode: LibrarySearchAll, query: "group filter", resultsFocused: true, selected: 1, group: true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				log := &libraryScreenCallLog{}
				source := libraryScreenTestSource(log, nil, nil, nil)
				openErr := errors.New("book open error")
				results := LibrarySearchResult{
					Books:  entries,
					Total:  len(entries),
					Status: library.IndexStatus{BookCount: 8, SkippedINPXRows: 1},
				}
				var outer *LibraryGroupView
				var group *LibraryGroupView
				if tc.group {
					outer = &LibraryGroupView{Name: "Outer Group", Scope: library.BookScopeAuthor}
					group = &LibraryGroupView{
						Name:          "Existing Group",
						Scope:         library.BookScopeSeries,
						ParentGroup:   outer,
						ParentOpenErr: errors.New("outer open error"),
						ParentMode:    LibrarySearchAuthors,
						ParentQuery:   "outer query",
						ParentResults: LibrarySearchResult{Names: []string{"Outer"}},
					}
				}
				selection := OpenList{Selected: tc.selected, Top: 1}
				screen := &LibrarySearchPresenter{
					Source:         source,
					Mode:           tc.mode,
					Query:          tc.query,
					Results:        results,
					Selection:      selection,
					Order:          library.BookOrderSeries,
					OpenErr:        openErr,
					ResultsFocused: tc.resultsFocused,
					Group:          group,
				}
				r := AppPresenter{libraryScreen: screen}
				if err := terminalForTest(&r).openLibraryResult(nil); err != nil {
					t.Fatalf("openLibraryResult(nil): %v", err)
				}
				if screen.BookMenu == nil {
					t.Fatal("Enter on selected book did not open the book menu")
				}
				menu := screen.BookMenu
				selected := entries[tc.selected]
				if menu.EntryID != selected.ID {
					t.Errorf("menu entry ID = %+v, want selected result %+v", menu.EntryID, selected.ID)
				}
				wantDestinations := []LibraryBookDestination{
					{Name: selected.Metadata.Authors[0], Scope: library.BookScopeAuthor},
					{Name: selected.Metadata.Series, Scope: library.BookScopeSeries},
				}
				if !slices.Equal(menu.Destinations, wantDestinations) {
					t.Errorf("menu destinations = %+v, want selected result destinations %+v", menu.Destinations, wantDestinations)
				}
				if menu.Selection != (OpenList{}) {
					t.Errorf("menu initial selection = %+v, want Open book at zero", menu.Selection)
				}
				if got := log.list(); len(got) != 0 {
					t.Fatalf("opening menu called source: %q", got)
				}
				checkPreserved := func(label string) {
					t.Helper()
					if screen.Mode != tc.mode || screen.Query != tc.query ||
						!reflect.DeepEqual(screen.Results, results) ||
						(len(results.Books) > 0 && &screen.Results.Books[0] != &entries[0]) ||
						screen.Selection != selection || screen.Order != library.BookOrderSeries ||
						!errors.Is(screen.OpenErr, openErr) || screen.ResultsFocused != tc.resultsFocused ||
						screen.Group != group || screen.Pending || screen.Timer != nil || screen.Cancel != nil {
						t.Fatalf("%s changed originating state: mode=%v query=%q results=%+v selection=%+v order=%d openErr=%v focused=%t group=%+v pending=%t timer=%v cancel=%v",
							label, screen.Mode, screen.Query, screen.Results, screen.Selection,
							screen.Order, screen.OpenErr, screen.ResultsFocused, screen.Group,
							screen.Pending, screen.Timer, screen.Cancel)
					}
					if group != nil && (group.ParentGroup != outer || group.ParentOpenErr == nil ||
						group.ParentMode != LibrarySearchAuthors || group.ParentQuery != "outer query") {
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
					{LibraryBookMenuPane, 2, 2, 12, 7},
					{LibraryBookMenuPane + "-frame", 1, 1, 13, 8},
				} {
					if _, err := g.SetView(view.name, view.x0, view.y0, view.x1, view.y1); err != nil && err != gocui.ErrUnknownView {
						t.Fatalf("create %s: %v", view.name, err)
					}
				}
				if _, err := g.SetCurrentView(LibraryBookMenuPane); err != nil {
					t.Fatal(err)
				}
				g.Cursor = false

				if err := terminalForTest(&r).escapeLibraryScreen(g); err != nil {
					t.Fatalf("escapeLibraryScreen(g): %v", err)
				}
				if screen.BookMenu != nil {
					t.Fatalf("Esc left book menu open: %+v", screen.BookMenu)
				}
				if r.libraryScreen != screen {
					t.Fatal("Esc from book menu closed the library screen")
				}
				checkPreserved("Esc dismissal")
				for _, name := range []string{LibraryBookMenuPane, LibraryBookMenuPane + "-frame"} {
					if _, err := g.View(name); err != gocui.ErrUnknownView {
						t.Errorf("Esc left view %q: %v", name, err)
					}
				}
				if current := g.CurrentView(); current == nil || current.Name() != LibrarySearchPane {
					t.Fatalf("Esc focus = %v, want %s", current, LibrarySearchPane)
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
		results := LibrarySearchResult{Books: entries, Total: len(entries)}
		screen := &LibrarySearchPresenter{
			Source:    source,
			Mode:      LibrarySearchAll,
			Query:     "headless",
			Results:   results,
			Selection: OpenList{Selected: 1},
			Order:     library.BookOrderTitle,
		}
		r := AppPresenter{libraryScreen: screen}
		if err := terminalForTest(&r).openLibraryResult(nil); err != nil {
			t.Fatal(err)
		}
		if screen.BookMenu == nil || screen.BookMenu.EntryID != entries[1].ID {
			t.Fatalf("headless Enter left menu=%+v, want menu for %v", screen.BookMenu, entries[1].ID)
		}
		if err := terminalForTest(&r).escapeLibraryScreen(nil); err != nil {
			t.Fatal(err)
		}
		if screen.BookMenu != nil || r.libraryScreen != screen || screen.Query != "headless" ||
			screen.Selection != (OpenList{Selected: 1}) || !reflect.DeepEqual(screen.Results, results) ||
			screen.Order != library.BookOrderTitle {
			t.Fatalf("headless dismissal changed state: menu=%+v screen=%+v", screen.BookMenu, screen)
		}
		if got := log.list(); len(got) != 0 {
			t.Fatalf("headless open/dismiss called source: %q", got)
		}
	})

	t.Run("ineligible states do not open menu", func(t *testing.T) {
		type setupResult struct {
			cleanup func()
			check   func(t *testing.T, screen *LibrarySearchPresenter, log *libraryScreenCallLog)
		}
		newScreen := func() (*LibrarySearchPresenter, *libraryScreenCallLog) {
			log := &libraryScreenCallLog{}
			source := libraryScreenTestSource(log, nil, nil, nil)
			screen := &LibrarySearchPresenter{
				Source:    source,
				Mode:      LibrarySearchAll,
				Query:     "query",
				Results:   LibrarySearchResult{Books: entries, Total: len(entries)},
				Selection: OpenList{Selected: 0},
				Order:     LibraryDefaultOrder,
			}
			return screen, log
		}
		cases := []struct {
			name  string
			setup func(t *testing.T, screen *LibrarySearchPresenter, log *libraryScreenCallLog) setupResult
		}{
			{
				name: "pending",
				setup: func(t *testing.T, screen *LibrarySearchPresenter, log *libraryScreenCallLog) setupResult {
					ctx, cancel := context.WithCancel(context.Background())
					timer := time.AfterFunc(time.Hour, func() {})
					screen.Pending = true
					screen.Timer = timer
					screen.Cancel = cancel
					return setupResult{
						cleanup: func() { cancel(); timer.Stop() },
						check: func(t *testing.T, screen *LibrarySearchPresenter, log *libraryScreenCallLog) {
							if screen.BookMenu != nil || !screen.Pending || screen.Timer != timer ||
								screen.Cancel == nil || ctx.Err() != nil {
								t.Fatalf("pending state changed: menu=%+v pending=%t timer=%v cancel=%v ctx=%v",
									screen.BookMenu, screen.Pending, screen.Timer, screen.Cancel, ctx.Err())
							}
						},
					}
				},
			},
			{
				name: "indexing",
				setup: func(t *testing.T, screen *LibrarySearchPresenter, log *libraryScreenCallLog) setupResult {
					loading := &LibraryLoading{Cancel: func() {}}
					screen.Loading = loading
					return setupResult{
						cleanup: func() { screen.Loading = nil },
						check: func(t *testing.T, screen *LibrarySearchPresenter, log *libraryScreenCallLog) {
							if screen.BookMenu != nil || screen.Loading != loading {
								t.Fatalf("indexing state changed: menu=%+v loading=%+v", screen.BookMenu, screen.Loading)
							}
						},
					}
				},
			},
			{
				name: "index error",
				setup: func(t *testing.T, screen *LibrarySearchPresenter, log *libraryScreenCallLog) setupResult {
					indexErr := errors.New("index failed")
					screen.IndexErr = indexErr
					return setupResult{
						check: func(t *testing.T, screen *LibrarySearchPresenter, log *libraryScreenCallLog) {
							if screen.BookMenu != nil || !errors.Is(screen.IndexErr, indexErr) {
								t.Fatalf("index error state changed: menu=%+v indexErr=%v", screen.BookMenu, screen.IndexErr)
							}
						},
					}
				},
			},
			{
				name: "search error",
				setup: func(t *testing.T, screen *LibrarySearchPresenter, log *libraryScreenCallLog) setupResult {
					searchErr := errors.New("search failed")
					screen.Results.Err = searchErr
					return setupResult{
						check: func(t *testing.T, screen *LibrarySearchPresenter, log *libraryScreenCallLog) {
							if screen.BookMenu != nil || !errors.Is(screen.Results.Err, searchErr) {
								t.Fatalf("search error state changed: menu=%+v err=%v", screen.BookMenu, screen.Results.Err)
							}
						},
					}
				},
			},
			{
				name: "missing selection",
				setup: func(t *testing.T, screen *LibrarySearchPresenter, log *libraryScreenCallLog) setupResult {
					screen.Selection = OpenList{Selected: len(entries), Top: 1}
					return setupResult{
						check: func(t *testing.T, screen *LibrarySearchPresenter, log *libraryScreenCallLog) {
							if screen.BookMenu != nil || screen.Selection != (OpenList{Selected: len(entries), Top: 1}) {
								t.Fatalf("missing selection changed: menu=%+v selection=%+v", screen.BookMenu, screen.Selection)
							}
						},
					}
				},
			},
			{
				name: "empty results",
				setup: func(t *testing.T, screen *LibrarySearchPresenter, log *libraryScreenCallLog) setupResult {
					screen.Results = LibrarySearchResult{}
					screen.Selection = OpenList{}
					return setupResult{
						check: func(t *testing.T, screen *LibrarySearchPresenter, log *libraryScreenCallLog) {
							if screen.BookMenu != nil {
								t.Fatalf("empty results opened menu %+v", screen.BookMenu)
							}
						},
					}
				},
			},
			{
				name: "sort menu open",
				setup: func(t *testing.T, screen *LibrarySearchPresenter, log *libraryScreenCallLog) setupResult {
					menu := &LibrarySortMenu{Selected: library.BookOrderTitle}
					screen.SortMenu = menu
					return setupResult{
						check: func(t *testing.T, screen *LibrarySearchPresenter, log *libraryScreenCallLog) {
							if screen.BookMenu != nil || screen.SortMenu != menu {
								t.Fatalf("sort menu state changed: bookMenu=%+v sortMenu=%+v",
									screen.BookMenu, screen.SortMenu)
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
				r := AppPresenter{libraryScreen: screen}
				if err := terminalForTest(&r).openLibraryResult(nil); err != nil {
					t.Fatalf("openLibraryResult(nil): %v", err)
				}
				result.check(t, screen, log)
				if got := log.list(); len(got) != 0 {
					t.Fatalf("ineligible state called source: %q", got)
				}
			})
		}

		t.Run("no screen", func(t *testing.T) {
			r := AppPresenter{}
			if err := terminalForTest(&r).openLibraryResult(nil); err != nil {
				t.Fatal(err)
			}
			g := &gocui.Gui{}
			if err := terminalForTest(&r).openLibraryResult(g); err != nil {
				t.Fatalf("openLibraryResult with no screen: %v", err)
			}
			if len(g.Views()) != 0 {
				t.Fatalf("no-screen activation created views: %v", g.Views())
			}
		})

		t.Run("no source", func(t *testing.T) {
			screen, log := newScreen()
			screen.Source = nil
			r := AppPresenter{libraryScreen: screen}
			if err := terminalForTest(&r).openLibraryResult(nil); err != nil {
				t.Fatal(err)
			}
			if screen.BookMenu != nil {
				t.Fatalf("no-source screen opened menu %+v", screen.BookMenu)
			}
			if got := log.list(); len(got) != 0 {
				t.Fatalf("no-source screen called source: %q", got)
			}
		})

		t.Run("menu already open", func(t *testing.T) {
			screen, log := newScreen()
			r := AppPresenter{libraryScreen: screen}
			if err := terminalForTest(&r).openLibraryResult(nil); err != nil {
				t.Fatal(err)
			}
			if screen.BookMenu == nil {
				t.Fatal("initial Enter did not open menu")
			}
			menu := screen.BookMenu
			menu.Selection = OpenList{Selected: 1, Top: 0}
			if err := terminalForTest(&r).openLibraryResult(&gocui.Gui{}); err != nil {
				t.Fatalf("second openLibraryResult while menu open: %v", err)
			}
			if screen.BookMenu != menu || screen.BookMenu.Selection != (OpenList{Selected: 1}) ||
				len(log.list()) != 0 {
				t.Fatalf("second Enter changed open menu: menu=%+v selection=%+v calls=%q",
					screen.BookMenu, screen.BookMenu.Selection, log.list())
			}
		})

		t.Run("escape dismisses menu before group and screen", func(t *testing.T) {
			log := &libraryScreenCallLog{}
			source := libraryScreenTestSource(log, nil, nil, nil)
			parentNames := []string{"Stored Name"}
			parentResults := LibrarySearchResult{Names: parentNames, Total: len(parentNames)}
			group := &LibraryGroupView{
				Name:                 "Book Group",
				Scope:                library.BookScopeAuthor,
				ParentMode:           LibrarySearchAuthors,
				ParentQuery:          "stored query",
				ParentResults:        parentResults,
				ParentSelection:      OpenList{Selected: 0, Top: 0},
				ParentOrder:          library.BookOrderSeries,
				ParentResultsFocused: true,
				ParentOpenErr:        nil,
			}
			results := LibrarySearchResult{Books: entries, Total: len(entries)}
			screen := &LibrarySearchPresenter{
				Source:         source,
				Mode:           LibrarySearchAll,
				Query:          "group filter",
				Results:        results,
				Selection:      OpenList{Selected: 1, Top: 0},
				Order:          library.BookOrderTitle,
				OpenErr:        errors.New("book error"),
				ResultsFocused: true,
				Group:          group,
			}
			r := AppPresenter{libraryScreen: screen}
			if err := terminalForTest(&r).openLibraryResult(nil); err != nil {
				t.Fatal(err)
			}
			if screen.BookMenu == nil {
				t.Fatal("Enter did not open menu in group")
			}
			if err := terminalForTest(&r).escapeLibraryScreen(nil); err != nil {
				t.Fatal(err)
			}
			if screen.BookMenu != nil || screen.Group != group || r.libraryScreen != screen ||
				screen.Mode != LibrarySearchAll || screen.Query != "group filter" ||
				!reflect.DeepEqual(screen.Results.Books, entries) || screen.Selection != (OpenList{Selected: 1}) ||
				screen.Order != library.BookOrderTitle || screen.OpenErr == nil || !screen.ResultsFocused {
				t.Fatalf("first Esc did not dismiss only menu: menu=%+v group=%+v screen=%+v",
					screen.BookMenu, screen.Group, screen)
			}
			if err := terminalForTest(&r).escapeLibraryScreen(nil); err != nil {
				t.Fatal(err)
			}
			if screen.Group != nil || r.libraryScreen != screen ||
				screen.Mode != LibrarySearchAuthors || screen.Query != "stored query" ||
				!slices.Equal(screen.Results.Names, parentNames) || len(screen.Results.Books) != 0 ||
				screen.Selection != (OpenList{Selected: 0, Top: 0}) ||
				screen.Order != library.BookOrderSeries || screen.OpenErr != nil || !screen.ResultsFocused {
				t.Fatalf("second Esc did not restore stored parent: screen=%+v", screen)
			}
			if err := terminalForTest(&r).escapeLibraryScreen(nil); err != nil {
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
	results := LibrarySearchResult{Books: entries, Total: len(entries)}
	screen := &LibrarySearchPresenter{
		Source:    source,
		Mode:      LibrarySearchAll,
		Query:     "retry",
		Results:   results,
		Selection: OpenList{Selected: 1, Top: 0},
		Order:     library.BookOrderTitle,
	}
	previousPath := filepath.Join(t.TempDir(), "previous.fb2")
	libraries := []library.RegistryEntry{{Name: "Lib", Path: "/library"}}
	r := AppPresenter{Reader: Reader{Loaded: true},
		bookPath:  previousPath,
		bookLabel: "Previous Book",

		opener: bookDialog{BookLibrariesPresenter: LibrariesPresenter{Libraries: libraries, LibrariesList: OpenList{Selected: 0, Top: 0}},
			Active: true,
			Tab:    LibrariesTab,
			Tabs:   []BookTab{FilesTab, LibrariesTab},
		},
		libraryScreen: screen,
	}

	menu := openLibraryBookMenuHeadless(t, &r)
	chosen := entries[1]
	if menu.EntryID != chosen.ID {
		t.Fatalf("menu entry ID = %+v, want captured %+v", menu.EntryID, chosen.ID)
	}
	if menu.Selection != (OpenList{}) {
		t.Fatalf("initial menu selection = %+v, want Open book", menu.Selection)
	}
	if len(openIDs) != 0 || len(log.list()) != 0 {
		t.Fatalf("opening menu called source: ids=%+v calls=%q", openIDs, log.list())
	}
	if r.libraryScreen != screen || !r.opener.Active || r.bookPath != previousPath || !r.Loaded {
		t.Fatalf("opening menu changed reader: screen=%+v opener=%+v path=%q loaded=%t",
			r.libraryScreen, r.opener, r.bookPath, r.Loaded)
	}

	g := newLibraryScreenGUI(t)
	ensureLibrarySearchViewForBookMenuTest(t, g)
	if _, err := g.SetView(LibraryBookMenuPane, 0, 0, 48, 4); err != nil && err != gocui.ErrUnknownView {
		t.Fatal(err)
	}
	if _, err := g.SetCurrentView(LibraryBookMenuPane); err != nil {
		t.Fatal(err)
	}
	if err := terminalForTest(&r).finishLibraryBookMenu(g, true); err != nil {
		t.Fatalf("select Open book (failing open): %v", err)
	}
	if screen.BookMenu != menu {
		t.Fatalf("failed open replaced the active book menu: got %+v, want %+v", screen.BookMenu, menu)
	}
	if !errors.Is(screen.OpenErr, openErr) {
		t.Fatalf("failed open error = %v, want %v", screen.OpenErr, openErr)
	}
	if len(openIDs) != 1 || openIDs[0] != chosen.ID {
		t.Fatalf("OpenWithLocation IDs after failure = %+v, want only %+v", openIDs, chosen.ID)
	}
	if got, want := log.list(), []string{"open:stub:chosen.fb2"}; !slices.Equal(got, want) {
		t.Fatalf("source calls after failed open = %q, want %q", got, want)
	}
	if r.libraryScreen != screen || r.Loaded != true || r.bookPath != previousPath ||
		r.bookLabel != "Previous Book" || r.session != nil || !r.opener.Active ||
		r.opener.Tab != LibrariesTab || !slices.Equal(r.opener.Libraries, libraries) {
		t.Fatalf("failed open changed reader: screen=%+v loaded=%t path=%q label=%q session=%v opener=%+v",
			r.libraryScreen, r.Loaded, r.bookPath, r.bookLabel, r.session, r.opener)
	}
	if screen.Query != "retry" || !reflect.DeepEqual(screen.Results, results) ||
		screen.Selection != (OpenList{Selected: 1, Top: 0}) || screen.Order != library.BookOrderTitle {
		t.Fatalf("failed open changed result state: query=%q results=%+v selection=%+v order=%d",
			screen.Query, screen.Results, screen.Selection, screen.Order)
	}
	if entry, ok := screen.SelectedBook(); !ok || entry.ID != chosen.ID {
		t.Fatalf("selected book after failed open = %v (%t), want %v", entry.ID, ok, chosen.ID)
	}
	current := g.CurrentView()
	if current == nil || current.Name() != LibraryBookMenuPane {
		t.Fatalf("failed open focus = %v, want %s", current, LibraryBookMenuPane)
	}
	if !errors.Is(menu.OpenErr, openErr) {
		t.Fatalf("failed open menu error = %v, want %v", menu.OpenErr, openErr)
	}
	if err := terminalForTest(&r).escapeLibraryScreen(g); err != nil {
		t.Fatalf("Escape after failed open: %v", err)
	}
	if screen.BookMenu != nil || screen.Selection.Selected != 1 || g.CurrentView().Name() != LibrarySearchPane {
		t.Fatalf("Escape after failed open left menu %+v, selection %+v, and focus %v", screen.BookMenu, screen.Selection, g.CurrentView())
	}

	menu = openLibraryBookMenuHeadless(t, &r)
	if menu.EntryID != chosen.ID || menu.Selection != (OpenList{}) {
		t.Fatalf("retry menu entry=%+v selection=%+v, want captured %+v with Open book selected",
			menu.EntryID, menu.Selection, chosen.ID)
	}
	if len(openIDs) != 1 || len(log.list()) != 1 {
		t.Fatalf("reopening menu for retry called source: ids=%+v calls=%q", openIDs, log.list())
	}
	// Changing the headless selection after capture must not retarget activation.
	screen.Selection = OpenList{Selected: 0, Top: 0}
	if entry, ok := screen.SelectedBook(); !ok || entry.ID != entries[0].ID {
		t.Fatalf("changed selection = %v (%t), want %v", entry.ID, ok, entries[0].ID)
	}
	if err := terminalForTest(&r).finishLibraryBookMenu(g, true); err != nil {
		t.Fatalf("select Open book (retry): %v", err)
	}
	if len(openIDs) != 2 || openIDs[0] != chosen.ID || openIDs[1] != chosen.ID {
		t.Fatalf("OpenWithLocation IDs after retry = %+v, want captured %+v twice", openIDs, chosen.ID)
	}
	if got, want := log.list(), []string{"open:stub:chosen.fb2", "open:stub:chosen.fb2"}; !slices.Equal(got, want) {
		t.Fatalf("source calls after retry = %q, want %q", got, want)
	}
	if r.libraryScreen != nil || screen.BookMenu != nil || r.opener.Active {
		t.Fatalf("successful retry left library screen=%+v menu=%+v dialog=%+v",
			r.libraryScreen, screen.BookMenu, r.opener)
	}
	if r.session != nil {
		defer r.session.Close()
	}
	absPath, err := filepath.Abs(openedPath)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Loaded || r.bookPath != absPath || !strings.Contains(r.bookLabel, "Retry Book") ||
		r.session == nil || len(r.SourceLines) == 0 {
		t.Fatalf("successful retry left loaded=%t path=%q label=%q session=%v lines=%d",
			r.Loaded, r.bookPath, r.bookLabel, r.session, len(r.SourceLines))
	}
	if current := g.CurrentView(); current == nil || current.Name() != "status" || g.Cursor {
		t.Fatalf("successful retry focus=%v cursor=%t, want status with hidden cursor", current, g.Cursor)
	}
	for _, name := range []string{
		LibrarySearchPane, LibrarySearchPane + "-frame",
		LibraryResultsView, LibraryResultsView + "-frame",
		LibrarySortPane, LibrarySortPane + "-frame",
		LibraryBookMenuPane, LibraryBookMenuPane + "-frame",
		OpenView, OpenView + "-frame",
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
		parentMode LibrarySearchMode
	}{
		{
			name:       "coauthor destination",
			scope:      library.BookScopeAuthor,
			destName:   "Coauthor Two",
			destIndex:  2,
			parentMode: LibrarySearchAuthors,
		},
		{
			name:       "series destination",
			scope:      library.BookScopeSeries,
			destName:   "Series One",
			destIndex:  3,
			parentMode: LibrarySearchSeries,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const (
				parentQuery  = "originating names"
				filteredText = "filtered"
			)
			nameResults := []string{"Original One", "Original Two"}
			parentResults := LibrarySearchResult{
				Names:  nameResults,
				Total:  len(nameResults),
				Status: library.IndexStatus{BookCount: 5},
			}
			parentSelection := OpenList{Selected: 1, Top: 0}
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
			filteredResult := LibrarySearchResult{
				Books:  filteredBooks,
				Total:  40,
				Status: library.IndexStatus{BookCount: 9, SkippedINPXRows: 1},
			}
			bookOpenErr := errors.New("group book open failed")
			existingGroup := &LibraryGroupView{
				Name:                 "Existing Group",
				Scope:                library.BookScopeAuthor,
				ParentGroup:          nil,
				ParentOpenErr:        nil,
				ParentMode:           tc.parentMode,
				ParentQuery:          parentQuery,
				ParentResults:        parentResults,
				ParentSelection:      parentSelection,
				ParentOrder:          groupParentOrder,
				ParentResultsFocused: groupParentFocused,
			}
			workflow, baseStub := newMatchWorkflowSource()
			stub := baseStub
			openCalls := 0
			stub.open = func(context.Context, library.EntryID) (*book.Book, book.Location, error) {
				openCalls++
				return nil, book.Location{}, errors.New("unexpected OpenWithLocation")
			}
			screen := &LibrarySearchPresenter{
				Source:         stub,
				Mode:           LibrarySearchAll,
				Query:          filteredText,
				Results:        filteredResult,
				Selection:      OpenList{Selected: 1, Top: 1},
				Order:          library.BookOrderTitle,
				OpenErr:        bookOpenErr,
				ResultsFocused: true,
				Group:          existingGroup,
			}
			r := AppPresenter{libraryScreen: screen}
			menu := openLibraryBookMenuHeadless(t, &r)
			if len(menu.Destinations) != 3 {
				t.Fatalf("destinations = %+v, want three destinations", menu.Destinations)
			}
			if menu.Selection != (OpenList{}) || menu.EntryID != filteredBooks[1].ID {
				t.Fatalf("menu entry=%+v selection=%+v, want %v with Open book selected",
					menu.EntryID, menu.Selection, filteredBooks[1].ID)
			}
			if menu.Destinations[tc.destIndex-1] != (LibraryBookDestination{Name: tc.destName, Scope: tc.scope}) {
				t.Fatalf("destination %d = %+v, want %q scope %d",
					tc.destIndex, menu.Destinations[tc.destIndex-1], tc.destName, tc.scope)
			}
			menu.Selection = OpenList{Selected: tc.destIndex, Top: 0}
			if err := terminalForTest(&r).finishLibraryBookMenu(nil, true); err != nil {
				t.Fatalf("activate destination: %v", err)
			}
			if screen.BookMenu != nil {
				t.Fatalf("destination activation left menu open: %+v", screen.BookMenu)
			}
			if openCalls != 0 {
				t.Fatalf("destination activation called OpenWithLocation %d times", openCalls)
			}
			call := workflow.expectCall(t, "books", tc.destName, tc.scope, library.BookOrderTitle)
			if screen.Group == nil || screen.Group == existingGroup ||
				screen.Group.Name != tc.destName || screen.Group.Scope != tc.scope {
				t.Fatalf("destination group = %+v, want new %q scope %d", screen.Group, tc.destName, tc.scope)
			}
			newGroup := screen.Group
			if newGroup.ParentGroup != existingGroup {
				t.Errorf("nested group parentGroup = %+v, want existing %+v", newGroup.ParentGroup, existingGroup)
			}
			if !errors.Is(newGroup.ParentOpenErr, bookOpenErr) {
				t.Errorf("nested group parentOpenErr = %v, want %v", newGroup.ParentOpenErr, bookOpenErr)
			}
			if newGroup.ParentMode != LibrarySearchAll || newGroup.ParentQuery != filteredText ||
				newGroup.ParentSelection != (OpenList{Selected: 1, Top: 1}) ||
				newGroup.ParentOrder != library.BookOrderTitle || !newGroup.ParentResultsFocused ||
				newGroup.ParentResults.Total != filteredResult.Total ||
				newGroup.ParentResults.Status != filteredResult.Status ||
				len(newGroup.ParentResults.Books) != len(filteredBooks) ||
				&newGroup.ParentResults.Books[0] != &filteredBooks[0] {
				t.Fatalf("nested group saved parent = %+v, want filtered group state without copying results", newGroup)
			}
			if screen.Mode != LibrarySearchAll || screen.Query != "" || screen.OpenErr != nil ||
				screen.ResultsFocused || !screen.Pending || screen.Timer != nil || screen.Cancel == nil ||
				len(screen.Results.Books) != 0 || len(screen.Results.Names) != 0 ||
				screen.Results.Err != nil || screen.Selection != (OpenList{}) ||
				screen.Order != library.BookOrderTitle {
				t.Fatalf("new group active state mode=%v query=%q openErr=%v focused=%t pending=%t timer=%v cancel=%v results=%+v selection=%+v order=%d",
					screen.Mode, screen.Query, screen.OpenErr, screen.ResultsFocused, screen.Pending,
					screen.Timer, screen.Cancel, screen.Results, screen.Selection, screen.Order)
			}

			if err := terminalForTest(&r).escapeLibraryScreen(nil); err != nil {
				t.Fatalf("Esc while destination pending: %v", err)
			}
			if !errors.Is(call.ctx.Err(), context.Canceled) {
				t.Fatalf("pending lookup context err = %v, want context.Canceled", call.ctx.Err())
			}
			if screen.Group != existingGroup || screen.Pending || screen.Timer != nil || screen.Cancel != nil ||
				screen.Mode != LibrarySearchAll || screen.Query != filteredText ||
				screen.Selection != (OpenList{Selected: 1, Top: 1}) ||
				screen.Order != library.BookOrderTitle || !screen.ResultsFocused ||
				!errors.Is(screen.OpenErr, bookOpenErr) ||
				screen.Results.Total != filteredResult.Total ||
				screen.Results.Status != filteredResult.Status ||
				len(screen.Results.Books) != len(filteredBooks) ||
				&screen.Results.Books[0] != &filteredBooks[0] {
				t.Fatalf("Esc did not restore prior group: group=%+v pending=%t timer=%v cancel=%v mode=%v query=%q selection=%+v order=%d focused=%t openErr=%v results=%+v",
					screen.Group, screen.Pending, screen.Timer, screen.Cancel, screen.Mode,
					screen.Query, screen.Selection, screen.Order, screen.ResultsFocused,
					screen.OpenErr, screen.Results)
			}
			if r.libraryScreen != screen {
				t.Fatal("Esc from pending destination closed the library screen")
			}
			select {
			case next := <-workflow.calls:
				t.Fatalf("Esc made an unexpected source call: %+v", next)
			default:
			}

			if err := terminalForTest(&r).escapeLibraryScreen(nil); err != nil {
				t.Fatalf("Esc from restored group: %v", err)
			}
			if screen.Group != nil || screen.Pending || screen.Timer != nil || screen.Cancel != nil ||
				screen.Mode != tc.parentMode || screen.Query != parentQuery ||
				screen.Selection != parentSelection || screen.Order != groupParentOrder ||
				!screen.ResultsFocused || screen.OpenErr != nil ||
				screen.Results.Total != parentResults.Total ||
				screen.Results.Status != parentResults.Status ||
				len(screen.Results.Names) != len(nameResults) ||
				&screen.Results.Names[0] != &nameResults[0] || len(screen.Results.Books) != 0 {
				t.Fatalf("second Esc did not restore originating name list: group=%+v mode=%v query=%q selection=%+v order=%d focused=%t openErr=%v results=%+v",
					screen.Group, screen.Mode, screen.Query, screen.Selection, screen.Order,
					screen.ResultsFocused, screen.OpenErr, screen.Results)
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
	parentResults := LibrarySearchResult{Books: parentBooks, Total: len(parentBooks)}
	parentSelection := OpenList{Selected: 0, Top: 0}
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
	screen := &LibrarySearchPresenter{
		Source:         stub,
		Mode:           LibrarySearchAll,
		Query:          "parent query",
		Results:        parentResults,
		Selection:      parentSelection,
		Order:          library.BookOrderTitle,
		OpenErr:        parentOpenErr,
		ResultsFocused: true,
	}
	r := AppPresenter{libraryScreen: screen}
	menu := openLibraryBookMenuHeadless(t, &r)
	if len(menu.Destinations) != 3 {
		t.Fatalf("menu destinations = %+v, want three (two authors and a series)", menu.Destinations)
	}
	destinations := slices.Clone(menu.Destinations)
	if err := terminalForTest(&r).finishLibraryBookMenu(nil, false); err != nil {
		t.Fatalf("dismiss menu before starting destination requests: %v", err)
	}
	if screen.BookMenu != nil {
		t.Fatalf("dismissal left book menu open: %+v", screen.BookMenu)
	}

	checkParentRestored := func(label string) {
		t.Helper()
		if screen.Group != nil || screen.Pending || screen.Timer != nil || screen.Cancel != nil ||
			screen.Mode != LibrarySearchAll || screen.Query != "parent query" ||
			!reflect.DeepEqual(screen.Results, parentResults) ||
			(len(parentBooks) > 0 && &screen.Results.Books[0] != &parentBooks[0]) ||
			screen.Selection != parentSelection || screen.Order != library.BookOrderTitle ||
			!errors.Is(screen.OpenErr, parentOpenErr) || !screen.ResultsFocused {
			t.Fatalf("%s did not preserve parent state: group=%+v pending=%t result=%+v selection=%+v openErr=%v focused=%t query=%q",
				label, screen.Group, screen.Pending, screen.Results, screen.Selection,
				screen.OpenErr, screen.ResultsFocused, screen.Query)
		}
	}

	enqueueFirst := make(chan func(), 1)
	screen.EnterGroup(destinations[0].Name, destinations[0].Scope,
		func(apply func()) { enqueueFirst <- apply })
	if screen.Group == nil || screen.Group.Name != destinations[0].Name ||
		screen.Group.Scope != destinations[0].Scope || !screen.Pending {
		t.Fatalf("first destination left group=%+v pending=%t", screen.Group, screen.Pending)
	}
	firstCall := workflow.expectCall(t, "books", destinations[0].Name, destinations[0].Scope, library.BookOrderTitle)
	workflow.reply(t, matchWorkflowReply{books: firstBooks})
	firstApply := receiveLibraryScreenEvent(t, enqueueFirst)
	if !screen.Pending || len(screen.Results.Books) != 0 {
		t.Fatal("first destination result applied before its queued callback")
	}

	if err := terminalForTest(&r).escapeLibraryScreen(nil); err != nil {
		t.Fatalf("Esc after first queued destination: %v", err)
	}
	if !errors.Is(firstCall.ctx.Err(), context.Canceled) {
		t.Fatalf("first destination context err = %v, want context.Canceled", firstCall.ctx.Err())
	}
	checkParentRestored("first Esc")

	enqueueSecond := make(chan func(), 1)
	screen.EnterGroup(destinations[1].Name, destinations[1].Scope,
		func(apply func()) { enqueueSecond <- apply })
	if screen.Group == nil || screen.Group.Name != destinations[1].Name ||
		screen.Group.Scope != destinations[1].Scope || !screen.Pending ||
		screen.Group.ParentGroup != nil || !errors.Is(screen.Group.ParentOpenErr, parentOpenErr) ||
		screen.Group.ParentQuery != "parent query" ||
		len(screen.Group.ParentResults.Books) != len(parentBooks) ||
		&screen.Group.ParentResults.Books[0] != &parentBooks[0] {
		t.Fatalf("second destination group=%+v pending=%t", screen.Group, screen.Pending)
	}
	secondGroup := screen.Group
	secondCall := workflow.expectCall(t, "books", destinations[1].Name, destinations[1].Scope, library.BookOrderTitle)
	workflow.reply(t, matchWorkflowReply{books: secondBooks})
	secondApply := receiveLibraryScreenEvent(t, enqueueSecond)
	if !screen.Pending || len(screen.Results.Books) != 0 {
		t.Fatal("second destination result applied before its queued callback")
	}

	firstApply()
	if screen.Group != secondGroup || screen.Group == nil ||
		screen.Group.Name != destinations[1].Name || screen.Group.Scope != destinations[1].Scope ||
		!screen.Pending || len(screen.Results.Books) != 0 || len(screen.Results.Names) != 0 ||
		screen.Results.Err != nil || secondCall.ctx.Err() != nil {
		t.Fatalf("stale first callback changed active second group: group=%+v pending=%t results=%+v second ctx err=%v",
			screen.Group, screen.Pending, screen.Results, secondCall.ctx.Err())
	}
	if screen.Group.ParentResults.Books[0].ID != parentEntry.ID ||
		len(screen.Group.ParentResults.Books) != len(parentBooks) ||
		&screen.Group.ParentResults.Books[0] != &parentBooks[0] ||
		screen.Group.ParentOpenErr != parentOpenErr {
		t.Fatalf("stale callback corrupted saved parent results: %+v", screen.Group)
	}

	secondApply()
	if screen.Group == nil || screen.Group.Name != destinations[1].Name ||
		screen.Group.Scope != destinations[1].Scope || screen.Pending ||
		screen.Results.Err != nil || !reflect.DeepEqual(screen.Results.Books, secondBooks) ||
		screen.Selection != (OpenList{}) {
		t.Fatalf("second callback did not update second group: group=%+v pending=%t results=%+v selection=%+v",
			screen.Group, screen.Pending, screen.Results, screen.Selection)
	}
	if screen.Group.ParentResults.Books[0].ID != parentEntry.ID ||
		&screen.Group.ParentResults.Books[0] != &parentBooks[0] ||
		screen.Group.ParentOpenErr != parentOpenErr {
		t.Fatalf("second callback corrupted saved parent results: %+v", screen.Group)
	}
	select {
	case next := <-workflow.calls:
		t.Fatalf("unexpected additional source call: %+v", next)
	default:
	}

	if err := terminalForTest(&r).escapeLibraryScreen(nil); err != nil {
		t.Fatalf("Esc after second group: %v", err)
	}
	checkParentRestored("second Esc")

	// A canceled destination callback must also leave a reopened screen and
	// the previously restored parent untouched.
	enqueueThird := make(chan func(), 1)
	screen.EnterGroup(destinations[2].Name, destinations[2].Scope,
		func(apply func()) { enqueueThird <- apply })
	thirdCall := workflow.expectCall(t, "books", destinations[2].Name, destinations[2].Scope, library.BookOrderTitle)
	workflow.reply(t, matchWorkflowReply{books: thirdBooks})
	thirdApply := receiveLibraryScreenEvent(t, enqueueThird)
	if !screen.Pending || len(screen.Results.Books) != 0 {
		t.Fatal("third destination result applied before its queued callback")
	}
	if err := terminalForTest(&r).escapeLibraryScreen(nil); err != nil {
		t.Fatalf("Esc after third queued destination: %v", err)
	}
	if !errors.Is(thirdCall.ctx.Err(), context.Canceled) {
		t.Fatalf("third destination context err = %v, want context.Canceled", thirdCall.ctx.Err())
	}
	checkParentRestored("third Esc")
	if err := terminalForTest(&r).escapeLibraryScreen(nil); err != nil {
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
	reopenedResults := LibrarySearchResult{Books: reopenedBooks, Total: len(reopenedBooks)}
	reopened := &LibrarySearchPresenter{
		Source:         stub,
		Mode:           LibrarySearchTitles,
		Query:          "reopened query",
		Results:        reopenedResults,
		Selection:      OpenList{Selected: 0, Top: 0},
		Order:          library.BookOrderSeries,
		ResultsFocused: true,
	}
	r.libraryScreen = reopened
	thirdApply()
	if r.libraryScreen != reopened || reopened.Query != "reopened query" ||
		reopened.Mode != LibrarySearchTitles || !reflect.DeepEqual(reopened.Results, reopenedResults) ||
		reopened.Selection != (OpenList{Selected: 0, Top: 0}) ||
		reopened.Order != library.BookOrderSeries || !reopened.ResultsFocused ||
		reopened.Pending || reopened.Group != nil || reopened.BookMenu != nil {
		t.Fatalf("stale callback mutated reopened screen: %+v", reopened)
	}
	if screen.Query != "parent query" || len(screen.Results.Books) != len(parentBooks) ||
		&screen.Results.Books[0] != &parentBooks[0] || !errors.Is(screen.OpenErr, parentOpenErr) {
		t.Fatalf("stale callback mutated old parent screen: %+v", screen)
	}
}
