# Library search screen

## 1. Context and assumptions

Enter on a registered directory library opens a centered modal occupying three quarters of the terminal width and height over the reader. A short search pane has the search modes embedded in its top border. A separate results pane fills the rest of the modal. The selected registry entry identifies one directory source for the lifetime of the screen.

## 2. Go contracts

In module `ader`, package `ader/internal/library`, extend `Library` and implement the new search on `*Directory`. Add a directory-specific operation to support opening a result with its original path for the reading journal.

```go
// Add to Library and implement on *Directory.
SearchTitles(ctx context.Context, query string) ([]Entry, error)

func (directory *Directory) OpenWithPath(ctx context.Context, id EntryID) (*book.Book, string, error)
```

In `internal/library/directory.go` add `titles *searchIndex` to `directoryIndex`. In `internal/library/search_index.go` add `func buildTitleSearchIndex(ctx context.Context, entries []Entry) (*searchIndex, error)`. Put catalog tests in `internal/library/title_search_test.go`.

In `ader/internal/tui` add `libraryScreen *libraryScreen` to `reader` in `tui.go`. Define these contracts in `internal/tui/library_screen.go`. Imports include `ader/internal/book`, `ader/internal/library`, and `github.com/jroimartin/gocui`.

```go
const (
    librarySearchView = "library-search"
    libraryResultsView = "library-results"
    librarySearchDelay = 180 * time.Millisecond
    libraryScreenMinWidth = 12
    libraryScreenMinHeight = 7
)

type librarySearchMode int

const (
    librarySearchAll librarySearchMode = iota
    librarySearchAuthors
    librarySearchSeries
    librarySearchTitles
    librarySearchModeCount
)

type libraryScreenSource interface {
    Search(ctx context.Context, query string) ([]library.Entry, error)
    SearchAuthors(ctx context.Context, query string) ([]string, error)
    SearchSeries(ctx context.Context, query string) ([]string, error)
    SearchTitles(ctx context.Context, query string) ([]library.Entry, error)
    OpenWithPath(ctx context.Context, id library.EntryID) (*book.Book, string, error)
}

type librarySearchResult struct {
    books []library.Entry
    names []string
    err error
}

type libraryScreen struct {
    source libraryScreenSource
    entry library.RegistryEntry
    mode librarySearchMode
    query string
    results librarySearchResult
    selection openList
    pending bool
    timer *time.Timer
    cancel context.CancelFunc
}

func searchLibrary(ctx context.Context, source libraryScreenSource, mode librarySearchMode, query string) librarySearchResult
func (mode librarySearchMode) sectionTitle() string
func (s *libraryScreen) edit(key gocui.Key, ch rune) bool
func (s *libraryScreen) switchMode(step int)
func (s *libraryScreen) scheduleSearch(enqueue func(func()))
func (s *libraryScreen) cancelSearch()
func (s *libraryScreen) move(step int)
func (s *libraryScreen) selectedBook() (library.Entry, bool)
func libraryResultLabel(entry library.Entry) string
func (r *reader) openLibraryScreen(g *gocui.Gui) error
func (r *reader) closeLibraryScreen(g *gocui.Gui) error
func (r *reader) bindLibraryScreen(g *gocui.Gui) error
func (r *reader) drawLibraryScreen(g *gocui.Gui, theme Theme) error
func (r *reader) openLibraryResult(g *gocui.Gui) error
func (r *reader) useBook(path string, b *book.Book) error
```

The `useBook` method lives in `tui.go` and contains the existing book initialization and journal logic. TUI tests belong in `internal/tui/library_screen_test.go`. Use the source interface and callback queue for deterministic headless tests.

## 3. Execution logic and invariants

### Directory search and opening

1. Use the same query normalization, ranking, limit, cancellation, and result ownership as `Directory.Search` for `SearchTitles`. Build a search document with each entry's original offset and key, using only the normalized lowercase metadata title as its text. Omit empty titles. A filename can be shown as a label for an untitled book in the general results, but does not become a title search term.
2. Build the title index from the already scanned entries before publishing a directory snapshot. All indexes publish together and searches read one snapshot. Reuse `buildSearchDocuments` and `cloneEntries`. Blank queries perform no directory I/O. Failed or canceled refreshes keep the last snapshot.
3. `OpenWithPath` performs exactly the existing `Directory.Open` checks for context, source and snapshot key membership. Return the decoded book and its actual absolute path on success. On failure, return a nil book, empty path and the same error `Open` returns today. `Open` delegates to this operation and discards the path.

### Navigation and input

4. Enter in `Libraries` with a selected entry creates one `Directory` for that path. Construction does no filesystem scan. Start in `Общий` with empty input and results. If there are zero entries, Enter does nothing. If construction fails, use the book-dialog error row and keep the selection. If the terminal is smaller than the screen minimum, keep the book dialog and show `Увеличьте размер терминала`. A successful transition gives keyboard focus to the search pane synchronously, before gocui can dispatch another key. Preserve the underlying Libraries tab, selection and list origin.
5. Esc returns immediately to the existing book dialog with its Libraries tab and list position intact, deletes both library screen panes and frames, hides the input cursor, and cancels outstanding search work. When the terminal becomes smaller than the screen minimum, use this same close behavior before the existing book-dialog resize rules. Relaunching the screen starts with fresh state. Reader exit cancels outstanding work.
6. Tab cycles forward and Shift+Tab cycles backward through `Общий`, `Авторы`, `Серии`, `Название`, wrapping at both ends. Retain the query when switching tabs and schedule a search with the new mode. The search pane owns focus throughout. Printable Unicode, the editor's Space key and its two Backspace keys append text or remove the last rune. Route globally bound printable reader shortcuts (including `?` and narration Space) to the search field while the screen is active; they do not activate other reader commands. Ctrl+C retains its existing quit behavior. Up and Down clamp the result selection, and drawing scrolls the list to keep it visible. Other navigation keys have no action in this screen.

### Live results and opening a book

7. Each query edit or mode switch stops the pending timer and cancels the last request, clears old results and any error, and resets result selection and origin. A whitespace-only query leaves the results blank and issues no request. For a nonblank query set pending, arm the 180 ms timer, and capture the mode, original query, source and request context. The first nonblank request lazily builds the source snapshot. Work runs off the GUI event loop. Invoke exactly one source method for the mode. Enqueue only surviving completions through `g.Update`; recheck cancellation on the GUI thread before applying. Stale results never replace the latest request or affect a closed or reopened screen. Only the GUI event loop writes the screen state and touches views.
8. For `Общий` call `Search` and display books under `Книги`. For `Авторы` call `SearchAuthors` and display names under `Авторы`. For `Серии` call `SearchSeries` and display names under `Серии`. For `Название` call `SearchTitles` and display books under `Книги`. Keep source ranking. A book label is metadata title, or `filepath.Base(filepath.FromSlash(entry.ID.Key))` if title is empty, followed by ` · ` and comma-separated metadata authors if present. Sanitize controls at display time, truncate within terminal cell width, and highlight the selected row. Pending searches show `Поиск…`. Completed successful nonblank searches with no matches show `Ничего не найдено`. A search error is displayed in the results pane and a later edit or tab switch can retry. A blank query has none of these status messages.
9. Enter opens only the currently selected book from a completed current result. Enter is a no-op on name lists, missing selection and pending searches. Call `OpenWithPath` for the selected ID, then `useBook` with that book and its absolute path. Existing reader initialization, prior-book handling and reading-position recovery apply. Keep the screen, selection and current reader book on a failure and display the error below available results. On success close the library screen and the book dialog and return focus to the reader. The library remains in the registry.

### Rendering

10. Use a centered modal rectangle three quarters of the terminal width and three quarters of the terminal height, clamped to the screen minimum, for two distinct frames with the existing theme. The search pane starts at the top of the modal and is three rows high. Put bracketed tabs on the left of its top border and the bracketed registry display label right-aligned on that border when space permits. Highlight the active tab. When the complete tabs cannot fit, show the active tab alone, clipped by terminal cell width. Clip or omit the right label as space requires without overwriting tabs. Use the registry name or its existing `DIR: <path>` fallback. Its single content row holds `Поиск:` and the highlighted query field, using a distinct background through all remaining field cells with a terminal cursor at the visible query end. Abbreviate the label when needed to preserve input space. The bottom border of this pane is independent.
11. The results pane starts on the next row with its own top border and mode-dependent bracketed title. It uses all remaining rows of the modal and its bottom border advertises Tab/Shift+Tab, Up/Down, Esc, and Enter only for book modes. Clip labels or footer hints at narrow widths. Fill the modal rectangle so an underlying book dialog or page cannot overlap it while remaining visible around the modal. Use gocui primitives and theme palette helpers that already serve the book dialog.

## 4. Behavior scenarios

| ID | Given | When | Then |
| --- | --- | --- | --- |
| TC-01 | Some books whose title matches, and others with matching author, series or filename only, plus a typo query | Compare general and title search | Title search returns only qualifying metadata titles with the existing rank and typo behavior. General search still matches metadata fields. |
| TC-02 | A directory with known titles and a metadata read counter | Search with a blank/canceled query, run warm title queries, then refresh with revised metadata | Blank and canceled queries avoid reads. Warm queries reuse one snapshot. Fresh matches appear only after a successful refresh. |
| TC-03 | A known source-qualified entry with a nested path and a foreign entry ID | Invoke `OpenWithPath` for both | A valid result returns the decoded book and absolute path. Foreign/missing IDs follow the same error behavior as `Open`. |
| TC-04 | A manual source stub with identifiable results for all four methods | Exercise each mode and switch in both directions | Each mode calls only the corresponding search and uses the prescribed section title. The query stays the same and tabs wrap. |
| TC-05 | A screen and a controllable source and enqueue port | Edit rapidly, switch mode while a request is running, clear the query, or cancel before applying a queued result | Only the latest eligible result is applied, old work is canceled, blank input dispatches nothing, and all writes occur through enqueue. |
| TC-06 | A screen with book results and then an authors/series result set | Move selection, switch modes, and inspect the selected book and labels | Selection clamps to the available range. A book can be selected only from a completed book result. Untitled books display the filename. Names and errors do not get treated as books. |
| TC-07 | A running TUI with a registry entry pointing at a fixture directory | Enter the screen, type, switch modes, return with Esc, then re-enter and choose a book | Both frames and embedded tabs render, query and keyboard focus behave as specified, registry selection survives Esc, and opening enters normal reader flow. Verify real geometry and key routing in a terminal in addition to headless behavior. |

## 5. Scope

The feature covers library selection, the four search modes, visual results, and opening matching books. Author/series drill-down, registry mutations from the screen, and a manual reindex action are outside this TUI feature.
