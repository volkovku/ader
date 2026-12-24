// Package bookexport converts logical books to standalone book files.
package bookexport

import (
	"context"
	"io"

	"ader/internal/book"
)

type Field string

const (
	File         Field = "File"
	Title        Field = "Title"
	Author       Field = "Author"
	Series       Field = "Series"
	SeriesNumber Field = "Series Number"
)

// Format lists the editable metadata in display order. File is common to all formats.
type Format struct {
	Name, Suffix string
	Fields       []Field
}

// Document pairs read-only logical content with detached bibliographic metadata.
type Document struct {
	Book     *book.Book
	Filename string
	Metadata book.Metadata
}

// Exporter validates metadata and writes one complete book without closing the stream.
type Exporter interface {
	Format() Format
	Validate(book.Metadata) error
	Write(context.Context, io.Writer, Document) error
}

type FB2ZIP struct{}
type EPUB struct{}
type MOBI struct{}

func (FB2ZIP) Format() Format {
	return Format{Name: "FB2.ZIP", Suffix: ".fb2.zip", Fields: []Field{Title, Author, Series, SeriesNumber}}
}
func (EPUB) Format() Format {
	return Format{Name: "EPUB", Suffix: ".epub", Fields: []Field{Title, Author, Series, SeriesNumber}}
}
func (MOBI) Format() Format {
	return Format{Name: "MOBI", Suffix: ".mobi", Fields: []Field{Title, Author}}
}

func (FB2ZIP) Validate(meta book.Metadata) error { return FB2{}.Validate(meta) }
