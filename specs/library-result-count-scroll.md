# Library result count and scroll indicator

## 1. Context and locked assumptions

Extend the [library search screen](library-screen.md): show the total number of matching books in the results title and a vertical scroll indicator in the results list. Book totals replace the `Limit: 500` notice for `All`, `Title`, and group book lists. `Authors` and `Series` name lists keep the existing `Limit: 500` notice and no total, because name relevance search stops early and counting would remove that bound on the largest catalogs. Scroll indicators apply to every list. Sorting, matching, labels, highlights, selection, navigation, and INPX warnings are unchanged.

[Author and series group search](library-group-search.md) uses the same book limit and `shown` indicator as `All` for a nonblank group query; the unfiltered group list remains uncapped.

## 2. Go package layout and contracts

Module `ader`, package `ader/internal/library`. In `internal/library/search_index.go` and `directory.go`:

```go
func (index *searchIndex) searchOrdered(ctx context.Context, query searchQuery, entries []Entry, order BookOrder) ([]int, int, error)
func (index *searchIndex) searchWithOrder(ctx context.Context, query searchQuery, entries []Entry, order BookOrder) ([]int, int, error)
func (directory *Directory) FindBooks(ctx context.Context, text string, scope BookScope, order BookOrder) ([]Entry, int, error)
```

The extra `int` is the total number of matches. For a custom book order it is the exact count of eligible documents found during the full scan. For `BookOrderSource` it is the retained count, not the true total, because the relevance scan stops early; legacy `Search`, `SearchTitles`, `BooksByAuthor` and `BooksBySeries` still return `([]Entry, error)` and discard it. For group scopes it is `len(offsets)`. `search(ctx, query) ([]int, error)` keeps its signature and discards the total. `SearchResultLimit` and the `Library` interface are unchanged. Update `internal/library/book_order_test.go` and other callers that name `FindBooks`/`searchOrdered` directly. New tests belong in `internal/library/book_order_test.go`.

Package `ader/internal/tui`. In `internal/tui/library_screen.go`:

```go
type libraryScreenSource interface {
	FindBooks(ctx context.Context, text string, scope library.BookScope, order library.BookOrder) ([]library.Entry, int, error)
	// …existing methods unchanged…
}

// Add to librarySearchResult:
// total int // Exact match count for book lists; zero for name lists.

func libraryResultsTitle(s *libraryScreen, cells int) string
func drawLibraryResults(view *gocui.View, s *libraryScreen, accent gocui.Attribute)
func drawLibraryResultsScrollbar(rows, top, count int) []string
```

`drawLibraryResultsScrollbar` returns one cell string per visible row, each a single rune (`░`, `▓`, or empty) already wrapped for the pane. Add behavior tests in `internal/tui/library_count_scroll_test.go`; migrate existing title expectations and the real-GUI terminal fixture for the new book-count text.

## 3. Execution logic and invariants

### Total count

1. In `searchWithOrder`'s custom-order path, count every candidate that passes the exact distinct-occurrence feasibility check, regardless of whether it is retained by `keepBestSearchResult`. The retained slice still holds at most `SearchResultLimit` entries; the count is a plain integer incremented per feasible document and never participates in ranking or the early-stop decision. Check context inside the same candidate loop as before; cancellation returns no partial offsets and no count.
2. `BookOrderSource` relevance keeps its early stop and returns `len(retained)` as the total. Group scopes (`BookScopeAuthor`, `BookScopeSeries`) return the full group size as the total; group membership and ordering are unchanged. `FindBooks` propagates the total through `searchOrdered`; name lookups and name searches do not need one.

### Title text

3. For a top-level book list (not a group) with results, the title is `[Books] <total>`. When `total > len(books)` (the list is capped), append ` · <len(books)> shown`. For a group the title is `[Books: <name>] <len(books)>` with no "shown". For zero book results the title stays `[Books]` and the body already renders `No results`. `Authors` and `Series` titles keep the existing ` Limit: 500` rule and never show a total. The INPX `[!] ` prefix and ` INPX: …` suffix are preserved and appear after the count.
4. Include the count text only when the prefix, bracketed title, entire count text (number plus any ` · N shown`) and INPX suffix fit within `cells`; otherwise omit the count text entirely, never a truncated number. The ` Limit: 500` notice for name lists keeps its existing whole-notice fit rule.

### Scroll indicator

5. When `count > visible` for the active completed list, render a one-cell vertical scrollbar in the rightmost content column of the results pane, using `░` for the track and `▓` for the thumb. `thumbHeight = max(1, visible*visible/count)` (integer). With `maxTop = count - visible`, `thumbTop = top * (visible - thumbHeight) / maxTop`. Row `r` in `[0, visible)` is the thumb when `thumbTop <= r < thumbTop+thumbHeight`, else the track. Use the pane's normal foreground, not the match accent, and never repaint the selection or a match span.
6. Render no scrollbar when the list fits (`count <= visible`), while loading, pending, errored, empty, or showing only a status message. The scrollbar uses the same `top` the list already computes and must not change that origin, the per-row clip width, selection highlight, or the number of visible rows. Wide, combining and surrogate-unsafe cells are not introduced by the indicator; the indicator column is plain ASCII. It applies equally to book and name lists and to groups.

## 4. Behavior scenarios

| ID | Package | Given / When / Then |
| --- | --- | --- |
| TC-01 | library | A fixture with exactly 12 matches, then one with 502 matches, and a group with 503 books. Call `FindBooks` in `All` and `Title` with `BookOrderAuthor` and `BookOrderSeries`, and group scopes. | Totals are 12 and 502; retained slices have 12 and 500 entries; group total is 503 with 503 entries. The 502nd and 503rd matches that are outside the relevance results still count. |
| TC-02 | library | A canceled context during the custom-order scan and during a group build, plus a source-order query. | Custom and group paths return no partial offsets and no count on cancellation; source-order total equals the retained count and legacy `Search`/`SearchTitles`/`BooksByAuthor`/`BooksBySeries` signatures still compile and behave. |
| TC-03 | tui | Book results with totals 12, 500 and 502, a group with 503 books, name lists with 499 and 500 names, and an INPX warning. Render titles at roomy and narrow widths. | Books show `[Books] 12`, `[Books] 500`, `[Books] 502 · 500 shown`, group shows `[Books: <name>] 503`, names show the existing title and `Limit: 500` only when capped; a pane one cell too narrow omits the count rather than showing a false number; INPX `[!] `/suffix remain. |
| TC-04 | tui | Lists of 1, 20, and 500 rows drawn at heights that fit and do not fit; a group that fits; an empty result. | The scrollbar appears only when the list is longer than the pane; thumb height and position track the list's `top` and `visible` with a 1-cell minimum; it is absent for a fitting or empty list and for loading/error states; book rows keep their clip width and match highlights, and the selected row stays reverse. |
| TC-05 | tui | A stale async reply after the query changed, and a result whose total was computed on a canceled request. | The old total and old list cannot overwrite the active results; the screen keeps the current query, order, selection, and scrollbar consistent with the visible list. |

Use a temporary INPX in a real terminal to verify the book count text, the `· 500 shown` hint, an author/series group total, the `Limit: 500` name notice, and a working scrollbar across a deep list. Do not index the user's full catalog.

## 5. Out of scope

Total counts for author/series name lists (which would remove the relevance early stop), pagination, changing the 500 cap, persistent sort/count preferences, and highlighting or styling changes beyond the two new indicators.
