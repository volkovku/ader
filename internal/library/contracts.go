package library

import (
	"context"
	"errors"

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
	ID       EntryID
	Metadata book.Metadata
}

// Library searches and opens books from one catalog source.
type Library interface {
	// ID returns the source's non-empty, stable identity.
	ID() SourceID

	// Search returns unique matches in descending relevance. Callers must pass
	// a non-nil context. A blank query returns zero results.
	Search(ctx context.Context, query string) ([]Entry, error)

	// Open loads the book for a source-qualified search result. Callers must
	// pass a non-nil context and can use errors.Is to check ErrEntryNotFound.
	Open(ctx context.Context, id EntryID) (*book.Book, error)
}

// ErrEntryNotFound indicates that an entry ID is invalid or absent from the source.
var ErrEntryNotFound = errors.New("library entry not found")
