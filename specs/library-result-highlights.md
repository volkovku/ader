# Matched text in library book results

## 1. Context and locked assumptions

Use the active theme's accent to identify the matching text in the existing [book result label](library-result-label.md). Show exact and typo hits as whole words; show only the typed part of a prefix hit. In All annotate whichever searched metadata fields explain the result; in Title annotate only the title. In an author or series drill-down annotate only the part of the selected author's or series' name that matched the query used to enter that group. Do not highlight the name-only search lists. The plain label, search results, relevance, sorting, selection, and navigation do not change.

[Author and series group search](library-group-search.md) replaces the inherited group highlights below: a blank group query has no highlights, and a nonblank one highlights matches as in `All`.

## 2. Package layout and contracts

Module `ader`, package `ader/internal/library`. Add `internal/library/book_label_match.go` and share the formatting and matching primitives in `search_text.go` and `search_index.go`:

```go
// MatchSpan identifies [Start, End) byte offsets in the original UTF-8 label.
type MatchSpan struct {
    Start, End int
}

type BookLabel struct {
    Text    string
    Matches []MatchSpan
}

type bookLabelTerm struct {
    text   string
    runes  []rune
    prefix bool
    limit  int
}

type BookLabelMatcher struct {
    scope        BookScope
    terms        []bookLabelTerm
    groupKey     string
    groupMatches [][2]int // Half-open rune offsets in the normalized selected name.
}

func NewBookLabelMatcher(ctx context.Context, query string, scope BookScope, group string) (*BookLabelMatcher, error)
func (matcher *BookLabelMatcher) Label(ctx context.Context, entry Entry) (BookLabel, error)
func (matcher *BookLabelMatcher) Labels(ctx context.Context, entries []Entry) ([]BookLabel, error)
```

The matcher is immutable after construction. Scope uses the existing declared `BookScope` values; group is nonempty for actual author/series drill-down and unused for All/Title. `Labels` is the batched top-level form, aligned with the supplied immutable entry order. Return the existing context error with no partial output. Do not change `Entry.SearchText`, `FindBooks`, or `Library` signatures. Internally share one field-aware formatter with `Entry.SearchText()`; only display labels supply the fallback filename. Extend the private token scan to make original byte bounds available and extend `searchAssignmentScratch` with `assignment []int` as an optional row-to-column witness for successful minimum-cost assignments. Keep existing no-witness search callers allocation-free with respect to the witness and keep their ranking behavior. Tests belong in `internal/library/book_label_match_test.go`.

Package `ader/internal/tui`. Add `bookLabels []library.BookLabel` and `groupLabelMatcher *library.BookLabelMatcher` to the private `librarySearchResult` in `internal/tui/library_screen.go`. Keep `libraryScreenSource` unchanged. Use `internal/tui/library_match_row.go`:

```go
func libraryMatchedBookRow(label library.BookLabel, width int, selected bool, normal, accent gocui.Attribute) string
```

This returns a plain one-cell margin plus the existing pane-cell representation and formatter-owned SGR styles. Unmatched, loading, warning, error, and name-only rows keep their existing drawing path. Tests belong in `internal/tui/library_match_row_test.go`; the existing real GUI harness can be reused for color verification.

## 3. Execution logic and invariants

### Match explanation on returned entries

1. Prepare the annotation from the same raw query and search scope as the completed result. Use the existing case/ё folding, Unicode token boundaries, overlong-token cutoff, exact numbers, final-token prefix rule, and allowable whole-word OSA edits. The candidate token must be in a searched metadata field. A fallback filename is never an indexed title. Numeric matching uses the original series number; when it matches a padded visible number, annotate its displayed digits including the zero padding, not the `#`.
2. Do not rerun searches or change result selection to compute highlights. For All/Title, annotate only the returned books on the existing worker, bounded by `SearchResultLimit`. Use distinct token occurrences and the existing minimum summed edge cost to explain a complete match, with a witness from the same assignment solver (cost 0 exact, 1 prefix, twice the edit distance for a typo). Prefer an exact whole-field alignment, then a contiguous same-field alignment at the minimum cost if available; ties choose the earliest in label order. If neither phrase applies, choose the solver's deterministic minimum-cost witness in query and label occurrence order. Two terms must not share one occurrence. Do not highlight other approximate alternatives just because they are similar. If no complete match is found (e.g. a passed-in entry was not a search hit), produce the ordinary unannotated label. Reuse scratch between returned rows; no allocation or work per nonreturned catalog candidate. Do not annotate very long tokens rejected by the search rules. Check context throughout token and assignment scans and at every worker boundary.
3. For an author/series group, solve the original query against the normalized selected group name once per request. Compare group identity using the existing exact lookup normalization (whitespace and lowercase, not ё folding for identity). Keep the matched regions as rune offsets in that name, so case variants that use different UTF-8 byte lengths can still map to the corresponding author or series field on each visible book. Annotate only that field (first exact author if the entry repeats it); do not propagate matches to another author, the book title, the series number, or unrelated series text. Build book display labels for visible group rows only, without re-running fuzzy matching or allocating labels for the entire group. If there are no query matches in that selected name, leave those rows unannotated. The group remains a lookup of all its books.
4. Label text stays identical to the existing text after sanitation/normalization. Do not lowercase display text or change its case, punctuation, delimiters, coauthor order, padded numbers, or filename fallback. The formatter supplies original byte spans; keep them sorted and nonoverlapping. For each winning exact/typo occurrence use the entire token; a prefix uses only as many initial code points as in the normalized query term. Preserve metadata strings and the result slice. Unicode-only book text or names are not translated.

### Rendering and lifetime

5. Store labels or the immutable group matcher with that request's results. Initial group entry and later order changes in that group must both use the same annotation path. Results and annotations publish together using the existing cancellation/GUI enqueue guards; edits, tab/selection changes, closure, errors, repeat queries and sorting must not pair an old annotation with new results. Preserve existing status and selection behavior. Source errors remain source errors.
6. Apply the existing sanitization, NFC and supported zero-width/wide display handling, clipping, ellipsis and full-row reverse selection style. Convert original byte ranges to visible label regions without splitting grapheme clusters or inserting escapes into user text. Clip to the same width as the unmarked display **before** introducing formatter-owned color escapes; never color the truncation ellipsis or padding as a match. Changes of foreground must not reset reverse selection on the selected row. Use `Theme.FocusColor` for matched text and the usual row foreground for everything else. Keep background and selection style intact; do not color names-only, status, INPX warnings or other rows. Reuse the old plain path if no match is visible. The rendered plain cells and selection height must be the same as before, including on resize.

## 4. Behavior scenarios

| ID | Package | Given / When / Then |
| --- | --- | --- |
| TC-01 | library | Books with a real matching series, query-part title, exact title, typo, a distractor author field, repeated words and an assignment conflict. Annotate All/Title hits. Verify whole exact/typo ranges, prefix only, true Title scope, and distinct minimum-cost occurrences rather than highlighting a different similar word or a name absent from the queried fields. |
| TC-02 | library | Actual padded series position, untitled indexed member and multilingual metadata variants. Annotate direct hits and an exact author or series group with a partial/typo query. Padded digits map correctly, fallback filenames never match, selected-name highlights map to the correct group field and casing without coloring another author/title, and different group identities do not merge. Cancellation yields no partial results. |
| TC-03 | tui | A book row with ANSI-like metadata, accented/combining and wide characters, and matched text before, crossing and beyond the clip point. Render unselected/selected and narrow/wide. Plain cells stay the same as old label rendering, selected row remains reverse throughout, only visible match cells use the theme accent, and neither ellipsis nor subsequent rows inherit that accent. |
| TC-04 | tui | A real or controlled book query, a name list, and a drill-down. Complete results, change the query/order and apply or cancel asynchronous responses. Highlights belong to the same visible results and active scope, name lists aren't colored, group entry and resorts keep the group-only highlights, and stale/canceled callbacks cannot color the new list. |

Drive the actual terminal with a small INPX or FB2 fixture. Observe exact, typo and prefix styles with row selection, normal/narrow width and a group, using theme colors rather than inspecting source text. Do not index the user's full catalog for verification.

## 5. Out of scope

Changing book matching or ranking, highlighting names-only result lists, changing library row format, fuzzy-matching a fallback filename, new user configuration, and changing themes or keybindings.
