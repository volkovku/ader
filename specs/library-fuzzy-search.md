# Indexed library search and typo tolerance

## 1. Context and assumptions

[Word-level library search](library-word-search.md) supersedes this specification's subsequence matching, ranking, and candidate selection. The current [search result limit](library-result-sort.md) supersedes the original limit of 25 below. Snapshot and bounded distance behavior still apply.

Library search uses an immutable in-memory index over the author, series, series number, and title text defined in [Directory library](library.md). It preserves the existing matches and their order. A query may also match a Unicode word with a misspelling. The same index serves all searches against a snapshot, including concurrent searches.

A synthetic catalog of one million entries measures index construction, retained search-index heap, and warm search latency. Selective queries use indexed candidates. Broad queries and arbitrary subsequence matches can still have many candidates.

## 2. Go contracts

The Go module is `ader`. Package `ader/internal/library` defines the new index in `internal/library/search_index.go` and its unit tests and benchmark in `internal/library/search_index_test.go`. The directory integrates it in `internal/library/directory.go` using the `directoryIndex` fields in [Directory library](library.md). The public `Library`, `Directory.Search`, `Entry`, `SearchResultLimit`, and error contracts are unchanged. These functions take a non-nil context and return its error directly upon cancellation.

```go
type searchIndex struct {
    documents     []searchDocument
    documentRunes map[rune]searchPostings
    words         []searchWord
    wordRunes     map[rune][]int
    wordBigrams   map[searchBigram][]int
}

type searchDocument struct {
    entryIndex int
    text       string
    key        string
}

type searchWord struct {
    text      string
    runeCount int
    documents searchPostings
}

type searchPostings struct {
    sparse []int
    dense  []uint64
    count  int
}

type searchBigram struct {
    first  rune
    second rune
}

func buildSearchIndex(ctx context.Context, entries []Entry) (*searchIndex, error)
func (index *searchIndex) search(ctx context.Context, query string) ([]int, error)
func (index *searchIndex) visitLegacyCandidates(ctx context.Context, terms []string, visit func(documentID int) bool) error
func boundedWordDistance(query, word []rune, limit int) int
```

`entries` holds the finalized entries of one source, with unique keys. `search` receives a query with whitespace normalized and lowercase applied. It returns offsets into `entries` in ranked order, up to 25, or nil results on error. The zero-length query returns zero results. `visitLegacyCandidates` visits sorted unique document IDs for a nonempty list of nonempty terms until exhausted or until the visitor returns false. `boundedWordDistance` returns the exact optimal string alignment distance up to the supplied nonnegative limit, and `limit+1` if it exceeds the limit.

## 3. Execution logic and invariants

### Snapshot lifecycle

1. `Directory.Search` checks the context, normalizes whitespace with `normalizeWhitespace`, and lowercases with `strings.ToLower`. A blank query returns zero results without acquiring or building a snapshot. A nonblank query acquires the snapshot as before and passes the normalized query to the search index.
2. Directory scanning keeps the order of its `entries` slice. Once all entries have their computed series widths, build the search index. Publish the entire snapshot on success. A cancellation or failure leaves the prior snapshot available, including throughout a refresh. Search uses the acquired snapshot for the entire query.
3. Use the returned offsets to collect entries and clone their metadata as before. Check the context before returning. Warm search uses the published snapshot without directory traversal, book reads, or index mutation.
4. Check for cancellation on entry, throughout build and query loops, around sorting and result materialization, and before returning. A canceled build returns a nil index. A canceled query returns nil results.

### Index construction

1. Generate each entry's lowercased `SearchText()`. Omit empty search text from the search index. Keep those entries in the directory snapshot and its count. Store each nonempty text with its key and its original entry offset. Sort the documents lexicographically by lowercased text and then by key. A document ID is its position in that sorted list.
2. For every distinct rune in a document, add its ID once to that rune's document postings. Store a posting list as sorted sparse IDs or as a bitmap with bit `id % 64` of word `id / 64`, choosing the representation with the smaller backing array. Choose sparse IDs when the backings use the same number of bytes. Use the same representation rule for the document postings of each vocabulary word. `count` is the number of IDs in the set. Build postings in document-ID order.
3. Extract vocabulary words from each text in lowercase. A word is a maximal run of Unicode letters, marks, or numbers that consists entirely of letters, using `unicode.IsLetter`, `unicode.IsMark`, and `unicode.IsNumber`. Punctuation and whitespace delimit these runs. Within a document, add its ID once to each distinct word's postings. Keep each word's rune count for length filtering.
4. Assign word IDs in first appearance order across the sorted documents. Add each vocabulary word ID once to its distinct rune and adjacent-rune-pair postings. These postings index words and are independent of the document rune postings. All index data are private and read-only after construction. Query buffers are local to the call.

### Matching and relevance

1. From highest to lowest, the tiers are whole-text equality, whole-query contiguous substring, legacy term match, and typo term match. Break ties in the first two tiers by lowercased text and key. In the legacy term tier order by total skips, lowercased text, and key. In the typo tier order by total edits, total skips, lowercased text, and key. Each ordering is ascending.
2. Split the normalized query into whitespace-delimited terms. For each term, test contiguous substring first with `strings.Contains`. If it fails, seek the term's runes in order anywhere in the document text. Count skips between the first and last matched rune of the first complete forward subsequence. A contiguous match contributes zero skips. Each term is checked independently, so terms may occur in any order, cross metadata fields, or reuse the same location.
3. If all terms match by the previous rule, the document is a legacy term match unless the whole-query equality or substring tier already applies. If a term has no legacy match, it must match an indexed vocabulary word at a positive edit distance within its budget. Count the minimum distance among eligible words in that document. A legacy term contributes zero edits and its legacy skip count. A corrected term contributes its edit distance and zero skips. A document is a typo term match if each term matches by one of these rules and at least one requires an edit.
4. A query term qualifies for typo matching only when every rune is a Unicode letter and its length is at least four runes. The limit is one edit for four through seven runes and two for eight or more. The distance counts one edit for one rune insertion, deletion, substitution, or adjacent-rune transposition. Use optimal string alignment distance with its adjacent-transposition recurrence on runes. Comparison uses the lowercased runes directly, including accents. Terms containing punctuation, numbers, or combining marks continue to use legacy matching.

### Indexed query evaluation

1. Locate whole-text equality in the sorted documents by binary search. Collect the equal rows in document-ID order until the result limit or the equal range ends. If there are 25 results, finish.
2. Check contiguous substring using the legacy candidate visitor. Collect substring hits that are outside the equality range in document-ID order. Once 25 results have been collected, finish. Otherwise collect the best legacy term matches from the same candidate visitor, excluding those already selected. Rank the legacy term matches by skips and document ID. Retain up to the number of open result slots. If the result list reaches 25, finish.
3. The legacy candidate visitor requires the presence of every distinct rune in the query terms. If any rune is absent in the dictionary, the candidate set is empty. Otherwise visit the shortest required posting set in ID order and check each ID against the other required postings before invoking the visitor. A true legacy match always contains these runes. Run the exact substring or subsequence check on the resulting candidates to enforce the full match rule.
4. For each typo-eligible term with budget `k`, find word candidates using the word postings. When at least `3*k+1` adjacent-rune-pair positions are available in the query term, choose that many positions by increasing posting length, with position as the tie-break. Take the union of those postings. An edit, including transposition, can destroy at most three adjacent-rune-pair occurrences from the query. Otherwise choose `k+1` rune positions in the same way and union their postings. One edit can remove at most one query rune occurrence. An absent posting has length zero. Repeated positions belonging to the same rune or pair count as distinct occurrences when selecting positions, and each candidate word is processed only once.
5. Reject a word candidate if its rune count differs from the term's by more than `k`. Verify the remainder with `boundedWordDistance`, keeping only distances from one through `k`. Use a banded optimal string alignment recurrence: pairwise prefix distance is the minimum over insertion, deletion, substitution or equality, and a distance-one transposition from the two-shorter prefixes when the last two runes are swapped. Distances outside the permitted band or above the limit can be treated as `k+1`.
6. For each verified word, use its document postings to record the lowest distance for this term per document. The union of these document IDs is the candidate set for the typo tier. Apply the per-term matching and ranking rules to these candidates. A document is returned only once, and only in its strongest tier. Keep up to the remaining result slots. Use bounded ranking storage for scored results, and apply no candidate or posting truncation that could change the top 25.

## 4. Behavior scenarios

The scenarios below extend the existing directory cases for legacy ranking, whitespace, result ownership, snapshot publication, and cancellation in [Directory library](library.md).

| ID | Given | When | Then |
| --- | --- | --- | --- |
| TC-01 | Entries `atlas wind` keyed `z`, `the atlas wind` keyed `b`, `wind atlas` keyed `c`, `a_tlas w_ind` keyed `d`, and `atlsa wind` keyed `a` | Search for `atlas wind` | Returns `z`, `b`, `c`, `d`, `a`, in that order. |
| TC-02 | The title `Война и мир`, series `Catalog`, and author `Lem` | Search for `ctaalog`, `caxalog`, `cattalog`, `ВОЙАН`, and `  ВОЙАН\u2003LEM ` through `Directory.Search` | Each query returns the entry. Search reads the metadata once across all queries. |
| TC-03 | Search texts `atlas`, `catalogue`, and `#123` | Search for `axl`, `atxxs`, `catxlogxe`, `ctaalgoeu`, `atlsa!`, `ax1`, and `124` | Only `catxlogxe` matches, by two substitutions in `catalogue`. |
| TC-04 | Lowercased rune pairs with one insertion, deletion, replacement, or adjacent swap, plus `ca` versus `abc` | Call `boundedWordDistance` with limits one and two | The four single edits return one for both limits. `ca` versus `abc` exceeds limit two under optimal string alignment and returns three for limit two. |
| TC-05 | Titles `atlas wind` keyed `z` and `a`, `atlas w_i_n_d` keyed `b`, `atlas wend` keyed `c`, and `atlas dawn` keyed `d` | Search for `atlsa wind` | Returns `a`, `z`, `b`, `c`. All terms must match, edits rank ahead of skips, and the relative key breaks the final tie. |
| TC-06 | 30 identical `Atlas` titles with distinct keys, a distinct weaker `Atlsa daily` title, and one empty entry | Search for `atlsa` | Returns the legacy substring result and the first 24 corrected results in relative-key order, with no duplicates. |
| TC-07 | `atlas`, `at-las`, `atlas123`, and `catalogue` titles, with `atlas` as part of `the atlas` in one additional title | Search for `atlsa` and `ctaalgoue` | `atlsa` returns the standalone and whitespace-delimited `atlas` occurrences only. `ctaalgoue` finds `catalogue` through two adjacent swaps. |
| TC-08 | 200 documents with text `common`, one `unique` text containing `ž`, and an empty entry | Visit legacy candidates for a term containing `ž`, visit candidates for `common` with a visitor that returns false, and query with a canceled context | The selective visit reaches only the `ž` document in sorted ID order, the broad visit stops after one callback, and the canceled search returns nil results and the context error. |
| TC-09 | A directory with current title `atlas`, followed by a changed title `catalogue` | Warm search for `atlsa`, reindex successfully, then search for `atlsa` and `ctaalgoue` | The old spelling match disappears and the new spelling match appears with the same stable key. The search result metadata comes from the same snapshot used for matching. |

### Scale benchmark

Add `BenchmarkLibrarySearchMillion`. Generate exactly 1,000,000 in-memory `Entry` values with distinct keys, varied authors, titles and series, and a vocabulary with at least thousands of distinct words. Include a commonly recurring term and at least one rare title with known typo matches. Use deterministic data with no filesystem I/O. Use build, selective, common, and typo subbenchmarks. Check that the known searches produce the expected result count and first key, and keep generation and validation outside the timed intervals.

Time construction separately from warm search. Report allocations for each subbenchmark. Report the approximate retained heap of one built index as `index-B`, measured by the difference in live heap before and after building and garbage-collecting with the fixture and the built index still reachable. Use a prebuilt snapshot for the three warm benchmarks. Run the benchmark explicitly with `go test ./internal/library -run '^$' -bench '^BenchmarkLibrarySearchMillion$' -benchtime=1x -benchmem`. Record measurements on the test machine without a fixed latency or memory pass threshold.

## 5. Scope

This specification covers in-memory search for the existing library contract. Keyboard-layout correction, transliteration, diacritic folding, persistent indexing, incremental updates, and TUI changes are outside its scope.
