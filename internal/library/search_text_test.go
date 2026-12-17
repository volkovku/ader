package library

import (
	"reflect"
	"slices"
	"testing"

	"ader/internal/book"
)

func TestTC01_SearchTextOrdersAuthorsBeforeTitle(t *testing.T) {
	entry := Entry{Metadata: book.Metadata{
		Authors: []string{"Ursula K. Le Guin", "Stanislaw Lem"},
		Title:   "A Shared World",
	}}

	if got, want := entry.SearchText(), "Ursula K. Le Guin Stanislaw Lem A Shared World"; got != want {
		t.Errorf("SearchText() = %q, want %q", got, want)
	}
}

func TestTC02_SearchTextNormalizesWhitespaceWithoutMutatingEntry(t *testing.T) {
	entry := Entry{
		ID: EntryID{Source: "catalog", Key: "42"},
		Metadata: book.Metadata{
			Authors:      []string{"\t", "  Лев\u00a0\tТолстой\n", "Лев Толстой"},
			Title:        "\nВойна   и\tмир! ",
			SeriesNumber: book.ParseSeriesNumber("2", false),
		},
	}
	original := entry
	original.Metadata.Authors = slices.Clone(entry.Metadata.Authors)
	original.Metadata.SeriesNumber = book.ParseSeriesNumber("2", false)

	if got, want := entry.SearchText(), "Лев Толстой Лев Толстой Война и мир!"; got != want {
		t.Errorf("SearchText() = %q, want %q", got, want)
	}
	if !reflect.DeepEqual(entry, original) {
		t.Errorf("entry after SearchText() = %+v, want %+v", entry, original)
	}
}

func TestTC03_SearchTextWithOnlyAuthors(t *testing.T) {
	entry := Entry{Metadata: book.Metadata{
		Authors: []string{"Катя Лёвин"},
		Title:   " \t",
	}}

	if got, want := entry.SearchText(), "Катя Лёвин"; got != want {
		t.Errorf("SearchText() = %q, want %q", got, want)
	}
}

func TestTC04_SearchTextWithOnlyTitle(t *testing.T) {
	entry := Entry{Metadata: book.Metadata{Title: "Dune"}}

	if got, want := entry.SearchText(), "Dune"; got != want {
		t.Errorf("SearchText() = %q, want %q", got, want)
	}
}

func TestTC05_SearchTextWithZeroEntry(t *testing.T) {
	var entry Entry

	if got, want := entry.SearchText(), ""; got != want {
		t.Errorf("SearchText() = %q, want %q", got, want)
	}
}

func TestTC06_SearchTextWithBlankMetadata(t *testing.T) {
	entry := Entry{Metadata: book.Metadata{
		Authors: []string{"", "\u00a0"},
		Title:   " \t\n",
	}}

	if got, want := entry.SearchText(), ""; got != want {
		t.Errorf("SearchText() = %q, want %q", got, want)
	}
}
