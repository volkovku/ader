// Package fb2 reads FictionBook documents and ZIP archives containing them.
package fb2

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ader/internal/book"
)

// Open reads an FB2 file or the single FB2 member of a ZIP archive.
func Open(path string) (*book.Book, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".fb2":
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return decode(f)
	case ".zip":
		z, err := zip.OpenReader(path)
		if err != nil {
			return nil, err
		}
		defer z.Close()
		var member *zip.File
		for _, f := range z.File {
			if !f.FileInfo().IsDir() && strings.EqualFold(filepath.Ext(f.Name), ".fb2") {
				if member != nil {
					return nil, fmt.Errorf("archive contains multiple FB2 files")
				}
				member = f
			}
		}
		if member == nil {
			return nil, fmt.Errorf("archive contains no FB2 file")
		}
		f, err := member.Open()
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return decode(f)
	default:
		return nil, fmt.Errorf("expected an .fb2 or .zip file")
	}
}
