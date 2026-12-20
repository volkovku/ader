# INPX ratings in library book results

## 1. Context and locked assumptions

Read `LIBRATE`, the optional library rating in [INPX catalogs](library-inpx.md), and display it before the [book result label](library-result-label.md). An explicit zero is a rating; missing or invalid values are not. This is display metadata, not a search, ranking, or sort key. Do not derive a rating from the book file. The legacy [InpxCreator writer](https://github.com/rupor-github/InpxCreator/blob/master/lib2inpx/lib2inpx.cpp#L496-L513) writes the rounded database average or an empty field for a missing rating.

## 2. Go package layout and contracts

The module is `ader`. In `ader/internal/library`, add an unexported `libraryRating uint8` field to `Entry` in `internal/library/contracts.go` and to `inpxEntry` in `internal/library/inpx.go`. Zero means absent; a present score is encoded as `score + 1`. Add `librate int` to `inpxSchema` in `internal/library/inpx.go`. Declare the accessor in the implementation file `internal/library/inpx.go`:

```go
// LibraryRating returns the catalog rating and whether it is present.
func (entry Entry) LibraryRating() (score uint8, ok bool)
```

In `ader/internal/tui`, the book-row formatter lives in `internal/tui/library_match_row.go`:

```go
func libraryBookResultRowWindow(entry library.Entry, label library.BookLabel, width int, selected bool, scroll *libraryResultScroll, normal, accent gocui.Attribute) string
```

`label` is the current book's plain text and original matching spans (possibly none). `width` excludes the pane margins. The return format is the existing formatter-owned SGR and pane-cell representation with a one-cell leading margin. `drawLibraryResults` in `internal/tui/library_screen.go` calls the formatter in the existing book branch, passing the selected row's [scroll state](library-result-marquee.md) or nil. No new errors, dependencies, keybindings, or theme settings.

Test files: `internal/library/inpx_rating_test.go`, `internal/tui/library_result_rating_test.go`, and `internal/tui/library_result_rating_realgui_linux_test.go`. Reuse the existing INPX fixture and Linux real-GUI PTY harness helpers.

## 3. Execution logic and invariants

1. Look up `LIBRATE` by name in `parseINPXSchema` using the existing case/space normalization and unknown-column handling; the missing index is `-1`. The default schema already includes the field between `LANG` and `KEYWORDS`. Leave schema validation and all existing row-level validation unchanged.
2. For each accepted row, use the existing `inpxField` to trim Unicode outer whitespace and handle an absent column or field. If the result is exactly one ASCII byte `0` through `5`, store the encoded rating; otherwise leave it absent. No rating-specific error, skipped row, or warning. Existing whole-row UTF-8/NUL/field-count checks still apply. The change works equally for FB2/EPUB and standalone/ZIP/7z locations indexed by INPX.
3. Carry the rating into the `Entry` appended to the directory index. It stays paired with that entry through the existing copies, cache, sorting, search, and browsing. The first accepted row still wins for duplicate keys, including its rating (do not merge). Regular directory entries have no rating. `LibraryRating()` returns `(0, false)` for no rating and `(encoded - 1, true)` otherwise.
4. Display on book rows in All, Title, and the books inside an author or series, including blank group queries. Use the existing cached `BookLabel` when available; otherwise build a `BookLabel` with `libraryResultLabel(entry)` and no spans. Author/series name rows, status, warnings, and other non-book UI are unchanged. Never insert the rating into `SearchText()`, `BookLabel.Text`, or `BookLabel.Matches`.
5. The visible prefix is a three-character ASCII face, one ASCII space, a score digit, and the separator ` | `, e.g. `:-D 5 | `. It occupies eight terminal cells whether or not the label starts with an author. If there is no rating (including an invalid value), display `--- - | ` instead, with `--- -` in xterm-256 dark gray (index 240). Otherwise choose the face/score color using these xterm-256 indices:

   | Score | Face | Color | xterm index |
   | --- | --- | --- | ---: |
   | 0 | `:'(` | Red | 203 |
   | 1 | `:-(` | Orange | 208 |
   | 2 | `:-/` | Yellow | 178 |
   | 3 | `:-\|` | Blue | 39 |
   | 4 | `:-)` | Lime | 112 |
   | 5 | `:-D` | Green | 35 |

6. If `width < 12`, omit the whole prefix and use the full width for the label. Otherwise reserve eight cells and give the rest to the label. The face or placeholder, its interior space, and the digit or dash use the rating color; ` | ` uses the normal row color. Keep the leading pane margin plain and preserve reverse selection on the entire row except the margin. Keep original label sanitation, grapheme handling, match offsets and padding. The prefix stays fixed during [automatic horizontal scrolling](library-result-marquee.md). No styling leaks into the scrollbar or following rows.

## 4. Behavior scenarios

| ID | Package | Given / When / Then |
| --- | --- | --- |
| TC-01 | library | An INPX without `structure.info` containing ratings `0` and `5`, with unrelated keywords, and an INPX with mixed-case, reordered `LIBRATE` containing `1` through `4` (including one value surrounded by Unicode whitespace). Index and query the books; all six exact scores are present on their respective entries, including zero, and rating is not part of `SearchText()`. |
| TC-02 | library | An explicit schema with trailing `LIBRATE`: live books have an omitted field, an empty field, whitespace, `-1`, `6`, `4.5`, `05`, a non-ASCII digit, and `bad`; a second schema has no rating column. An ordinary directory book also has no rating. Search: each valid book is found, each rating is `(0, false)`, and no rating adds a skipped row or file. |
| TC-03 | library | A rated book and an unrated book share an author and series; a later duplicate of the rated book carries a different score. Retrieve in All, Title, author and series groups, and in a different order. The score stays with the same book, the first duplicate wins, and rating does not change order or matching. |
| TC-04 | tui | Render rated INPX entries at a wide width for scores 0–5, including a book with no author, and an unrated book. Inspect actual cells and attributes: correct face and digit before ` | ` and the original label, correct foreground for each rated prefix and dark gray for the unrated `--- -`, ordinary foreground for both separators and all unmarked text. Exercise cached-match and plain-label paths; name-only results stay unchanged. |
| TC-05 | tui | A rated book with a matched query in a label containing a wide character, drawn with selection and with a following row. At content widths 11 and 12 and a wider width, the prefix is wholly absent or present as specified, the initial clipped body uses the original ellipsis and match rules, reverse continues through separator and padding, and the following row/scrollbar have no inherited style. |
| TC-06 | tui | In a real Linux PTY with the existing gocui harness, show rated and unrated results from a small temporary INPX, with a matching title and a selected row. Observe actual termbox cells for the rated face/digit, dark gray unrated placeholder, normal separator, match accents only in the label, and reverse retained on selection. |

## 5. Out of scope

Personal ratings, editing INPX data, fractional ratings, reading ratings from book content or separate review files, changing themes, adding columns or detail views, rating search, filters, and sort orders. Navigation, opening, cache invalidation, and library discovery retain their existing behavior.