# Library author and series lookup

## 1. Context and assumptions

Each library source exposes independent searches for author names and series names. Callers can use a returned name to retrieve the group's books. Both lookups use the directory's in-memory snapshot alongside the existing book search.

## 2. Go contracts

In module `ader`, package `ader/internal/library`, add these methods to `Library` in `internal/library/contracts.go` and implement them on `*Directory` in `internal/library/name_index.go`.

```go
SearchAuthors(ctx context.Context, query string) ([]string, error)
SearchSeries(ctx context.Context, query string) ([]string, error)
BooksByAuthor(ctx context.Context, name string) ([]Entry, error)
BooksBySeries(ctx context.Context, name string) ([]Entry, error)
```

In `internal/library/directory.go`, extend `directoryIndex` with `authors, series *nameIndex`. Define the following private contracts in `name_index.go`.

```go
type nameGroup struct {
    name string
    offsets []int
}

type nameIndex struct {
    groups []nameGroup
    byKey map[string]int
    search *searchIndex
}

func buildNameIndexes(ctx context.Context, entries []Entry) (authors, series *nameIndex, err error)
```

Extract `func buildSearchDocuments(ctx context.Context, documents []searchDocument) (*searchIndex, error)` in `internal/library/search_index.go` to let the name indexes use the same search algorithm as book search. It takes ownership of the documents slice and may sort it in place. Keep `buildSearchIndex` as the entry point for book search. Tests belong in `internal/library/name_index_test.go`. Use existing context and scan errors. Context arguments are non-nil.

## 3. Execution logic and invariants

[Word-level library search](library-word-search.md) supersedes the name-search matching and ranking below. Exact group membership and book ordering are unchanged.

1. A group key is the lowercase name after whitespace normalization with `normalizeWhitespace`. Use each individual metadata author and each metadata series name as inputs. Skip empty keys. Within one entry, include an author key only once. Series keys are shared across authors.
2. The display name is the whitespace-normalized spelling from the lexicographically smallest entry key in the group. When this entry repeats a normalized author key with different spellings, keep the first spelling in its metadata author list.
3. Store the offsets of all group members. Order author-group offsets by normalized lowercase book title, then by entry key. Order series-group offsets by `SeriesNumber.Compare`, then use the same title and entry key order. All comparisons are ascending. The existing number comparison places missing numbers last and supports fractional and hierarchical numbers. An empty title sorts as an empty string.
4. Build a search document per group, with the normalized lowercase group key as its text and key and its group offset as `entryIndex`. Build both name indexes from finalized entries during `Directory.scan`, before snapshot publication. The existing book index uses the same documents, postings, and ranking as before this change. A successful refresh publishes all indexes together. A failed or canceled refresh leaves the previous snapshot available.
5. Each public method first checks the context, then normalizes the string argument using the group-key rule. A blank argument returns zero results without acquiring or building a snapshot. A nonblank argument acquires the same lazy snapshot as `Search` and propagates an acquisition error.
6. Each name search runs the existing search algorithm on its respective group documents and materializes display names in the returned order into a caller-owned slice. The existing exact, substring, subsequence, and typo ranking applies, including the 25-result limit. Neither series numbers nor other metadata contribute to name matches.
7. Each book lookup uses exact group-key equality and returns all group members in their stored order, with no search result limit. An absent key returns zero results. Clone entry metadata with the same ownership guarantees as `Directory.Search`.
8. Check for cancellation during index construction before and after sorting, throughout build and query loops, and before returning. On cancellation, return nil results and the context error. After publication, all indexes are immutable, and each call uses the acquired snapshot for the full operation. Warm calls reuse it without reopening books or rescanning the directory.

## 4. Behavior scenarios

| ID | Given | When | Then |
| --- | --- | --- | --- |
| TC-01 | Entries with author names `Le Guin`, `Lem`, and `  LE\tGUIN `, and series names `Earthsea` and ` EARTHSEA `. The smallest key has the title `Lem Earthsea` and lists `Le Guin` and `Lem` as coauthors. Another entry has the title `Unique Phantom` and series number 42. | Search for `  lE gUIN ` in authors, `eatrhsea` in series, `phantom` in both indexes, `earthsea` in authors, `lem` in series, and `42` in series. | The name searches return `Le Guin` and `Earthsea` first and only once. The rest return zero results. Metadata is read once per entry across all calls. |
| TC-02 | Books keyed `a.fb2`, `b.fb2`, and `c.fb2`, with titles `Zoo`, `  atlas `, and `ATLAS`, all credited to `Le Guin`. The first repeats the name in a different case and lists `Lem` as coauthor. | Look up books by ` LE\tGUIN `, `Lem`, and `Le Gui`. Edit the returned authors slice of the first result and repeat the lookup. | Key order is `b.fb2`, `c.fb2`, `a.fb2` for Le Guin and only `a.fb2` for Lem. The partial name gives zero books and the edit is invisible to later calls. |
| TC-03 | Books in variants of the series `Chronicle`, with series numbers 2, 10, 2, and absent, titles `Zebra`, `Alpha`, `Beta`, and `Aardvark`, and distinct authors. | Look up books by ` CHRONICLE ` and by `Chronicle 2`. | Chronicle results have titles `Beta`, `Zebra`, `Alpha`, `Aardvark` in order. The other lookup returns zero books. |
| TC-04 | 30 distinct books each in the series `Common` and each credited to `Common` plus a distinct author `Common NN`. Also index 30 distinct series `Common NN`. | Search for `Common` in both indexes and look up its books in both. | Each name search returns `Common` first, then the first 24 matching variant names in normalized lexical order. Each book lookup returns all 30 members. |
| TC-05 | A fresh directory containing a supported file with missing author and series names. | Call all four methods with whitespace, then with a pre-canceled context and whitespace, then with a live context and an absent name. | The blank live calls return zero results and leave the directory unindexed. Canceled calls return nil and `context.Canceled`. Absent names return zero results after indexing. |
| TC-06 | One indexed book with author `Lem` and series `Chronicle`. Its metadata then changes to author `Le Guin` and series `Earthsea`. | Reindex with a canceled context, read the old groups, then reindex successfully and query both old and new names in both indexes and both book lookups. | The canceled refresh preserves old results. After success, the old names no longer match, the new names and memberships are available, and the entry key is unchanged. |

## 5. Scope

This feature covers the Go library API and directory indexing. The TUI and persistent storage are outside its scope.
