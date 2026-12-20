# Library search empty state

## 1. Context and locked assumptions

After successful library indexing, show the full indexed book count and English search and navigation guidance in the center of the results pane whenever the top-level search field is blank. The input stays active above it. This supersedes the blank pane after indexing in [Library loading](library-loading.md) and for blank queries in [Library screen](library-screen.md). The same behavior applies to ordinary directories and fresh or reused INPX indexes.

## 2. Go package layout, data contracts and interfaces

Module `ader`, package `ader/internal/tui`. In `internal/tui/library_screen.go`, add `indexStatus library.IndexStatus` to `libraryScreen` and the private entry point:

```go
func drawLibrarySearchGuide(view *gocui.View, columns, rows, bookCount int)
```

Keep `startIndex`, `drawLibraryResults`, all interfaces, and all keybindings unchanged. Use `libraryScreenSource.Status()` and its existing `Indexed` and `BookCount` fields. No new errors or dependencies. Update the superseded loading scenario in `internal/tui/library_loading_test.go`, add headless coverage in `internal/tui/library_search_empty_state_test.go`, and extend `internal/tui/library_loading_realgui_linux_test.go` for PTY coverage. Only QA edits tests.

## 3. Execution logic and invariants

1. Reset the screen's saved index status when starting indexing. After a successful completion is validated as active and before scheduling the existing search, capture `s.source.Status()` once on the GUI-owning thread if the source is non-nil. A failed, canceled, or stale completion cannot publish the guide. Do not query the source for status on redraw. The index snapshot count is independent of the search results, their current mode, display cap, and selection. Do not change the result title, footer, or when INPX warnings are displayed.
2. In `drawLibraryResults`, preserve loading, pending, result-list, error, and `No results` behavior. Use the guide only in their fallback branch for a top-level screen with `strings.TrimSpace(s.query) == ""` and a saved status with `Indexed == true`. A top-level blank query does not request results. The guide reappears upon clearing a query or switching between All, Authors, Series and Title with blank input. It never replaces an unfiltered author or series list, or the `No results` state for an empty group or a nonblank query. Do not change focus, cursor, selection, key dispatch, or the minimum screen size.
3. Draw each of the following lines in the normal results-pane colors. Use the exact decimal number of indexed books with no grouping separators; use singular only at one. Use the navigation lines in the order shown (they document existing shortcuts only):

   ```text
   124 books in this library
   Type in the field above to search.

   Tab / Shift+Tab: Switch search tabs
   Up / Down: Move through results
   Enter: Open a group or the book menu
   Esc: Go back
   /: Return to search from the book list
   s: Sort books when the list is focused
   ```

4. At each draw, use the actual pane interior dimensions. If either is nonpositive, write nothing. Prefer the full count line, then `N book`/`N books`, then just the exact digits if necessary. If even the digits do not fit, omit the count rather than truncating it. Use `Type above` if the full search prompt does not fit; clip this fallback if even it does not fit (the supported minimum fits it). Always reserve a row for the search prompt; show the count before it if there is another row. Ignore navigation lines that do not fit the width, then take as many of the remaining lines, in order, as fit in the remaining rows. Add a blank separator between the prompt and the hints only if there is at least one hint and all width-fitting hints plus the separator fit. Center the whole visible block vertically at `(rows - blockHeight) / 2`; center each line at `(columns - lineWidth) / 2`. Coordinates are zero-based, integer division rounds toward the top and left. The text is ASCII, so byte length equals terminal cell width. Resize recalculates both offsets without reading or changing search state.

## 4. Behavior scenarios

| ID | Go test | Given / When / Then |
| --- | --- | --- |
| TC-01 | `TestLibraryLoadingBlankQueryShowsSearchGuide` | Complete a controlled index with blank or whitespace-only input and a published status (including zero, one, and more than 500 indexed titles). The spinner disappears and the pane renders the exact count and prompt; no search is scheduled. Preserve cancellation and stale tick checks of the replaced `TestTC03_LibraryLoadingBlankQuerySuccessLeavesPaneBlank` scenario. |
| TC-02 | `TestLibrarySearchGuideStateTransitions` | Draw an indexed screen in each tab with blank input; simulate editing, no matches, and clearing. A trimmed-blank query shows the guide, a nonblank pending query shows `Searching…`, an unmatched query shows `No results`, and clearing restores the same library count. Index/search errors outrank the guide, and both populated and empty unfiltered groups show their ordinary content. An unindexed screen does not show a count. |
| TC-03 | `TestLibrarySearchGuideLayout` | Draw the guide to gocui views with normal odd/even interiors, constrained height, constrained width, and the 10-by-2 minimum. Verify per-line and block centering, hint order and omission, and compact prompt/count without partial shortcuts or a truncated number. |
| TC-04 | `TestLibraryLoadingRealGUIEntryReentry` | In a real gocui PTY with the existing temporary one-book directory, observe the loading indicator, completion, and re-entry. Verify the centered singular count and search prompt after loading (and cursor focus as before). Type an unmatched query and clear it; verify `No results` is replaced again by the guide. Do not index a user's library. |

## 5. Out of scope

Changes to catalog indexing, matching, sort order, result selection, tab handling, group browsing, keybindings, footer hints, and library or reader layout.
