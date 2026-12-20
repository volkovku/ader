# Library search screen

## 1. Context and assumptions

Enter on a registered directory library opens a centered modal occupying three quarters of the terminal width and height over the reader. A short search pane has the search modes embedded in its top border. A separate results pane fills the rest of the modal. The selected registry entry identifies one directory source for the lifetime of the screen.

[INPX directory libraries](library-inpx.md) extends this screen with partial-index warnings and replaces `OpenWithPath` with `OpenWithLocation` so books inside a shared ZIP volume can be reopened independently.

[Library loading](library-loading.md) supersedes the first-query indexing behavior below: opening the screen starts indexing and displays an animated indicator while it runs.

[Sorting library book results](library-result-sort.md) adds explicit result-list focus and a three-choice sort menu. Library book lists start in Author order.

[Author and series group search](library-group-search.md) supersedes the read-only group input, tab, and navigation rules below.

[Library book actions](library-book-actions.md) supersedes direct Enter-to-open on a book result: Enter now opens the action menu.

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
     BooksByAuthor(ctx context.Context, name string) ([]library.Entry, error)
     BooksBySeries(ctx context.Context, name string) ([]library.Entry, error)
     OpenWithPath(ctx context.Context, id library.EntryID) (*book.Book, string, error)
}

type librarySearchResult struct {
    books []library.Entry
    names []string
    err error
}

 type libraryGroupView struct {
     name string
     parentResults librarySearchResult
     parentSelection openList
 }

type libraryScreen struct {
    source libraryScreenSource
    entry library.RegistryEntry
    mode librarySearchMode
    query string
     results librarySearchResult
     openErr error
     selection openList
     group *libraryGroupView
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
 func (s *libraryScreen) openGroup(enqueue func(func()))
 func (s *libraryScreen) closeGroup() bool
func libraryResultLabel(entry library.Entry) string
func (r *reader) openLibraryScreen(g *gocui.Gui) error
func (r *reader) closeLibraryScreen(g *gocui.Gui) error
 func (r *reader) escapeLibraryScreen(g *gocui.Gui) error
func (r *reader) bindLibraryScreen(g *gocui.Gui) error
func (r *reader) drawLibraryScreen(g *gocui.Gui, theme Theme) error
func (r *reader) openLibraryResult(g *gocui.Gui) error
func (r *reader) useBook(path string, b *book.Book) error
```

 The `useBook` method lives in `tui.go` and contains the existing book initialization and journal logic. TUI tests belong in `internal/tui/library_screen_test.go`. Use the source interface and callback queue for deterministic headless tests; `openGroup` takes a non-nil enqueue function, which must queue callbacks for the state-owning thread. Group lookups use the existing library API and introduce no new errors.

## 3. Execution logic and invariants

### Directory search and opening

1. Use the same query normalization, ranking, limit, cancellation, and result ownership as `Directory.Search` for `SearchTitles`. Build a search document with each entry's original offset and key, using only the normalized lowercase metadata title as its text. Omit empty titles. A filename can be shown as a label for an untitled book in the general results, but does not become a title search term.
2. Build the title index from the already scanned entries before publishing a directory snapshot. All indexes publish together and searches read one snapshot. Reuse `buildSearchDocuments` and `cloneEntries`. Blank queries perform no directory I/O. Failed or canceled refreshes keep the last snapshot.
3. `OpenWithPath` performs exactly the existing `Directory.Open` checks for context, source and snapshot key membership. Return the decoded book and its actual absolute path on success. On failure, return a nil book, empty path and the same error `Open` returns today. `Open` delegates to this operation and discards the path.

### Navigation and input

4. Enter in `Libraries` with a selected entry creates one `Directory` for that path. Construction does no filesystem scan. Start in `All` with empty input and results. If there are zero entries, Enter does nothing. If construction fails, use the book-dialog error row and keep the selection. If the terminal is smaller than the screen minimum, keep the book dialog and show `Enlarge the terminal`. A successful transition gives keyboard focus to the search pane synchronously, before gocui can dispatch another key. Preserve the underlying Libraries tab, selection and list origin.
 5. In top-level search results, Esc immediately returns to the book dialog with its Libraries tab and list position intact, deletes both library screen panes and frames, hides the input cursor, and cancels outstanding work. In a group, Esc instead cancels the group lookup, discards the group state and any book-opening error from it, and restores the previous names, selection and scroll origin without another search. The mode and query never change in the group. The next Esc closes the library screen as usual. Shrinking the terminal below the minimum always closes the whole library screen before the existing book-dialog resize rules. Relaunching starts fresh. Reader exit cancels outstanding work.
 6. In top-level results, Tab cycles forward and Shift+Tab cycles backward through `All`, `Authors`, `Series`, `Title`, wrapping at both ends. Retain the query when switching tabs and schedule a search with the new mode. Use the logical result-list focus and shortcuts in [Sorting library book results](library-result-sort.md). In top-level results, printable Unicode, Space and the two Backspace keys edit the query; while a group is open, ignore ordinary editing input and both Tab directions without starting a search. Globally bound printable reader shortcuts (including `?` and narration Space) still go through the library screen and do not activate other reader commands. Ctrl+C retains its existing quit behavior. Up and Down clamp the selection in the active list, and drawing scrolls the list to keep it visible.

### Live results and opening a book

7. Each query edit or mode switch stops the pending timer and cancels the last request, clears old results and any error, and resets result selection and origin. A whitespace-only query leaves the results blank and issues no request. For a nonblank query set pending, arm the 180 ms timer, and capture the mode, original query, source and request context. The first nonblank request lazily builds the source snapshot. Work runs off the GUI event loop. Invoke exactly one source method for the mode. Enqueue only surviving completions through `g.Update`; recheck cancellation on the GUI thread before applying. Stale results never replace the latest request or affect a closed or reopened screen. Only the GUI event loop writes the screen state and touches views.
8. For `All` and `Title` call `FindBooks` with the respective scope and current order and display books under `Books`. For `Authors` call `SearchAuthors` and display names under `Authors`. For `Series` call `SearchSeries` and display names under `Series`. Format all book rows, including those in groups, as described in [Library book result labels](library-result-label.md): `Author 1, Author 2. Series #02. Title`. Sanitize controls at display time, truncate within terminal cell width, and highlight the selected row. Pending searches show `Searching…`. Completed successful nonblank searches with no matches show `No results`. A search error is displayed in the results pane and a later edit or tab switch can retry. A blank query has none of these status messages.
 9. Enter on a completed, error-free author or series search with a selected name calls `openGroup`. Save the parent results and `openList` without copying their contents, clear active results and errors, and start the child with selection and origin zero. Use the exact selected name, not the query. Call `FindBooks` with the corresponding group scope and current order once on the current source, off the GUI thread with a cancellable context and without a debounce. Use the same queue and cancellation checks as in rule 7. Pending renders `Searching…`, an empty successful result renders `No results`, and an error renders the error without selectable books. Display all returned books in the current order without truncating the list.
10. Enter on a selected book from a completed, error-free search or group calls `OpenWithPath` for the selected ID, then `useBook` with that book and its absolute path. Existing reader initialization, prior-book handling and reading-position recovery apply. Keep the screen, selection and current reader book on a failure and display the error below available results; Enter can retry. On success close the entire library screen and the book dialog and return focus to the reader. The library remains in the registry. Enter has no action on a pending result, an errored search or group lookup, or a missing selection.

### Rendering

 11. Use a centered modal rectangle three quarters of the terminal width and three quarters of the terminal height, clamped to the screen minimum, for two distinct frames with the existing theme. The search pane starts at the top of the modal and is three rows high. Put bracketed tabs on the left of its top border and the bracketed registry display label right-aligned on that border when space permits. Highlight the active tab. When the complete tabs cannot fit, show the active tab alone, clipped by terminal cell width. Clip or omit the right label as space requires without overwriting tabs. Use the registry name or its existing `DIR: <path>` fallback. Its single content row holds `Search:` and the query, unchanged in a group. Use `Find:` when needed to preserve input space. Show the cursor at the visible query end only with logical query focus. The bottom border of this pane is independent.
 12. The results pane starts on the next row with its own top border and mode-dependent bracketed title, or `[Books: <name>]` inside a group, sanitizing the group name like other results. The pane fills all remaining rows of the modal. Its bottom border advertises Up/Down, Esc and Enter for all lists, and Tab/Shift+Tab only outside a group. Clip labels or footer hints at narrow widths. Fill the modal rectangle so an underlying book dialog or page cannot overlap it while remaining visible around the modal. Use gocui primitives and theme palette helpers that already serve the book dialog.
 13. App-owned UI messages, tabs, pane headers, hints, and warnings are English. Do not translate or transliterate book or registry metadata, group names, member names, paths, query input, or book text. Existing error propagation remains unchanged.
 14. When a completed top-level All, Title, Authors, or Series list reaches `SearchResultLimit`, add ` Limit: 500` after its bracketed results title, before any INPX warning counts. Retain the `[!] ` prefix when applicable. Include the notice only if the prefix, bracketed title and entire notice fit in the title's available cells; do not clip the notice into an incorrect number. Apply the usual clipping to the rest of the title. The notice reports a display limit, not a total count, and never appears for a group. [Library result count and scroll](library-result-count-scroll.md) replaces this notice with an exact book total for All/Title and group lists and adds the scroll indicator.

## 4. Behavior scenarios

| ID | Given | When | Then |
| --- | --- | --- | --- |
| TC-01 | Some books whose title matches, and others with matching author, series or filename only, plus a typo query | Compare general and title search | Title search returns only qualifying metadata titles with the existing rank and typo behavior. General search still matches metadata fields. |
| TC-02 | A directory with known titles and a metadata read counter | Search with a blank/canceled query, run warm title queries, then refresh with revised metadata | Blank and canceled queries avoid reads. Warm queries reuse one snapshot. Fresh matches appear only after a successful refresh. |
| TC-03 | A known source-qualified entry with a nested path and a foreign entry ID | Invoke `OpenWithPath` for both | A valid result returns the decoded book and absolute path. Foreign/missing IDs follow the same error behavior as `Open`. |
| TC-04 | A manual source stub with identifiable results for all four methods | Exercise each mode and switch in both directions | Each mode calls only the corresponding search and uses the prescribed section title. The query stays the same and tabs wrap. |
| TC-05 | A screen and a controllable source and enqueue port | Edit rapidly, switch mode while a request is running, clear the query, or cancel before applying a queued result | Only the latest eligible result is applied, old work is canceled, blank input dispatches nothing, and all writes occur through enqueue. |
| TC-06 | A screen with book results and then an authors/series result set | Move selection, switch modes, and inspect the selected book and labels | Selection clamps to the available range. A book can be selected only from a completed book result. Untitled books display the filename. Names and errors do not get treated as books. |
| TC-07 | A running TUI with a registry entry pointing at a fixture directory | Enter the screen, type, switch modes, return with Esc, then re-enter and choose a book | Both frames and English tabs render, query and keyboard focus behave as specified, registry selection survives Esc, and opening enters normal reader flow. Verify real geometry and key routing in a terminal in addition to headless behavior. |
 | TC-08 | Completed author and series searches with a non-first selected name distinct from the query; the stub returns 26 ordered books in each case | Open each group, apply its queued result, move through the list and activate a book | Only the matching lookup receives the exact name; the first and last books are selectable in source order and activating a book uses the selected ID and ordinary opening path. |
 | TC-09 | A name result list with nonzero selection and scroll origin | Open a group, edit and switch modes in both directions, move within the book list, then use Esc twice | The query and active mode stay unchanged; the first Esc restores the original names, selected name and origin without a search; the second closes to Libraries. |
 | TC-10 | A group lookup whose completion is queued but not yet applied | Press Esc while pending, open another group, then deliver the stale callback | The first lookup's context is canceled, the old callback cannot change the active list, and only the later result becomes selectable. |
 | TC-11 | Completed group lookups returning no books or an error, and failed/pending/missing name selections | Attempt to open books or enter the invalid name selections, then press Esc from each actual group | No book is opened; empty and error states have no selectable book; invalid name selections start no work; Esc restores the name list in both actual groups. |

## 5. Scope

 The feature covers library selection, the four search modes, visual results, author/series drill-down, and opening matching books. Registry mutations, a manual reindex action, and new display or sorting rules for book metadata are out of scope.
