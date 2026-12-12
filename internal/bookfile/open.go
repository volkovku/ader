// Package bookfile dispatches supported ebook files to their format readers.
package bookfile

import (
	"fmt"
	"path/filepath"
	"strings"

	"ader/internal/book"
	"ader/internal/epub"
	"ader/internal/fb2"
)

type format struct {
	label    string
	open     func(string) (*book.Book, error)
	metadata func(string) (book.Metadata, error)
}

func formatOf(path string) format {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".fb2", ".zip":
		return format{"FB2", fb2.Open, fb2.ReadMetadata}
	case ".epub":
		return format{"EPUB", epub.Open, epub.ReadMetadata}
	default:
		return format{}
	}
}

// Format returns the display label for a supported path, or an empty string.
func Format(path string) string { return formatOf(path).label }

func Open(path string) (*book.Book, error) {
	open := formatOf(path).open
	if open == nil {
		return nil, fmt.Errorf("expected an .fb2, .zip or .epub file")
	}
	return open(path)
}

func ReadMetadata(path string) (book.Metadata, error) {
	read := formatOf(path).metadata
	if read == nil {
		return book.Metadata{}, fmt.Errorf("expected an .fb2, .zip or .epub file")
	}
	return read(path)
}
