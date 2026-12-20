package library

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"ader/internal/book"
)

func TestTC01_NameSearchUsesOnlyGroupedNames(t *testing.T) {
	dir, reads := newNameTestDirectory(t, map[string]book.Metadata{
		"a.fb2": {Title: "Lem Earthsea", Authors: []string{" Le\tGuin ", "LE GUIN", "Lem"}, Series: "Earthsea"},
		"b.fb2": {Title: "Unique Phantom", Authors: []string{"  LE\tGUIN "}, Series: " EARTHSEA ", SeriesNumber: book.ParseSeriesNumber("42", false)},
	})

	authors := assertNameSearch(t, dir.SearchAuthors, "  lE gUIN ", "Le Guin")
	authors[0] = "Changed author"
	assertNameSearch(t, dir.SearchAuthors, "Le Guin", "Le Guin")
	assertNameSearch(t, dir.SearchAuthors, "lem", "Lem")
	series := assertNameSearch(t, dir.SearchSeries, "eatrhsea", "Earthsea")
	series[0] = "Changed series"
	assertNameSearch(t, dir.SearchSeries, "earthsea", "Earthsea")
	assertNameSearch(t, dir.SearchSeries, "erths")
	assertNameSearch(t, dir.SearchAuthors, "phantom")
	assertNameSearch(t, dir.SearchSeries, "phantom")
	assertNameSearch(t, dir.SearchAuthors, "earthsea")
	assertNameSearch(t, dir.SearchSeries, "lem")
	assertNameSearch(t, dir.SearchSeries, "42")

	assertSearchKeys(t, dir, "phantom", "b.fb2")
	for _, key := range []string{"a.fb2", "b.fb2"} {
		if got := reads[key]; got != 1 {
			t.Errorf("metadata reads for %s = %d, want 1", key, got)
		}
	}
}

func TestTC02_BooksByAuthorUsesExactNameAndTitleOrder(t *testing.T) {
	dir, _ := newNameTestDirectory(t, map[string]book.Metadata{
		"a.fb2": {Title: "Zoo", Authors: []string{"Le Guin", "LE GUIN", "Lem"}},
		"b.fb2": {Title: "  atlas ", Authors: []string{"Le Guin"}},
		"c.fb2": {Title: "ATLAS", Authors: []string{"Le Guin"}},
	})

	entries := assertNamedBookKeys(t, dir, dir.BooksByAuthor, " LE\tGUIN ", "b.fb2", "c.fb2", "a.fb2")
	assertNamedBookKeys(t, dir, dir.BooksByAuthor, "Lem", "a.fb2")
	assertNamedBookKeys(t, dir, dir.BooksByAuthor, "Le Gui")

	if got := entries[0].Metadata.Authors; !slices.Equal(got, []string{"Le Guin"}) {
		t.Fatalf("first entry authors = %v, want [Le Guin]", got)
	}
	entries[0].Metadata.Authors[0] = "Changed author"
	again := assertNamedBookKeys(t, dir, dir.BooksByAuthor, "Le Guin", "b.fb2", "c.fb2", "a.fb2")
	if got := again[0].Metadata.Authors; !slices.Equal(got, []string{"Le Guin"}) {
		t.Errorf("first entry authors after mutation = %v, want [Le Guin]", got)
	}
}

func TestTC03_BooksBySeriesUsesExactNameAndNumberOrder(t *testing.T) {
	dir, _ := newNameTestDirectory(t, map[string]book.Metadata{
		"a.fb2": {Title: "Zebra", Authors: []string{"Adams"}, Series: "Chronicle", SeriesNumber: book.ParseSeriesNumber("2", false)},
		"b.fb2": {Title: "Alpha", Authors: []string{"Baker"}, Series: " CHRONICLE", SeriesNumber: book.ParseSeriesNumber("10", false)},
		"c.fb2": {Title: "Beta", Authors: []string{"Carver"}, Series: "chronicle ", SeriesNumber: book.ParseSeriesNumber("2", false)},
		"d.fb2": {Title: "Aardvark", Authors: []string{"Davis"}, Series: "Chronicle"},
	})

	entries := assertNamedBookKeys(t, dir, dir.BooksBySeries, " CHRONICLE ", "c.fb2", "a.fb2", "b.fb2", "d.fb2")
	wantTitles := []string{"Beta", "Zebra", "Alpha", "Aardvark"}
	for i, entry := range entries {
		if got := entry.Metadata.Title; got != wantTitles[i] {
			t.Errorf("title at index %d = %q, want %q", i, got, wantTitles[i])
		}
	}
	assertNamedBookKeys(t, dir, dir.BooksBySeries, "Chronicle 2")

	first := entries[0].Metadata
	if first.SeriesNumber == nil || !slices.Equal(first.Authors, []string{"Carver"}) {
		t.Fatalf("first entry metadata = %+v, want Carver and a series number", first)
	}
	*first.SeriesNumber = *book.ParseSeriesNumber("99", false)
	first.Authors[0] = "Changed author"
	again := assertNamedBookKeys(t, dir, dir.BooksBySeries, "Chronicle", "c.fb2", "a.fb2", "b.fb2", "d.fb2")
	metadata := again[0].Metadata
	if metadata.SeriesNumber == nil || metadata.SeriesNumber.String() != "2" || !slices.Equal(metadata.Authors, []string{"Carver"}) {
		t.Errorf("first entry metadata after mutation = %+v, want Carver and series number 2", metadata)
	}

	t.Run("fractional and hierarchical numbers", func(t *testing.T) {
		dir, _ := newNameTestDirectory(t, map[string]book.Metadata{
			"a.fb2": {Series: "Decimal", SeriesNumber: book.ParseSeriesNumber("2.2", false)},
			"b.fb2": {Series: "Decimal", SeriesNumber: book.ParseSeriesNumber("2.10", false)},
			"c.fb2": {Series: "Hierarchy", SeriesNumber: book.ParseSeriesNumber("2.10", true)},
			"d.fb2": {Series: "Hierarchy", SeriesNumber: book.ParseSeriesNumber("2.2", true)},
		})
		assertNamedBookKeys(t, dir, dir.BooksBySeries, "Decimal", "b.fb2", "a.fb2")
		assertNamedBookKeys(t, dir, dir.BooksBySeries, "Hierarchy", "d.fb2", "c.fb2")
	})
}

func TestTC04_NameSearchLimitsResultsAndBookLookupReturnsAllMembers(t *testing.T) {
	const nameCount = SearchResultLimit + 20
	metadata := make(map[string]book.Metadata, nameCount*2)
	wantNames := []string{"Common"}
	var wantKeys []string
	for i := 0; i < nameCount; i++ {
		name := fmt.Sprintf("Common %03d", i)
		key := fmt.Sprintf("book-%03d.fb2", i)
		metadata[key] = book.Metadata{Title: "Same Title", Authors: []string{"Common", name}, Series: "Common"}
		metadata[fmt.Sprintf("variant-%03d.fb2", i)] = book.Metadata{Series: name}
		wantKeys = append(wantKeys, key)
		if i < SearchResultLimit-1 {
			wantNames = append(wantNames, name)
		}
	}
	if len(wantNames) != SearchResultLimit || len(wantKeys) <= SearchResultLimit {
		t.Fatalf("name fixture has %d names and %d members, want %d names and more than %d members",
			len(wantNames), len(wantKeys), SearchResultLimit, SearchResultLimit)
	}
	dir, _ := newNameTestDirectory(t, metadata)

	assertNameSearch(t, dir.SearchAuthors, "Common", wantNames...)
	assertNameSearch(t, dir.SearchSeries, "Common", wantNames...)
	assertNamedBookKeys(t, dir, dir.BooksByAuthor, "Common", wantKeys...)
	assertNamedBookKeys(t, dir, dir.BooksBySeries, "Common", wantKeys...)
}

func TestTC05_NameMethodsCheckContextBeforeLazyIndexing(t *testing.T) {
	dir, reads := newNameTestDirectory(t, map[string]book.Metadata{
		"a.fb2": {Title: "Nameless"},
	})
	ctx := context.Background()
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	const blank = " \t\u2003 "

	checkNameCall := func(t *testing.T, call func(context.Context, string) ([]string, error)) {
		t.Helper()
		if got, err := call(ctx, blank); len(got) != 0 || err != nil {
			t.Errorf("blank call = %v, %v, want zero results and nil error", got, err)
		}
		if got, err := call(canceled, blank); got != nil || !errors.Is(err, context.Canceled) {
			t.Errorf("canceled blank call = %v, %v, want nil and context.Canceled", got, err)
		}
	}
	checkBookCall := func(t *testing.T, call func(context.Context, string) ([]Entry, error)) {
		t.Helper()
		if got, err := call(ctx, blank); len(got) != 0 || err != nil {
			t.Errorf("blank call = %v, %v, want zero results and nil error", got, err)
		}
		if got, err := call(canceled, blank); got != nil || !errors.Is(err, context.Canceled) {
			t.Errorf("canceled blank call = %v, %v, want nil and context.Canceled", got, err)
		}
	}

	t.Run("SearchAuthors", func(t *testing.T) { checkNameCall(t, dir.SearchAuthors) })
	t.Run("SearchSeries", func(t *testing.T) { checkNameCall(t, dir.SearchSeries) })
	t.Run("BooksByAuthor", func(t *testing.T) { checkBookCall(t, dir.BooksByAuthor) })
	t.Run("BooksBySeries", func(t *testing.T) { checkBookCall(t, dir.BooksBySeries) })
	if status := dir.Status(); status != (IndexStatus{}) || len(reads) != 0 {
		t.Fatalf("before nonblank calls status = %+v and metadata reads = %v, want unindexed and no reads", status, reads)
	}

	assertNameSearch(t, dir.SearchAuthors, "absent")
	assertNameSearch(t, dir.SearchSeries, "absent")
	assertNamedBookKeys(t, dir, dir.BooksByAuthor, "absent")
	assertNamedBookKeys(t, dir, dir.BooksBySeries, "absent")
	if status := dir.Status(); !status.Indexed || status.BookCount != 1 || reads["a.fb2"] != 1 {
		t.Errorf("after nonblank calls status = %+v and metadata reads = %v, want one indexed book read once", status, reads)
	}

	missing := newTestDirectory(t, filepath.Join(t.TempDir(), "missing"))
	for _, call := range []struct {
		name string
		run  func(context.Context, string) ([]string, error)
	}{{"SearchAuthors", missing.SearchAuthors}, {"SearchSeries", missing.SearchSeries}} {
		if got, err := call.run(ctx, "absent"); got != nil || !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s on missing directory = %v, %v, want nil and os.ErrNotExist", call.name, got, err)
		}
	}
	for _, call := range []struct {
		name string
		run  func(context.Context, string) ([]Entry, error)
	}{{"BooksByAuthor", missing.BooksByAuthor}, {"BooksBySeries", missing.BooksBySeries}} {
		if got, err := call.run(ctx, "absent"); got != nil || !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s on missing directory = %v, %v, want nil and os.ErrNotExist", call.name, got, err)
		}
	}
}

func TestTC06_NameIndexesFollowPublishedRefreshes(t *testing.T) {
	dir, _ := newNameTestDirectory(t, map[string]book.Metadata{
		"book.fb2": {Title: "Old catalog", Authors: []string{"Lem"}, Series: "Chronicle"},
	})
	ctx := context.Background()
	assertSearchKeys(t, dir, "old catalog", "book.fb2")
	before := dir.Status()

	refresh, cancel := context.WithCancel(ctx)
	defer cancel()
	dir.reader = stubBookReader{readMetadata: func(string) (book.Metadata, error) {
		cancel()
		return book.Metadata{Title: "New catalog", Authors: []string{"Le Guin"}, Series: "Earthsea"}, nil
	}}
	if err := dir.Reindex(refresh); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Reindex = %v, want context.Canceled", err)
	}
	if got := dir.Status(); got != before {
		t.Errorf("status after canceled Reindex = %+v, want %+v", got, before)
	}
	assertNameSearch(t, dir.SearchAuthors, "Lem", "Lem")
	assertNameSearch(t, dir.SearchSeries, "Chronicle", "Chronicle")
	assertNamedBookKeys(t, dir, dir.BooksByAuthor, "Lem", "book.fb2")
	assertNamedBookKeys(t, dir, dir.BooksBySeries, "Chronicle", "book.fb2")
	assertSearchKeys(t, dir, "old catalog", "book.fb2")

	if err := dir.Reindex(ctx); err != nil {
		t.Fatal(err)
	}
	assertNameSearch(t, dir.SearchAuthors, "Lem")
	assertNameSearch(t, dir.SearchSeries, "Chronicle")
	assertNamedBookKeys(t, dir, dir.BooksByAuthor, "Lem")
	assertNamedBookKeys(t, dir, dir.BooksBySeries, "Chronicle")
	assertNameSearch(t, dir.SearchAuthors, "Le Guin", "Le Guin")
	assertNameSearch(t, dir.SearchSeries, "Earthsea", "Earthsea")
	assertNamedBookKeys(t, dir, dir.BooksByAuthor, "Le Guin", "book.fb2")
	assertNamedBookKeys(t, dir, dir.BooksBySeries, "Earthsea", "book.fb2")
	assertSearchKeys(t, dir, "new catalog", "book.fb2")
}

func newNameTestDirectory(t *testing.T, metadata map[string]book.Metadata) (*Directory, map[string]int) {
	t.Helper()
	root := t.TempDir()
	for key := range metadata {
		writeLibraryFile(t, root, key, "")
	}
	dir := newTestDirectory(t, root)
	reads := make(map[string]int)
	dir.reader = stubBookReader{
		readMetadata: func(path string) (book.Metadata, error) {
			key := filepath.Base(path)
			reads[key]++
			return metadata[key], nil
		},
		open: func(path string) (*book.Book, error) {
			t.Errorf("unexpected book open for %q", path)
			return nil, errors.New("unexpected book open")
		},
	}
	return dir, reads
}

func assertNameSearch(t *testing.T, search func(context.Context, string) ([]string, error), query string, want ...string) []string {
	t.Helper()
	got, err := search(context.Background(), query)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("name search for %q = %v, %v, want %v and nil error", query, got, err, want)
	}
	return got
}

func assertNamedBookKeys(t *testing.T, dir *Directory, lookup func(context.Context, string) ([]Entry, error), name string, want ...string) []Entry {
	t.Helper()
	entries, err := lookup(context.Background(), name)
	if err != nil {
		t.Fatalf("books for %q: %v", name, err)
	}
	keys := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.ID.Source != dir.ID() {
			t.Errorf("source for %q = %q, want %q", entry.ID.Key, entry.ID.Source, dir.ID())
		}
		keys = append(keys, entry.ID.Key)
	}
	if !slices.Equal(keys, want) {
		t.Fatalf("book keys for %q = %v, want %v", name, keys, want)
	}
	return entries
}
