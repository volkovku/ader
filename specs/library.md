# Directory library

## 1. Context and assumptions

A library is a catalog with a source-qualified identity and a shared interface for search and opening books. This specification implements one source backed by a directory. An instance holds the last successful index in memory. The directory can contain standalone FB2 files, ZIP archives supported by the FB2 importer, and EPUB files.

## 2. Package, model and interfaces

The Go module is `ader`. Package `ader/internal/library` defines the contracts in `internal/library/contracts.go`, the implementation in `internal/library/directory.go` and `internal/library/search_text.go`, and the corresponding tests in `internal/library/directory_test.go` and `internal/library/search_text_test.go`.

```go
type SourceID string

type EntryID struct {
    Source SourceID
    Key    string
}

type Entry struct {
    ID          EntryID
    Metadata    book.Metadata
    seriesWidth int
}

type IndexStatus struct {
    Indexed   bool
    BookCount int
    IndexedAt time.Time
}

type Library interface {
    ID() SourceID
    Search(ctx context.Context, query string) ([]Entry, error)
    Open(ctx context.Context, id EntryID) (*book.Book, error)
    Reindex(ctx context.Context) error
    Status() IndexStatus
}

const SearchResultLimit = 25

var ErrEntryNotFound = errors.New("library entry not found")
var ErrInvalidDirectory = errors.New("invalid library directory")

type directoryBookReader interface {
    ReadMetadata(path string) (book.Metadata, error)
    Open(path string) (*book.Book, error)
}

type Directory struct {
    root   string
    id     SourceID
    reader directoryBookReader

    mu       sync.Mutex
    index    *directoryIndex
    indexing chan struct{}
}

type directoryIndex struct {
    status  IndexStatus
    entries []directoryEntry
    keys    map[string]struct{}
}

type directoryEntry struct {
    entry Entry
    text  string
}
```

`NewDirectory(root string) (*Directory, error)` constructs a `*Directory` that implements `Library`. Both an empty input path and an existing non-directory root return errors matching `ErrInvalidDirectory`, at construction and indexing respectively. Preserve underlying filesystem and book-opening errors through wrapping.

`func (entry Entry) SearchText() string` returns the display-case text used to build the search index. Extend `book.Metadata` in `internal/book/book.go` with `Series string`. Implement extraction in `internal/fb2/metadata.go` and `internal/epub/metadata.go`. The real reader delegates to `bookfile.ReadMetadata` and `bookfile.Open`. The private reader port allows deterministic tests of read and refresh behavior.

## 3. Execution logic and invariants

### Construction, identity and opening

1. Reject an empty root string. Otherwise resolve it with `filepath.Abs` and store the result, without accessing the directory. Use the prefix `directory:` followed by the absolute path as the source ID. The same cleaned absolute path identifies the same source.
2. Use the slash-separated relative path under the root as the key. Keys are non-empty, unique within a snapshot and stable across scans for files at the same path. Treat both parts of the ID as opaque.
3. For every context operation, return its existing error before source I/O. Callers supply a non-nil context. Check for cancellation while walking, indexing and searching, after blocking reads, and before publication or return. Preserve `context.Canceled` and `context.DeadlineExceeded` under `errors.Is`.
4. For `Open`, reject an empty key or foreign source with `ErrEntryNotFound` before indexing. A request with the correct source and a non-empty key acquires the index on demand. Check that the key exists in that snapshot before opening it with the existing book reader. Return `ErrEntryNotFound` for an absent key. A book deleted or changed since indexing is handled by the normal file opener. Errors return a nil book.

### Building and publishing the index

1. `Search` trims and collapses Unicode whitespace in the query. A blank query returns zero results and performs no directory or book I/O. A non-blank query acquires the index, triggering the initial scan if needed. `Reindex` always starts a new scan, even before the first search. Concurrent scans are serialized. A caller waiting for a scan can cancel independently. While no snapshot exists, concurrent lazy callers wait and reuse the first successful snapshot. When a snapshot exists, searches and opens can use it during a refresh.
2. Check that the root is a directory. Walk it recursively using `fs.WalkDir(os.DirFS(root), ".", ...)`. The root path can resolve through a symlink. Skip symlinks and other non-regular entries encountered inside the root. Recognize formats with `bookfile.Format`, including case-insensitive extensions. A directory traversal error aborts the scan.
3. Read metadata for each supported regular file using the metadata-only reader. Skip individual files whose metadata cannot be read. Keep files whose metadata was read successfully even if some or all fields are empty. Each file contributes at most one book to the count.
4. Calculate the width of integer numbers by named series across all indexed formats. Group by series name with whitespace normalized and lowercased. For each group take the maximum of the number of decimal digits in its book count and the length of its longest digit-only number. Include books without a number in the count. Apply padding only to nonempty ASCII digit-only numbers in named series. Leave the source number in `book.Metadata` intact. Preserve other number forms verbatim in search text.
5. Precompute the lowercased search text for each entry. Publish one immutable snapshot with its key set and status after a complete successful scan. An empty successful index has `Indexed == true` and `BookCount == 0`. Set `IndexedAt` to the completion time in UTC. A failed or canceled scan leaves the previous snapshot and status in place. If there is no previous snapshot, the next access can retry.
6. `Status` returns the current snapshot status without reading files or waiting for the scan to finish. Before the first successful scan it returns the zero value. Search results own their author slices so callers cannot mutate the index.

### Reading series metadata

- FB2 reads through the end of `title-info` to capture all authors, including authors after a sequence. It does not read the body. Take the first valid numbered sequence in document order, including nested sequences, and use that sequence's own name and number. If none are numbered, take the first named sequence. Existing number parsing remains in effect.
- EPUB reads the package metadata without reading spine content. Use the first eligible numbered `belongs-to-collection` (its type is absent, `series`, or `set`) and its refined `group-position`. Next prefer the Calibre series if its `calibre:series_index` is valid. If neither format provides a number, use the first eligible named collection, then `calibre:series`. Use the name and number from the same source. EPUB hierarchical positions and Calibre decimal positions retain their existing parsing.

### Search text and matching

1. Normalize Unicode whitespace with `strings.Fields` and join fields with a single ASCII space. Keep the display case, accents, punctuation, and repeated author names. Omit blank authors. Join authors with `, `.
2. Form the series block from its optional name and optional `#` followed by the number, separated by a space when both are present. Left-pad eligible numbers with zeroes to the entry's series width.
3. Join the nonempty author, series and title blocks, in order, with `. `. Do not append a final separator. Return an empty string if all blocks are absent.
4. Lowercase the normalized query with `strings.ToLower`. An empty entry text cannot match. Rank a full match first and a contiguous substring match second. Otherwise split the query into whitespace-delimited terms. Each term must match in the entry text, either contiguously or by finding its runes in order with gaps. Terms can match in any order. For a noncontiguous term, count the skipped runes between its first and last matched rune using the first complete forward subsequence. Contiguous terms contribute zero skips. Among these fuzzy matches prefer fewer total skips.
5. Break relevance ties by the lowercased search text and then by the relative key, both lexicographically. Consider the entire snapshot and return at most `SearchResultLimit` unique entries. A successful search with no results can return a nil or empty slice. A failed search returns nil results.

## 4. Test scenarios

| ID | Given | When | Then |
| --- | --- | --- | --- |
| TC-01 | Two authors, a named numbered series and a title | Call `SearchText` | Returns `Ursula K. Le Guin, Stanislaw Lem. Cycle #02. A Shared World` when the width is 2. |
| TC-02 | Unicode whitespace, a repeated author, and a number without a series name | Call `SearchText` | Returns `Лев Толстой, Лев Толстой. #2. Война и мир!` and preserves the input. |
| TC-03 | Only one author | Call `SearchText` | Returns the author without a separator. |
| TC-04 | Only a title | Call `SearchText` | Returns the title as normalized. |
| TC-05 | A zero entry | Call `SearchText` | Returns an empty string. |
| TC-06 | Blank author and title fields and a named series with no number | Call `SearchText` | Returns only the normalized series name. |
| TC-07 | A nested uppercase FB2, a supported ZIP, an EPUB, an unsupported text file, and a malformed supported file | Construct the library, then search | Construction and blank search leave status uninitialized. The first non-blank search indexes the three valid books and returns stable IDs. A result opens through the book reader. |
| TC-08 | Two series with ten or more books, gaps in integer positions, a missing position, and a decimal or hierarchical position | Search by series | Pads integer positions to the larger of count width and maximum integer length within each series. Noninteger text and original metadata are preserved. |
| TC-09 | More than 25 entries including a stronger match late in traversal and tied matches | Search | Returns exactly 25 entries, including the late match first, with deterministic tie order and the full count in status. |
| TC-10 | Matches containing Cyrillic author, series, and title fields | Search with mixed case, missing letters and reordered terms | Matches against all fields with Unicode lowercase and subsequence matching. An unrelated query returns zero entries. |
| TC-11 | No files, then additions and removals | Call `Reindex` before searching, search after changes, then call `Reindex` again | The empty scan is indexed with count zero. Changes are visible after successful refresh only. Count and timestamp refer to the current snapshot. |
| TC-12 | An existing snapshot and a blocked refresh with controllable metadata reads | Search and read status during refresh, then cancel refresh | Both access the old snapshot. Cancellation leaves its results and state intact. |
| TC-13 | Concurrent first searches, one canceled while waiting | Release the successful scan | Other searches share one completed scan. The canceled waiter returns its context error. |
| TC-14 | Missing root followed by a valid directory at that path, then a later traversal error | Search and reindex | Failed first attempt leaves zero status, a later search succeeds, and a failed refresh preserves the successful snapshot. Empty constructor path and non-directory root match `ErrInvalidDirectory`. |
| TC-15 | Invalid, foreign, unknown or removed entry IDs and a canceled context | Open entries | The specified context and not-found errors take precedence. Opening a known file that fails to load returns the underlying error. |
| TC-16 | A search result and a second search for the same entry | Mutate the first result's authors | Later results and search text are unaffected. |
| TC-17 | A symlink pointing to a supported file or nested directory | Search the real root | The target appears only if it is independently visited through a regular path. |
| TC-18 | FB2 metadata with a nested numbered series and authors after it | Read header metadata | Returns the inner series and all authors without reading past the end of `title-info`. An unnumbered sequence supplies its name. |
| TC-19 | EPUB modern and Calibre series metadata | Read package metadata | Extracts the paired name and number, prefers the eligible numbered modern collection, and supports named collections without positions. |

## 5. Scope

This increment provides the directory backend and extends the shared Go contract. Terminal and command-line integration, persistent indexes, filesystem watching, INPX import, and adding plain-text import are outside this increment.
