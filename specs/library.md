# Library contracts

## 1. Context and assumptions

A library is a catalog backed by a source such as a directory or a directory with an INPX index. Consumers use the same Go interface to find and open books from either source. Fuzzy search takes a single query that can contain author names, the title, or terms from both.

Each `Library` represents one source. Consumers can use several libraries together and distinguish entries by their source-qualified IDs. The source supplies bibliographic data through the existing `book.Metadata` model and opens reading content as a logical `book.Book`.

## 2. Package, model and interface

The Go module is `ader`. Package `library` lives at `ader/internal/library`. Put the types, interface, and sentinel in `internal/library/contracts.go`, the search text method in `internal/library/search_text.go`, and its unit tests in `internal/library/search_text_test.go`.

```go
type SourceID string

type EntryID struct {
    Source SourceID
    Key    string
}

type Entry struct {
    ID       EntryID
    Metadata book.Metadata
}

type Library interface {
    ID() SourceID
    Search(ctx context.Context, query string) ([]Entry, error)
    Open(ctx context.Context, id EntryID) (*book.Book, error)
}

var ErrEntryNotFound = errors.New("library entry not found")
```

`book` refers to `ader/internal/book`. The model fields use Go's default representation without serialization tags. `Entry.SearchText` has the signature `func (entry Entry) SearchText() string`.

## 3. Behavior and invariants

### Identity and metadata

- `Library.ID()` returns a non-empty ID that stays the same for the lifetime of the library. Source IDs must be unique among libraries used together.
- Every returned `Entry.ID.Source` equals the library's `ID()`. The non-empty `Entry.ID.Key` identifies one entry in that source and remains stable across searches while the entry exists. Both parts are opaque and compare using exact Go string equality.
- `book.Metadata` may contain any available title, authors in catalog order, and optional series number. The zero value represents missing bibliographic data. Different entries can have identical metadata.

### Search text

1. Read `entry.Metadata.Authors` in their stored order, then `entry.Metadata.Title`.
2. Split each value into fields with `strings.Fields` and preserve field order. This removes leading and trailing Unicode whitespace, collapses consecutive whitespace, and omits blank values.
3. Join the fields with one ASCII space. With no fields, return `""`. Preserve case, accents, punctuation, and repeated author names. Leave the entry and its metadata unmodified.

### Searching and opening

- Callers pass a non-nil context to `Search` and `Open`. If the context is already done, return its error before doing source I/O. When cancellation or a deadline interrupts work, return an error matching `context.Canceled` or `context.DeadlineExceeded` through `errors.Is`.
- `Search` treats empty and Unicode-whitespace-only queries as successful searches with zero results and performs no source I/O in those cases. For other queries, perform fuzzy matching over each entry's single `SearchText` string. Author-only, title-only, and combined queries use the same search operation. Entries with empty search text have no match for a non-blank query.
- A successful search has a nil error and returns each matching ID at most once in descending relevance according to the backend's matcher. The backend determines the matching algorithm, thresholds and tie order. A successful search with no matches may return a nil or empty slice. A failed search returns a nil slice and an error.
- `Open` accepts the source-qualified ID from a search result and returns a non-nil logical book with a nil error on success. A zero or foreign source ID, an empty key, or an unknown entry returns a nil book and an error matching `ErrEntryNotFound` through `errors.Is`. Context errors take precedence when the context is already done. For a known entry that fails to load, return a nil book and an error describing the source or decoding failure.

## 4. Unit test scenarios

| ID | Given | When | Then |
| --- | --- | --- | --- |
| TC-01 | An entry with authors `[]string{"Ursula K. Le Guin", "Stanislaw Lem"}` and title `"A Shared World"` | Call `entry.SearchText()` | It returns `"Ursula K. Le Guin Stanislaw Lem A Shared World"`. |
| TC-02 | An entry with authors `[]string{"\t", "  Лев\u00a0\tТолстой\n", "Лев Толстой"}` and title `"\nВойна   и\tмир! "` | Call `entry.SearchText()` | It returns `"Лев Толстой Лев Толстой Война и мир!"`. The metadata fields retain the original values. |
| TC-03 | An entry with authors `[]string{"Катя Лёвин"}` and a blank title | Call `entry.SearchText()` | It returns `"Катя Лёвин"`. |
| TC-04 | An entry with a nil author slice and title `"Dune"` | Call `entry.SearchText()` | It returns `"Dune"`. |
| TC-05 | A zero-valued `Entry` | Call `entry.SearchText()` | It returns `""`. |
| TC-06 | An entry with authors `[]string{"", "\u00a0"}` and title `" \t\n"` | Call `entry.SearchText()` | It returns `""`. |

## 5. Out of scope

- Directory traversal, INPX parsing, archive member resolution, and concrete fuzzy matching.
- Library configuration, persistence, search across multiple sources, and terminal or command-line integration.
