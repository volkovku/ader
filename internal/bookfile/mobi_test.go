package bookfile_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ader/internal/book"
	"ader/internal/bookfile"
	"ader/internal/mobi/mobitest"
	"ader/internal/tui/chapters"
	"ader/internal/tui/reader"
)

func TestOpenMOBI(t *testing.T) {
	fixture := mobitest.Book{Title: "Original", Updated: " Новая книга ", Authors: []string{" First ", " ", "Second"}, Locale: 0x419, Text: [][]byte{[]byte("<h1>Глава</h1><p>Начало</p>")}}
	path := fixture.Write(t, t.TempDir(), "book.MoBi")
	b, err := bookfile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	located, err := bookfile.OpenLocation(context.Background(), book.Location{Path: path})
	if err != nil || !reflect.DeepEqual(located, b) {
		t.Fatalf("located book = %+v, %v", located, err)
	}
	if b.Title != "Новая книга" || b.Language != "ru" || !reflect.DeepEqual(b.Authors, []string{"First", "Second"}) {
		t.Fatalf("metadata = %+v", b)
	}
	source := reader.ReadingLines(b)
	entries := chapters.TocChapters(source, b.TOC)
	if len(entries) != 1 || entries[0].Title != "Глава" || source[len(source)-1].Text != "Начало" {
		t.Fatalf("chapters = %+v, lines = %+v", entries, source)
	}
}

func TestOpenMOBIErrors(t *testing.T) {
	dir := t.TempDir()
	input := mobitest.Book{Text: [][]byte{[]byte("<p>Text</p>")}}
	for _, tc := range []struct {
		name, reason string
		data         []byte
	}{
		{"short", "MOBI", []byte("short")},
		{"offset", "MOBI", append(input.Bytes()[:78], make([]byte, 16)...)},
		{"KF8", "KF8", mobitest.Book{Version: 8, Text: input.Text}.Bytes()},
		{"DRM", "DRM", mobitest.Book{Encryption: 2, Text: input.Text}.Bytes()},
		{"unknown", "encoding", mobitest.Book{Encoding: 999, Text: input.Text}.Bytes()},
		{"empty", "content", mobitest.Book{Text: [][]byte{[]byte("<p> </p>")}}.Bytes()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, tc.name+".mobi")
			if err := os.WriteFile(path, tc.data, 0600); err != nil {
				t.Fatal(err)
			}
			if b, err := bookfile.Open(path); b != nil || err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("open = %+v, %v, want %s error", b, err, tc.reason)
			}
		})
	}
}
