# Library book result labels

## 1. Context and locked assumptions

Show why a book matches by including its authors, series and series position in every book row of the [library search screen](library-screen.md). Use the same metadata format as `Entry.SearchText`: `Author 1, Author 2. Series #02. Title`. A search result remains one row, in the same position in the result list. There are no changes to matching, ranking, group membership, or the name rows shown before opening an author or series.

[Matched text in library book results](library-result-highlights.md) adds accent styling to matched text without changing this label's format. [INPX ratings in library book results](library-result-rating.md) adds an optional display prefix before the label.

## 2. Go package layout and contracts

Module `ader`, package `ader/internal/tui`. Keep the existing function in `internal/tui/library_screen.go`:

```go
func libraryResultLabel(entry library.Entry) string
```

The function receives an entry by value from `ader/internal/library` and returns plain display text, before width-based clipping and selection highlight. Reuse the existing `Entry.SearchText`, `Entry.Filename`, and `displayOpenText`; do not change library contracts or add fields or errors. `drawLibraryResults` continues to use this function for book rows only. Add behavior tests in `internal/tui/library_result_label_test.go` and align existing row expectations with this specification.

## 3. Execution logic and invariants

1. If `strings.TrimSpace(entry.Metadata.Title)` is empty, use `entry.Filename()` as the title on the local copy. For an INPX or archive entry, this is the basename of the member, not the volume or opaque ID. Do not modify the source entry or its metadata slices.
2. Use `Entry.SearchText()` on that entry for the three sections in order: nonblank authors joined by `, `; series plus `#` and the existing formatted series number when present; title. Join nonempty sections with `. `, without introducing a trailing separator. Preserve author order, original metadata case, Unicode text, stored punctuation, and the number formatting already used by `SearchText` (including padding for named series). A series without a number has no `#`; a number without a series is its own `#N` section. Whitespace normalization is the existing `SearchText` behavior.
3. Keep `displayOpenText` on the formatted label. The existing list rendering sanitizes controls for terminal display, clips to the available cell width, highlights the selected row, and renders exactly one row per result. This applies to General, Title, and book lists reached from either Authors or Series. Author and series name lists, warning counts, empty/pending/error states, keyboard navigation, and result order stay unchanged.

## 4. Behavior scenarios

| ID | Given | When | Then |
| --- | --- | --- | --- |
| TC-01 | Two indexed books in `Cycle`, numbered 2 and 10; the first has title `A Shared World` and authors `Ursula K. Le Guin` and `Stanislaw Lem` | Format and render the first book | The label is `Ursula K. Le Guin, Stanislaw Lem. Cycle #02. A Shared World`. The number formatting comes from the actual index width and the original metadata remains unchanged. |
| TC-02 | Books with missing authors, series, number, or title (including a whitespace-only title and an INPX member) | Format the rows | No stray separators or `#`; existing fields appear in order; a standalone number is `#N`; a missing title uses the loose filename or INPX member basename without exposing the archive key. |
| TC-03 | Book results with full metadata in General, Title, an author group and a series group; plus author and series name results | Draw the results at normal and narrow widths | All four book lists display the new format, names stay plain, and a narrow book row clips within the existing pane without spilling into other rows. |

Use a temporary INPX in a real terminal to verify General results and group drill-down with an author, series and zero-padded number. Do not load the user's full catalog.

## 5. Out of scope

Changing which series metadata is imported, displaying multiple memberships, ranking and sorting, adding more rows or a separate details panel, results pagination, and new keybindings.
