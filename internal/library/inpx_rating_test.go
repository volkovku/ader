package library

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func ratingDefaultSchemaRow(author, title, file, keyword, rating string) string {
	return inpxRow(author, "", title, "", "", file, "", file+"-libid", "0", "fb2", "", "", rating, keyword)
}

func TestTC01_INPXLibraryRatingsPreservePresentZeroAndScores(t *testing.T) {
	root := t.TempDir()
	writeZipMembers(t, filepath.Join(root, "default.inpx"),
		zipTestEntry{name: "default.inp", data: tableText(
			ratingDefaultSchemaRow("Rating Author", "Rating Zero", "zero", "unrelated keyword zero", "0"),
			ratingDefaultSchemaRow("Rating Author", "Rating Five", "five", "unrelated keyword five", "5"),
		)},
	)

	schema := []byte("title;LiBrAtE;AUTHOR;FILE;EXT;DEL;KEYWORDS")
	writeZipMembers(t, filepath.Join(root, "reordered.inpx"),
		zipTestEntry{name: "structure.info", data: schema},
		zipTestEntry{name: "reordered.inp", data: tableText(
			inpxRow("Rating One", "1", "Rating Author", "one", "fb2", "0", "keyword one"),
			inpxRow("Rating Two", "2", "Rating Author", "two", "fb2", "0", "keyword two"),
			inpxRow("Rating Three", "\u2003 3 \u3000", "Rating Author", "three", "fb2", "0", "keyword three"),
			inpxRow("Rating Four", "4", "Rating Author", "four", "fb2", "0", "keyword four"),
		)},
	)

	dir := newTestDirectory(t, root)
	entries := searchCatalog(t, dir, "Rating")
	if len(entries) != 6 {
		t.Fatalf("Search(Rating) returned %d entries, want 6: %+v", len(entries), entries)
	}

	want := map[string]struct {
		score uint8
		text  string
	}{
		"default.zip\x00zero.fb2":    {score: 0, text: "Rating Author. Rating Zero"},
		"default.zip\x00five.fb2":    {score: 5, text: "Rating Author. Rating Five"},
		"reordered.zip\x00one.fb2":   {score: 1, text: "Rating Author. Rating One"},
		"reordered.zip\x00two.fb2":   {score: 2, text: "Rating Author. Rating Two"},
		"reordered.zip\x00three.fb2": {score: 3, text: "Rating Author. Rating Three"},
		"reordered.zip\x00four.fb2":  {score: 4, text: "Rating Author. Rating Four"},
	}
	for key, expected := range want {
		entry := entryByKey(t, entries, key)
		score, ok := entry.LibraryRating()
		if !ok || score != expected.score {
			t.Errorf("entry %q LibraryRating() = (%d, %t), want (%d, true)", key, score, ok, expected.score)
		}
		if got := entry.SearchText(); got != expected.text {
			t.Errorf("entry %q SearchText() = %q, want %q without rating", key, got, expected.text)
		}
		if strings.Contains(entry.SearchText(), "LIBRATE") {
			t.Errorf("entry %q SearchText() leaked rating metadata: %q", key, entry.SearchText())
		}
	}

	status := dir.Status()
	if !status.Indexed || !status.INPX || status.BookCount != 6 || status.SkippedINPXFiles != 0 || status.SkippedINPXRows != 0 {
		t.Fatalf("INPX status = %+v, want indexed six-book catalog without warnings", status)
	}
}

func TestTC02_INPXInvalidAndMissingRatingsStayAbsent(t *testing.T) {
	t.Run("invalid and missing values", func(t *testing.T) {
		root := t.TempDir()
		schema := []byte("AUTHOR;TITLE;FILE;EXT;DEL;LIBRATE")
		writeZipMembers(t, filepath.Join(root, "catalog.inpx"),
			zipTestEntry{name: "structure.info", data: schema},
			zipTestEntry{name: "catalog.inp", data: tableText(
				inpxRow("Rating Author", "Missing Field", "omitted", "fb2", "0"),
				inpxRow("Rating Author", "Empty Field", "empty", "fb2", "0", ""),
				inpxRow("Rating Author", "Whitespace", "space", "fb2", "0", " \t\u2003 "),
				inpxRow("Rating Author", "Negative", "neg", "fb2", "0", "-1"),
				inpxRow("Rating Author", "Too High", "high", "fb2", "0", "6"),
				inpxRow("Rating Author", "Fraction", "frac", "fb2", "0", "4.5"),
				inpxRow("Rating Author", "Leading Zero", "lead", "fb2", "0", "05"),
				inpxRow("Rating Author", "Non ASCII Digit", "nonascii", "fb2", "0", "\u0665"),
				inpxRow("Rating Author", "Bad", "bad", "fb2", "0", "bad"),
			)},
		)

		dir := newTestDirectory(t, root)
		entries := searchCatalog(t, dir, "Rating")
		files := []string{"omitted", "empty", "space", "neg", "high", "frac", "lead", "nonascii", "bad"}
		if len(entries) != len(files) {
			t.Fatalf("Search(Rating) returned %d entries, want %d: %+v", len(entries), len(files), entries)
		}
		for _, file := range files {
			key := "catalog.zip\x00" + file + ".fb2"
			entry := entryByKey(t, entries, key)
			score, ok := entry.LibraryRating()
			if ok || score != 0 {
				t.Errorf("entry %q LibraryRating() = (%d, %t), want (0, false)", key, score, ok)
			}
		}
		status := dir.Status()
		if !status.Indexed || !status.INPX || status.BookCount != len(files) ||
			status.SkippedINPXFiles != 0 || status.SkippedINPXRows != 0 {
			t.Fatalf("status = %+v, want %d accepted books with no rating-related skips", status, len(files))
		}
	})

	t.Run("schema without LIBRATE", func(t *testing.T) {
		root := t.TempDir()
		schema := []byte("AUTHOR;TITLE;FILE;EXT;DEL")
		writeZipMembers(t, filepath.Join(root, "catalog.inpx"),
			zipTestEntry{name: "structure.info", data: schema},
			zipTestEntry{name: "catalog.inp", data: tableText(
				inpxRow("Plain Author", "No Rating Column", "plain", "fb2", "0"),
			)},
		)
		dir := newTestDirectory(t, root)
		entries := searchCatalog(t, dir, "No Rating")
		if len(entries) != 1 {
			t.Fatalf("Search(No Rating) returned %d entries, want 1: %+v", len(entries), entries)
		}
		score, ok := entries[0].LibraryRating()
		if ok || score != 0 {
			t.Errorf("entry without rating column LibraryRating() = (%d, %t), want (0, false)", score, ok)
		}
		status := dir.Status()
		if !status.Indexed || !status.INPX || status.BookCount != 1 ||
			status.SkippedINPXFiles != 0 || status.SkippedINPXRows != 0 {
			t.Fatalf("status = %+v, want one accepted book without warnings", status)
		}
	})

	t.Run("ordinary directory book", func(t *testing.T) {
		root := t.TempDir()
		writeLibraryFile(t, root, "ordinary.fb2", fb2Fixture("Ordinary Book Without Rating", ""))
		dir := newTestDirectory(t, root)
		entries := searchCatalog(t, dir, "Ordinary")
		if len(entries) != 1 {
			t.Fatalf("Search(Ordinary) returned %d entries, want 1: %+v", len(entries), entries)
		}
		score, ok := entries[0].LibraryRating()
		if ok || score != 0 {
			t.Errorf("directory entry LibraryRating() = (%d, %t), want (0, false)", score, ok)
		}
		status := dir.Status()
		if !status.Indexed || status.INPX || status.BookCount != 1 ||
			status.SkippedINPXFiles != 0 || status.SkippedINPXRows != 0 {
			t.Fatalf("directory status = %+v, want one ordinary book without warnings", status)
		}
	})
}

func TestTC03_INPXRatingCarriesAcrossQueriesDuplicatesAndOrdering(t *testing.T) {
	root := t.TempDir()
	schema := []byte("AUTHOR;TITLE;SERIES;SERNO;FILE;EXT;DEL;LIBRATE")
	writeZipMembers(t, filepath.Join(root, "catalog.inpx"),
		zipTestEntry{name: "structure.info", data: schema},
		zipTestEntry{name: "catalog.inp", data: tableText(
			inpxRow("Shared Author", "Zulu Common", "Shared Series", "2", "shared/rated", "fb2", "0", "4"),
			inpxRow("Shared Author", "Alpha Common", "Shared Series", "3", "shared/unrated", "fb2", "0", ""),
			inpxRow("Shared Author", "Duplicate Common", "Shared Series", "9", "shared/rated", "fb2", "0", "1"),
		)},
	)

	dir := newTestDirectory(t, root)
	ctx := context.Background()
	const (
		ratedKey   = "catalog.zip\x00shared/rated.fb2"
		unratedKey = "catalog.zip\x00shared/unrated.fb2"
	)

	requireSet := func(label string, entries []Entry) {
		t.Helper()
		if len(entries) != 2 {
			t.Fatalf("%s returned %d entries, want 2: %+v", label, len(entries), entries)
		}
		seen := make(map[string]bool, 2)
		for _, entry := range entries {
			if seen[entry.ID.Key] {
				t.Errorf("%s returned duplicate key %q", label, entry.ID.Key)
			}
			seen[entry.ID.Key] = true
			wantScore, wantPresent := uint8(0), false
			switch entry.ID.Key {
			case ratedKey:
				wantScore, wantPresent = 4, true
			case unratedKey:
				wantScore, wantPresent = 0, false
			default:
				t.Errorf("%s returned unexpected key %q", label, entry.ID.Key)
				continue
			}
			score, ok := entry.LibraryRating()
			if ok != wantPresent || score != wantScore {
				t.Errorf("%s entry %q LibraryRating() = (%d, %t), want (%d, %t)",
					label, entry.ID.Key, score, ok, wantScore, wantPresent)
			}
			if entry.ID.Key == ratedKey && entry.Metadata.Title != "Zulu Common" {
				t.Errorf("%s winner title = %q, want first duplicate Zulu Common", label, entry.Metadata.Title)
			}
		}
		for _, key := range []string{ratedKey, unratedKey} {
			if !seen[key] {
				t.Errorf("%s missing entry %q", label, key)
			}
		}
	}

	requireOrder := func(label string, entries []Entry, wantKeys ...string) {
		t.Helper()
		if len(entries) != len(wantKeys) {
			t.Fatalf("%s returned %d entries, want %d", label, len(entries), len(wantKeys))
		}
		for index, wantKey := range wantKeys {
			if entries[index].ID.Key != wantKey {
				t.Errorf("%s order = %q at %d, want %q", label, entries[index].ID.Key, index, wantKey)
			}
		}
		requireSet(label, entries)
	}

	all := searchCatalog(t, dir, "Common")
	requireSet("Search(Common)", all)

	titles, err := dir.SearchTitles(ctx, "Common")
	if err != nil {
		t.Fatalf("SearchTitles(Common): %v", err)
	}
	requireSet("SearchTitles(Common)", titles)

	byAuthor := searchCatalog(t, dir, "Shared Author")
	requireSet("Search(Shared Author)", byAuthor)
	authorBooks, err := dir.BooksByAuthor(ctx, "Shared Author")
	if err != nil {
		t.Fatalf("BooksByAuthor(Shared Author): %v", err)
	}
	requireOrder("BooksByAuthor", authorBooks, unratedKey, ratedKey)

	seriesBooks, err := dir.BooksBySeries(ctx, "Shared Series")
	if err != nil {
		t.Fatalf("BooksBySeries(Shared Series): %v", err)
	}
	requireOrder("BooksBySeries", seriesBooks, ratedKey, unratedKey)

	ordered, _, err := dir.FindBooks(ctx, "Common", BookScopeAll, BookOrderTitle)
	if err != nil {
		t.Fatalf("FindBooks(Common, title order): %v", err)
	}
	requireOrder("FindBooks(Common, title order)", ordered, unratedKey, ratedKey)

	groupOrdered, _, err := dir.FindBooks(ctx, "Shared Author", BookScopeAuthor, BookOrderTitle)
	if err != nil {
		t.Fatalf("FindBooks(Shared Author, title order): %v", err)
	}
	requireOrder("FindBooks(Shared Author, title order)", groupOrdered, unratedKey, ratedKey)

	unratedByNumber := searchCatalog(t, dir, "3")
	if len(unratedByNumber) != 1 || unratedByNumber[0].ID.Key != unratedKey {
		t.Fatalf("Search(3) = %+v, want only %q", unratedByNumber, unratedKey)
	}
	if score, ok := unratedByNumber[0].LibraryRating(); ok || score != 0 {
		t.Errorf("Search(3) entry %q LibraryRating() = (%d, %t), want (0, false)", unratedKey, score, ok)
	}

	for _, query := range []string{"1", "4", "Duplicate"} {
		if results := searchCatalog(t, dir, query); len(results) != 0 {
			t.Errorf("Search(%q) returned %+v, want no rating or duplicate matches", query, results)
		}
	}
	status := dir.Status()
	if !status.Indexed || !status.INPX || status.BookCount != 2 ||
		status.SkippedINPXFiles != 0 || status.SkippedINPXRows != 0 {
		t.Fatalf("status = %+v, want two deduplicated books without warnings", status)
	}
}
