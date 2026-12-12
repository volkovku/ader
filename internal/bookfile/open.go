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

func opener(path string) func(string) (*book.Book, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".fb2", ".zip":
		return fb2.Open
	case ".epub":
		return epub.Open
	default:
		return nil
	}
}

func Supports(path string) bool { return opener(path) != nil }

func Open(path string) (*book.Book, error) {
	open := opener(path)
	if open == nil {
		return nil, fmt.Errorf("expected an .fb2, .zip or .epub file")
	}
	return open(path)
}
