# Word-level library search

## 1. Context and locked assumptions

Replace book and name search's character-subsequence matching with matching distinct whole-word occurrences. All query words must match. Rank by the minimum total number of edits, with exact fields and phrases breaking ties. This supersedes the matching, ranking, and candidate selection rules in [Indexed library search](library-fuzzy-search.md) for General, Title, Authors, and Series. Keep the existing UI, indexing and snapshot lifetimes, published limit, and exact group lookup semantics.

The registered Flibusta INPX contains, among others, `186056` (`Эпоха мёртвых. Прорыв`), `190677` (`Я еду домой!`), and `202151` (`Я! Еду! Домой! От чужих берегов`); all three rows name the series `Эпоха мертвых`. Accept both spellings in search, without rewriting metadata or merging groups.

## 2. Package layout and contracts

Module `ader`, package `ader/internal/library`. No changes to exported signatures, `SearchResultLimit`, or errors. Implement the internal search in `internal/library/search_index.go` (a separate `search_assignment.go` is allowed for the assignment solver), and migrate callers in `directory.go` and `name_index.go`.

```go
const (
    unmatchedSearchCost uint8 = 255
    maxSearchTokenLength      = 50
)

type searchQuery struct {
    terms      []string
    lastPrefix bool
}

type searchInput struct {
    entryIndex int
    text       string // Existing lowercased search text for deterministic sorting only.
    key        string
}

type searchDocument struct {
    entryIndex int
    tokenStart int
    tokenEnd   int
}

type searchIndex struct {
    documents   []searchDocument
    tokens      []int // Vocabulary IDs; -1 separates fields, -2 marks an overlong token.
    words       []searchWord
    wordIDs     map[string]int
    wordOrder   []int // Word IDs sorted by normalized word text.
    wordRunes   map[rune][]int
    wordBigrams map[searchBigram][]int
}

type searchScore struct {
    documentID int
    cost       int
    phrase     int
}

type searchAssignmentScratch struct {
    costs  []uint8
    values []int
    used   []bool
}

func parseSearchQuery(ctx context.Context, raw string) (searchQuery, error)
func visitSearchTokens(ctx context.Context, text string, visit func(string) error) error
func buildSearchDocuments(ctx context.Context, inputs []searchInput, fields func(int, func(string) error) error) (*searchIndex, error)
func (index *searchIndex) search(ctx context.Context, query searchQuery) ([]int, error)
func (index *searchIndex) wordMatches(ctx context.Context, term string, prefix bool) (map[int]uint8, error)
func (index *searchIndex) visitWordCandidates(ctx context.Context, matches map[int]uint8, visit func(int) bool) error
func searchAssignmentCost(ctx context.Context, rows, columns int, costs []uint8, scratch *searchAssignmentScratch) (int, bool, error)
```

Keep `searchWord`, `searchPostings`, `searchBigram`, `buildSearchIndex`, `buildTitleSearchIndex`, and `boundedWordDistanceContext` their existing shapes/signatures. `buildSearchDocuments` may reorder the input; `fields` takes the original entry offset and yields each separated field, or nil means a single field from `input.text`. Its retained index has no concatenated per-document text. `findCorrections` keeps its signature but returns word-ID distances, not document-ID distances. `searchAssignmentCost` takes a candidate's rectangular row-major edge costs, with one query word per row, one occurrence per column, and `unmatchedSearchCost` for absent edges. It reports whether a complete assignment exists, and its minimum summed cost if so. Scratch belongs to the query; callers may reuse storage across candidates. Delete obsolete document rune postings, `visitLegacyCandidates`, independent per-term document-minimum scoring, `subsequenceSkips`, and other search-only helpers this change obsoletes. Do not retain a subsequence fallback.

New behavior tests belong in `internal/library/word_search_test.go`. Migrate private search calls and changed expectations in existing library tests; preserve independent snapshot, distance, postings density, limits, and ownership checks. Keep the existing full benchmark available; use a small fixture for interactive verification.

## 3. Execution logic and invariants

### Tokens and candidate discovery

A token has a maximum length of `maxSearchTokenLength` Unicode code points, measured before normalization. Exactly 50 is valid. If a query contains any overlong token, return zero results without lazy indexing, even if other terms are valid. Do not truncate or drop it and then search the rest. In metadata an overlong token has no vocabulary entry or matching occurrence. Retain its position as a phrase barrier inside the original field: adjacent eligible words must not become consecutive or gain an exact-field bonus. Do not normalize the overlong token or allocate a rune buffer for it. Continue to poll cancellation while identifying the token's end. Queries and vocabulary tokens reaching exact, prefix, or typo scoring are therefore bounded to 50 code points; filter typo candidates by their stored rune count before reading their text for verification.

1. Split both input and metadata into maximal runs of Unicode letters, marks and numbers. Ignore runs consisting entirely of marks. Normalize token comparison with Unicode lowercase and `ё` to `е`; do not fold other diacritics or change the stored result. Punctuation, hyphens, and whitespace delimit tokens, not searchable characters. Preserve all duplicate token occurrences in their original order. Check the context before tokenizing and throughout long strings and loops. A query with no tokens, including punctuation-only input, returns no results without lazy indexing. All four public search methods parse the original string once so trailing separators are not lost. Exact lookup methods `BooksByAuthor` and `BooksBySeries` still normalize only whitespace and case as before; in particular, `ё` does not merge groups.
2. In General, tokenize the title, series name, each author name, and the original metadata series number as separate fields when they contribute tokens. Do not tokenize a display-padded series number; `Entry.SearchText()` output and sorting for ties remain unchanged. In Title, tokenize only the title. In Authors or Series, tokenize only the group name; don't include series numbers or book metadata there. Build the sorted document IDs using each mode's existing lowercased search text and key. Use separate field separators in the compact occurrence stream. Add each document to a vocabulary word's posting only once even if it has several occurrences. Keep the existing sparse/dense space bound for vocabulary postings. Use exact vocabulary lookup and sorted vocabulary for prefixes. Index rune and bigram candidates for typo matching only for all-letter words. All index data are immutable after publication.
3. For each query term, offer an exact match to the same normalized token at cost zero. For the last term only, if the raw input ends inside that token (not a separator) and the normalized term consists entirely of letters, also offer any strictly longer vocabulary token starting with it at cost one. Numeric/mixed terms are exact only. Independently of prefix eligibility, an all-letter term of 4–7 runes can match a full all-letter word with optimal-string-alignment distance at most one; eight or more runes allow two; shorter terms get no typo allowance. For typo edges use cost `2 * distance`. If both a prefix and a typo apply to the same pair, use the lower encoded cost. Existing bounded distance and rune/bigram filtering must remain complete for eligible words; no candidate caps. This encoding sorts first by total edits, then by whether the sole allowed prefix was used, without treating prefix completion as a spelling edit.
4. If any query term has no eligible words, return no results. Otherwise select the term with smallest summed posting cardinalities (ties in query order), and visit the union of its word postings in document-ID order exactly once. Filter remaining terms against candidate occurrences, never against arbitrary characters and never by scanning all documents for a selective word. Use sparse union for small postings and bitmap union when dense or cheaper; a single posting can be visited directly. Respect cancellation during candidate discovery, deduplication, and iteration. Do not apply the result limit before scoring.

### Eligibility and ordering

5. Each query occurrence must pair to a distinct document occurrence via an allowed edge; never reuse an occurrence, even if it is eligible for both query terms. Find the minimum summed encoded cost across all complete assignments. Use a polynomial-time exact minimum-cost bipartite assignment (e.g. rectangular Hungarian), not first-choice greedy or enumeration of all assignments. Reject immediately if there are fewer tokens than query terms or a term has no eligible occurrence. A consistent lower-bound assignment with different columns can short-circuit the solver. Reuse query-local scratch rather than allocate a matrix and solver buffers for every ordinary candidate. Preserve cancellation during ranking/assignment, including a large individual document, and return no partial results on error.
6. Compare eligible documents by increasing summed cost, then phrase rank, then existing sorted document ID. Phrase ranks: `0` if the complete normalized query exactly equals the token sequence of a whole field, `1` if all terms have a consecutive in-query-order alignment within one field at the document's minimum cost, and `2` otherwise. Do not cross a field boundary to award a consecutive phrase bonus. Cross-field unordered matches remain eligible. Phrase ranking must not hide a better edit cost. Stable tiebreaker remains existing lowercased search text then key. Keep up to `SearchResultLimit` as defined in [Sorting library book results](library-result-sort.md) and return original offsets in ranked order. Because candidates are visited by document ID, it is safe to stop once all retained results have globally best cost and phrase rank. Exact group drill-down still returns every group member in the existing order.

## 4. Behavior scenarios

| ID | Given | When | Then |
| --- | --- | --- | --- |
| TC-01 | A small INPX built from real catalog rows for `186056`, `190677`, `202151` plus a longer phrase-only hit and a decoy with letters broken across words | Search `Эпоха мертвых` and `Эпоха мёртвых` in General, and find the Series group | Both spellings return the exact-series books first with metadata unchanged; the longer exact phrase is later and the decoy is absent. The Series match gives the original group name and lookup returns all three books. No book archive is needed. |
| TC-02 | Books whose tokens are `cart cast`, `cart last`, `cart card`, and `cart` | Search `cart cast ` | Results are in that order except the single `cart` is excluded. `cart card` must survive: the exact `cart` cannot be used greedily if only that occurrence can satisfy `cast`. |
| TC-03 | Books with `mare`, `mare male`, and `mare mare` | Search `mare mare ` | Exact repeated words rank first, the distinct fuzzy replacement second, and the single-word book is absent. |
| TC-04 | Unicode case, `ё`, hyphenated/punctuated tokens, number tokens, and short/long words | Execute final prefix with and without a trailing separator; punctuation-delimited full words, exact numeric terms, and typos inside/outside the existing one/two-edit budgets | Only the last unfinished letter term prefixes; a delimiter finalizes it. Boundary and case normalization work while non-`ё` diacritics and numeric equality remain meaningful. |
| TC-05 | Equal total edit costs with full title/series, an embedded same-field phrase, words reversed or separated by a field boundary, and a more costly exact-order typo | Search the phrase in General and try scope-specific Title, Authors and Series searches | Full field outranks embedded phrase, which outranks unordered/cross-field; edit cost beats phrase tier. Each scope matches only its own fields. |
| TC-06 | Fresh catalog and a pre-canceled context; later a built catalog with many lexical ties and a selective rare word | Search whitespace/punctuation in each mode, attempt with a canceled context, and run broad and selective searches | Empty token input never lazily indexes, cancellation returns no results and `context.Canceled`, broad results retain the correct first 500, and the rare word can be selected from its postings. After refresh, searches still use one immutable snapshot as in existing tests. |
| TC-07 | A fresh directory and a fixture with 50- and 51-code-point Unicode words, plus a long word between eligible neighbors and at the edge of a field | Search the length boundary in all four modes as applicable and compare exact-field and contiguous-phrase ranks with overlong metadata | A 50-code-point token can match; a query with any 51-code-point token returns no matches without starting a snapshot; metadata with an overlong word is not matched by a truncated prefix, doesn't join neighbors into a phrase, and doesn't promote a remaining field fragment to an exact field. |

Use a temporary INPX fixture with the few real entries above plus decoys, not the user's full catalog. Verify General/Series query and group drill-down in a real terminal as well as running the search, title/name search, and catalog tests. If measuring evaluation, use a small in-memory scaled-down input, not a full-library benchmark.

## 5. Out of scope

UI layout or keyboard changes, more results or pagination, stemming, transliteration, keyboard-layout correction, changes to INPX metadata parsing, and creating or merging library groups.
