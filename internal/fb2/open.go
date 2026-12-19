// Package fb2 reads FictionBook documents and ZIP archives containing them.
package fb2

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"ader/internal/book"
)

// Open reads an FB2 file or the single FB2 member of a ZIP archive.
func Open(path string) (*book.Book, error) {
	return readDocument(path, decode)
}

func OpenReader(in io.Reader) (*book.Book, error) {
	return decode(in)
}

// ReadMetadata reads the book title and authors without decoding the book body.
func ReadMetadata(path string) (book.Metadata, error) {
	return readDocument(path, readMetadata)
}

func readDocument[T any](path string, read func(io.Reader) (T, error)) (T, error) {
	var zero T
	switch strings.ToLower(filepath.Ext(path)) {
	case ".fb2":
		f, err := os.Open(path)
		if err != nil {
			return zero, err
		}
		defer f.Close()
		return read(f)
	case ".zip":
		z, err := zip.OpenReader(path)
		if z != nil {
			defer z.Close()
		}
		if err != nil {
			return zero, err
		}
		var member *zip.File
		for _, f := range z.File {
			if !f.FileInfo().IsDir() && strings.EqualFold(filepath.Ext(f.Name), ".fb2") {
				if member != nil {
					return zero, fmt.Errorf("archive contains multiple FB2 files")
				}
				member = f
			}
		}
		if member == nil {
			return zero, fmt.Errorf("archive contains no FB2 file")
		}
		f, err := member.Open()
		if err != nil {
			return zero, err
		}
		defer f.Close()
		return read(f)
	default:
		return zero, fmt.Errorf("expected an .fb2 or .zip file")
	}
}
