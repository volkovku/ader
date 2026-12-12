package fb2

import (
	"archive/zip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"

	"ader/internal/book"

	"golang.org/x/text/encoding/charmap"
)

func TestReadMetadataStopsAfterSeriesNumber(t *testing.T) {
	const prefix = `<?xml version="1.0" encoding="windows-1251"?>
	  <FictionBook><description><title-info>
	    <book-title>Название</book-title>
	    <author><first-name>Анна</first-name><last-name>Иванова</last-name></author>
	    <author><nickname>Борис</nickname></author>
	    <annotation><p>Пропускаем описание.</p></annotation>
	    <sequence name="Цикл"><sequence name="Серия" number="2"/></sequence>`
	data, err := charmap.Windows1251.NewEncoder().String(prefix)
	if err != nil {
		t.Fatal(err)
	}
	in := io.MultiReader(strings.NewReader(data), iotest.ErrReader(errors.New("read past the series number")))
	got, err := readMetadata(in)
	want := book.Metadata{
		Title: "Название", Authors: []string{"Анна Иванова", "Борис"},
		SeriesNumber: book.ParseSeriesNumber("2", false),
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("metadata = %+v, error = %v, want %+v", got, err, want)
	}
}

func TestReadMetadataFromZIP(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "book.zip")
	file, err := os.Create(filename)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(file)
	member, err := z.Create("books/book.FB2")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(member, `<FictionBook><description><title-info>
	  <author><nickname>Author</nickname></author><book-title>Archived book</book-title>
	  </title-info></description><body>`); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := ReadMetadata(filename)
	want := book.Metadata{Title: "Archived book", Authors: []string{"Author"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("metadata = %+v, error = %v, want %+v", got, err, want)
	}
}
