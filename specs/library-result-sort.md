# Sorting library book results

## 1. Context and locked assumptions

Provide a centered sort menu on the [library search screen](library-screen.md). The sort choice affects book rows in All, Title, and book lists opened from Authors or Series. It does not sort the author/series name lists or change [word matching](library-word-search.md), book labels, registry behavior, or catalog import. In All and Title, each available sort ranks **all matching books before the 500-result limit**. Authors and Series also return up to 500 names, still in relevance order. In groups the chosen order applies to the whole group without a limit. A newly opened library screen always starts with Author order; a different choice lasts only until that screen closes. There is no source-order choice in the UI.

[Author and series group search](library-group-search.md) replaces the group-only focus shortcuts below with the `All` search shortcuts and restores the parent sort order on return.

## 2. Package layout and contracts

Module `ader`, package `ader/internal/library`. Add these declarations to `internal/library/contracts.go` and the implementation in `directory.go`, `name_index.go`, `search_index.go`, and `book_order.go` as appropriate:

```go
type BookOrder uint8

const (
    BookOrderSource BookOrder = iota
    BookOrderAuthor
    BookOrderSeries
    BookOrderTitle
)

type BookScope uint8

const (
    BookScopeAll BookScope = iota
    BookScopeTitle
    BookScopeAuthor
    BookScopeSeries
)

const SearchResultLimit = 500

func (directory *Directory) FindBooks(ctx context.Context, text string, scope BookScope, order BookOrder) ([]Entry, error)
func (index *searchIndex) searchOrdered(ctx context.Context, query searchQuery, entries []Entry, order BookOrder) ([]int, error)

// Keep a max heap ordered by compare, with the worst entry at index zero.
func keepBestSearchResult[T any](results []T, candidate T, compare func(T, T) int) []T
```

`BookScopeAll` and `BookScopeTitle` take raw query text; the other scopes take an exact group name. The method takes a non-nil context and one of the declared scopes and orders; use the existing errors. Do not change `Library`, `Directory.Search`, `SearchTitles`, `BooksByAuthor`, `BooksBySeries`, or the name searches. The four existing book methods delegate to `FindBooks` with the corresponding scope and default order. Use the existing relevance entry point `search` for name callers; it and `searchOrdered` share one matching engine. Library tests belong in `internal/library/book_order_test.go`.

Package `ader/internal/tui`. Replace the four book-selection methods of `libraryScreenSource` with `FindBooks(ctx context.Context, text string, scope library.BookScope, order library.BookOrder) ([]library.Entry, error)`. Keep its name queries, status and open methods. In `internal/tui/library_screen.go` and `library_sort.go`:

```go
const (
    librarySortView    = "library-sort"
    libraryDefaultOrder = library.BookOrderAuthor
)

type librarySortMenu struct {
    selected library.BookOrder
}

// Add to libraryScreen:
// order          library.BookOrder
// resultsFocused bool
// sortMenu       *librarySortMenu

func searchLibrary(ctx context.Context, source libraryScreenSource, mode librarySearchMode, query string, order library.BookOrder) librarySearchResult
func (s *libraryScreen) requestSearch(delay time.Duration, keep library.EntryID, enqueue func(func()))
func (s *libraryScreen) applySortOrder(order library.BookOrder, enqueue func(func()))
func (r *reader) librarySortShortcut(g *gocui.Gui) error
func (r *reader) librarySearchShortcut(g *gocui.Gui) error
func (r *reader) bindLibrarySort(g *gocui.Gui) error
func (r *reader) closeLibrarySort(g *gocui.Gui, apply bool) error
func (r *reader) drawLibrarySort(g *gocui.Gui, theme Theme) error
```

The `resultsFocused` flag selects the logical results target under the existing `librarySearchView` keybindings. The menu takes actual gocui focus. Use `bindLibraryScreen` and its existing callers; `Run`'s global narration shortcut must not also handle or forward `s` when a library screen is active. Tests belong in `internal/tui/library_sort_test.go`; migrate old test-only search doubles and direct calls to the new port without changing their behavior assertions.

## 3. Execution logic and invariants

### Sort keys and result membership

1. Normalize string keys by trimming/collapsing Unicode whitespace and lowercasing; compare lexically, without changing displayed metadata. For author comparison use the ordered list of nonblank author names joined with `, `. A missing value sorts last at every string key. Compare the number using `book.SeriesNumber.Compare`, including decimal/hierarchical positions and missing last. Use actual metadata, not displayed zero padding or filename fallback. Break any final tie by the opaque entry key in ascending lexical order.

| Order | Keys, from first to last |
| --- | --- |
| `BookOrderAuthor` | Author, series, series number, title |
| `BookOrderSeries` | Series, author, series number, title |
| `BookOrderTitle` | Title, author, series, series number |

2. Parse search text and acquire the existing snapshot as before, still doing no lazy indexing for empty/no-token queries. For All and Title use the existing token index, scope, and full eligibility rules. Retain `BookOrderSource` for relevance search and its safe early stop; do not send it for book lists in the GUI. For Author, Series and Title orders, visit all matching candidates without a relevance cutoff. Compute only eligibility when order is by metadata. Use the same `SearchResultLimit` (500) for book query scopes and both name searches; names and source-ordered book queries retain their existing relevance comparison. Retain at most 500 candidates in a bounded worst-first heap, replacing the root only with a strictly better candidate once full, in logarithmic time rather than shifting a growing result slice. In source order, the current early-stop proof applies to the worst retained candidate at the root. When scanning is done, sort only the retained candidates in their original comparator order before materializing the results. Compute normalized keys once per examined book, not inside each comparison. Clone only the returned entries from the same immutable snapshot. Check cancellation throughout candidate discovery and before and after the final bounded sort and materialization; return no partial results.
3. For a group use the existing exact normalized key lookup. The existing Go API retains its source order; for the GUI, sort entries from that same complete group on the worker by the current choice, never mutating published offsets, author slices or other snapshot data. Do not apply the search result limit to groups. Error paths remain unchanged.

### Input, menu and update lifecycle

4. In General/Title, initial focus stays in the query and printable input is unchanged. With at least one selectable book, Down from query focus transfers focus to the currently selected book without moving past it. Further Up/Down in the list clamp as before. In a group the book list has logical focus when entered; name result lists keep old behavior. Show the terminal cursor only while the query can be edited and has focus. `/` from book list focus restores query focus; from an open group it first exits the group, restoring its saved name results. In the query itself `/` is ordinary input. Other printable editing input in top-level book lists, and Backspace, transfer focus back to the query and edit it as before; Tab or Shift+Tab between search modes return focus to the query. In groups the query is still frozen. Esc outside the menu keeps the current group/library dismissal behavior.
5. Lowercase unmodified `s`, when a book list has focus and at least one selectable completed result, opens the menu. In the top-level query or name lists it is literal text, even when narration is available. If a logically focused book list is pending or empty, do not open the menu or change its query on `s`. Elsewhere keep the existing narration behavior. Route `s` only once; gocui can dispatch both global and view handlers for a single key. On open, initialize the highlighted row from the applied `BookOrder`, draw the modal and give it actual focus synchronously before another key can dispatch. Hide the cursor. Up/Down clamp the menu selection. Enter applies the highlighted option and closes; Esc closes without applying or re-querying. Other keys must not edit the underlying query, switch tabs, or trigger narration or reader actions while the modal has focus; Ctrl+C still quits.
6. Use a single centered dialog pane and the active theme, positioned relative to the terminal, not the result content origin. Use width `min(34, terminalWidth)` and height 5 (three rows plus frame), title `[Sort by]`, exactly `Author`, `Series`, `Title` in that order, and a footer with Enter/Esc. The rows map to `BookOrderAuthor` through `BookOrderTitle`; both navigation ends clamp within that range. Clip by cell width and highlight only the navigated row using the existing pane helpers. Redraw it above the library views on resize; if the library closes under its existing minimum, remove both sort views as part of closure. Advertise the `s` shortcut in focused book lists and Down to focus the list from an editable query when books are available; leave name-list hints unchanged.
7. On opening then canceling the menu, or applying the already-active option, do not re-request results or change selection, origin, query, or order. On a changed option set the screen-wide order, cancel old work, and immediately request the same current text or exact group using that order. This uses the existing GUI enqueue and pending/error paths; do not debounce the explicit sort action. When the still-active operation completes, select the same `EntryID` if it is in the new list, else select the first row (zero in an empty list). Do not carry this preservation into later normal query edits. If the operation is canceled, a stale completion cannot change the active list, focus, order, or reopened screen. The modal closes before any new key hits the old UI. Query/mode transitions retain normal debouncing, initial indexes and error rules, capturing the current applied order for future book results. Choosing an order in a group changes future book lists until the library closes; name results are unaffected.

## 4. Behavior scenarios

| ID | Package | Given / When / Then |
| --- | --- | --- |
| TC-01 | library | Books whose author, series, title, and number columns deliberately disagree. Run each custom order repeatedly. The primary and secondary key chains match the table; numeric 2 precedes 10, blank fields sort last, case/whitespace normalize, and identical metadata breaks ties by entry key. |
| TC-02 | library | More than 500 All and Title matches, including an eligible late typo hit whose custom key ranks first and a nonmatch with an earlier custom key. Apply custom order and restore source relevance. The late eligible book enters the first 500 despite not appearing in the relevance list; the nonmatch stays out and relevance results are unchanged. Title-only matching stays scoped to titles. |
| TC-03 | library | Author and series groups with more than 500 books and source ordering that differs from custom. Apply a sort, restore source order, then run canceled and no-token searches. The group is never limited, membership is unchanged, source order is restored, and existing ownership, cancellation and no-lazy-index rules apply. |
| TC-04 | tui | A book search with names containing `s` and a populated list. Type `s`, enter list focus, open menu, move highlight, cancel, reopen and commit. Check query/list focus, center, initial current sort, cursor, chosen sort, no underlying changes on cancel, and no global shortcut leakage. |
| TC-05 | tui | A controlled async source, existing selected book, two candidate sorted lists with and without that book, pending updates, and both group/name states. Apply and reapply orders, edit the query, switch modes, return from a group or close the screen. Sort calls use the intended book scope and order; selected ID survives only when still present; stale responses cannot win; names never sort; a reopened screen starts in Author order. |
| TC-06 | tui | A fresh library and a query with more than 500 matches, including a book ordered first by author but outside the Go API's relevance results. The first UI query uses Author without opening the menu. The English menu has exactly three rows; Up clamps at Author and Down at Title. Choosing another order takes effect until closing; reopening returns to Author. |
| TC-07 | tui | Completed All, Title, Authors and Series results with 499 or 500 rows; book groups with 500 or more rows and a capped query with INPX warnings. At the limit all four top-level panes show `Limit: 500` in their results title when it fits, preserving the INPX status. The indicator describes the limit, not the total number of matches. It is absent below the limit, while searching or errored, and for group book lists. A pane one or two cells too narrow omits the notice instead of displaying a false number. |

Use a temporary INPX in a real terminal and verify the result indicator and navigation beyond the former 25-row limit, for books and author/series names. Keep the existing terminal checks for Author default, each sort, menu input and Escape. Include a book selected from beyond the relevance cutoff and foreign-language metadata displayed unchanged. Do not index the user's full catalog for testing.

## 5. Out of scope

Permanent sort preferences, pagination, sorting names, changing search relevance or typo rules, multi-series metadata, and new presentation formats for book rows.
