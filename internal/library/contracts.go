package library

import (
	"context"
	"errors"
	"time"

	"ader/internal/book"
)

// SourceID identifies a catalog source and must be unique among libraries used together.
type SourceID string

// EntryID identifies an entry within a source. Both parts are opaque.
type EntryID struct {
	Source SourceID
	Key    string
}

// Entry describes a catalog item and its available bibliographic metadata.
type Entry struct {
	ID            EntryID
	Metadata      book.Metadata
	seriesWidth   int
	libraryRating uint8
}

// IndexStatus describes the last successful index.
type IndexStatus struct {
	Indexed          bool
	BookCount        int
	IndexedAt        time.Time
	INPX             bool
	SkippedINPXFiles int
	SkippedINPXRows  int
}

type IndexStage uint8

const (
	IndexReadingINPX IndexStage = iota + 1
	IndexBuilding
)

type IndexProgress struct {
	Stage   IndexStage
	Percent uint8 // Stage-local percentage, from 0 to 100 inclusive.
}

type BookOrder uint8

const (
	BookOrderSource BookOrder = iota
	BookOrderAuthor
	BookOrderSeries
	BookOrderTitle
)

type BookScope uint8

const (
	BookScopeAll BookScope = iota
	BookScopeTitle
	BookScopeAuthor
	BookScopeSeries
)

// Library searches and opens books from one catalog source and manages its index.
type Library interface {
	// ID returns the source's non-empty, stable identity.
	ID() SourceID

	// Search returns unique matches in descending relevance. Callers must pass
	// a non-nil context. A blank query returns zero results.
	Search(ctx context.Context, query string) ([]Entry, error)

	// SearchAuthors returns matching author names in descending relevance.
	SearchAuthors(ctx context.Context, query string) ([]string, error)

	// SearchSeries returns matching series names in descending relevance.
	SearchSeries(ctx context.Context, query string) ([]string, error)

	// SearchTitles returns books with matching metadata titles in descending relevance.
	SearchTitles(ctx context.Context, query string) ([]Entry, error)

	// BooksByAuthor returns the author's books in title order.
	BooksByAuthor(ctx context.Context, name string) ([]Entry, error)

	// BooksBySeries returns the series' books in series number order.
	BooksBySeries(ctx context.Context, name string) ([]Entry, error)

	// Open loads the book for a source-qualified search result. Callers must
	// pass a non-nil context and can use errors.Is to check ErrEntryNotFound.
	Open(ctx context.Context, id EntryID) (*book.Book, error)

	// Reindex refreshes the catalog index. Callers must pass a non-nil context.
	Reindex(ctx context.Context) error

	// Status returns the current index status.
	Status() IndexStatus
}

// SearchResultLimit caps All and Title book queries and Authors and Series name
// queries. It does not apply to books listed within an author or series group.
const SearchResultLimit = 500

// ErrEntryNotFound indicates that an entry ID is invalid or absent from the source.
var ErrEntryNotFound = errors.New("library entry not found")

// ErrInvalidDirectory indicates that a directory source has an invalid root.
var ErrInvalidDirectory = errors.New("invalid library directory")

var ErrInvalidINPX = errors.New("invalid INPX catalog")
