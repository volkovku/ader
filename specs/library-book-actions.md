# Library book actions

## 1. Context and locked assumptions

Enter on a selected book in a library result opens an action menu instead of opening the book immediately. The rule applies to All, Title, and book lists within an author or series; Enter on a name still opens that group directly. A menu destination opens the same single group tab as entering a name: the search field starts empty, the book list starts unfiltered, and subsequent typing filters the group's books. Esc returns to the exact originating list, including when it is itself a group.

This supersedes direct Enter-to-open for books in [Library screen](library-screen.md) and extends the return stack in [Author and series group search](library-group-search.md). It does not change library lookup or search contracts.

## 2. Go package layout and contracts

Module `ader`, package `ader/internal/tui`. In `internal/tui/library_screen.go`, add `bookMenu *libraryBookMenu` to `libraryScreen`. Add `parentGroup *libraryGroupView` and `parentOpenErr error` to `libraryGroupView`. Keep existing signatures, including `openLibraryResult`, `openGroup` and `closeGroup`; add the shared group entry point:

```go
func (s *libraryScreen) enterGroup(name string, scope library.BookScope, enqueue func(func()))
```

Add `internal/tui/library_book_menu.go` with these private contracts (imports: `context`, `ader/internal/library`, `github.com/jroimartin/gocui`):

```go
const libraryBookMenuView = "library-book-menu"

type libraryBookDestination struct {
    name  string
    scope library.BookScope
}

type libraryBookMenu struct {
    entryID      library.EntryID
    destinations []libraryBookDestination
    selection    openList
}

func newLibraryBookMenu(entry library.Entry) *libraryBookMenu
func (r *reader) bindLibraryBookMenu(g *gocui.Gui) error
func (r *reader) drawLibraryBookMenu(g *gocui.Gui, theme Theme) error
func (r *reader) finishLibraryBookMenu(g *gocui.Gui, apply bool) error
func (r *reader) openLibraryBook(ctx context.Context, g *gocui.Gui, id library.EntryID) error
```

`selection.selected` is zero for `Open book` and one-based for destinations; `selection.top` is a zero-based origin into `destinations`. Use `libraryScreenSource`, including `OpenWithLocation`, as the existing I/O port, and `libraryEnqueue` for asynchronous GUI updates. There is no new error type. Production edits are confined to `library_screen.go`, `library_book_menu.go`, and `library_sort.go`; tests go in `library_book_menu_test.go` and `library_book_menu_realgui_linux_test.go`, with existing tests in `internal/tui` updated where they activated a book with just one Enter.

## 3. Execution logic and invariants

1. In `openLibraryResult`, do nothing with no screen or source, or while either library menu is open. In a top-level name tab, continue to use `openGroup` with its existing selection checks. Otherwise require a selected book under the existing `selectedBook` conditions: no indexing, index failure, pending result, search error, or missing selection. Logical input focus does not disable Enter, as before. Snapshot the selected book's ID and destinations; do not open the book or issue a lookup yet. Set the menu and immediately draw it for a live GUI. If drawing fails, clear the menu, clean up its panes, and return the GUI error.
2. The first item is `Open book`. For each metadata author in order, normalize whitespace by joining `strings.Fields` with a single space; skip an empty name or a lowercase normalized key already seen in this author list. Retain the first spelling, and add an author destination labelled `Go to <name>`. Append one series destination with the same label pattern if the whitespace-normalized series name is not empty. Authors and series are different scopes even when named identically. Display with the existing library text sanitization and cell-width clipping; display truncation must not change the lookup key. With no destinations there is only `Open book`, with no divider.
3. Bind Up, Down, Enter and Esc to the book menu's own gocui view, using `gocui.ModNone`. Up and Down clamp at either end without wrapping. Enter applies the highlighted option and Esc dismisses it without action; `escapeLibraryScreen` also dismisses the book menu before attempting any group or screen exit. While the menu is active, suppress other actions, including keyboard edits and global printable reader shortcuts, sort and search shortcuts, and tab switching. Ctrl+C retains its existing quit behavior. Logical focus in the underlying list is unchanged by opening and dismissing the menu. A nil GUI allows headless activation and selection and does not create, delete, or focus views.
4. Draw the menu as a centered `dialogPane` using the active theme, layered above the search and results panes with a hidden cursor and its own current view. Use width `min(48, terminalWidth)` and height 3 for the open-only case, otherwise `min(terminalHeight, 4 + len(destinations))`; the existing library minimum (12 by 7) suffices. Use `[Book actions]` and ` Enter Select  Esc Cancel `, clipped by the pane. Draw `Open book` at the top; if there are destinations, put a horizontal divider directly beneath it. Scroll the destinations beneath the divider to keep the highlighted one visible. Clamp their origin on resize to preserve valid rows; `Open book` remains visible. Reuse existing menu styles, including wide-underlay clipping for the frame. Below the library minimum close the whole screen as before, deleting the action menu view and frame as well. Action- and sort-menu state must never coexist.
5. For dismissal or activation, clear the menu, delete both panes, restore the search view and cursor for the original logical focus, then apply the choice if requested. `Open book` calls `openLibraryBook(context.Background(), g, capturedID)`. This calls `OpenWithLocation(ctx, id)` and the existing `useBook`, preserving location, journal, and reader initialization semantics. On error save the error in `s.openErr`, leave the original book list and underlying reader intact, and allow retry via the menu. On success close the library screen and the book dialog as before, restoring reader focus. Closing the library screen, including success and terminal shrink, removes any action view/frame and cancels outstanding search or index work as before.
6. For a destination, call `enterGroup` with the chosen scope and full normalized name on the current source, not a name search and not a book import. Refactor the existing name activation to use this same group entry point after its current eligibility checks. Save the original group pointer (possibly nil), tab mode, query, result slices without copying, selection and scroll origin, sort order and logical focus in the new group. Also save the opening error if coming from a book list; normal entry from a top-level name list retains its behavior of clearing errors. Set the active mode to All, clear the field/opening error, focus the field, reset result selection and origin, and start the existing immediate cancellable `FindBooks` with the exact group name, author/series scope and inherited sort. Show the regular single group tab and its existing pending, empty and error states. The unfiltered list is uncapped. Typing filters books with the existing group search, and Tab/Shift+Tab do nothing. No changes to those existing group behaviors.
7. Esc from a group with neither menu open cancels its pending request and restores exactly one saved parent, including its group pointer and opening error when applicable, without any lookup. Parent results, query, selection/origin, sort and logical focus are restored; normal rendering may clamp the origin if the viewport changed. Further Esc presses unwind one level at a time, then close the screen as before. Canceled callbacks must never mutate the restored parent, a later group, or a reopened screen. Only the GUI event loop mutates live screen state and views; keep the existing asynchronous lookup and cancellation discipline.

## 4. Behavior scenarios

Each row maps to one Go test; paired variants may use subtests. Keep previous INPX ZIP/7z location, warning, opening error, group navigation and loading assertions. Adapt direct activation and actual key assertions to require selection of `Open book`, not immediate import on the first Enter. Use existing manual source stubs and the Linux PTY test harness.

| ID | Go test | Given / When / Then |
| --- | --- | --- |
| TC-01 | `TestTC01_LibraryBookMenuDestinations` | Given a book with multiple authors, whitespace/case duplicates, blank fields, and a series sharing a name with an author, when building the menu, then destinations retain metadata order and scope, and normalize and deduplicate only authors. Given no usable metadata, only opening is available. |
| TC-02 | `TestTC02_LibraryBookMenuEligibilityAndDismissal` | Given selected books in All, Title, and a group, when pressing Enter then Esc, then the menu selects Open book initially, captures the correct result, does not call the source, and preserves the originating query, list, selection, sort, error and logical focus. Pending, indexing, errored, missing and sort-menu cases cannot open the book menu. |
| TC-03 | `TestTC03_LibraryBookMenuOpenAndRetry` | Given an existing reader and a selected result, when opening the menu then selecting Open book, then only activation calls the source with the captured ID. A failed open leaves the reader and result in place with an error; retry can load the exact location and close both dialogs. |
| TC-04 | `TestTC04_LibraryBookMenuNestedGroupReturn` | Given an existing group with filtered results, selection/origin, sort, focus and a book-opening error, when activating a series or coauthor destination, then lookup requests only the chosen exact group, and starts with an empty focused field and inherited sort. If Esc is pressed while the lookup is pending, the prior group and saved view are restored; returning from that group still restores its own originating name list. |
| TC-05 | `TestTC05_LibraryBookMenuRejectsStaleGroupCompletion` | Given a destination request with its result already queued, when returning to its parent, starting another group and delivering the old callback, then only the new request may update the new group and the saved parent results remain valid. |
| TC-06 | `TestTC06_LibraryBookMenuRealGUI` | In a real gocui PTY, open from a book result and observe modal layering, divider, hidden cursor, and highlighted Open book. Verify Up/Down clamping, destination scroll at small height, and wide-name clipping. Verify typing/reader shortcuts and tabs do not reach the library through the menu; Esc dismisses only the menu. Select a coauthor and a series on separate trips; each shows one group tab, empty focused field and its group books. Verify no tab switching, filtering books within the group and subsequent Esc restoring the originating list. Shrinking below the library minimum with the action menu open removes its view and frame. |

## 5. Out of scope

Changes to metadata extraction, library indexing or ranking, format support, the registry, reader behavior, or the actions of result rows outside the library screen.
