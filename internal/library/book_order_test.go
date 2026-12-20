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

func findBookKeys(t *testing.T, dir *Directory, text string, scope BookScope, order BookOrder) []Entry {
	t.Helper()
	entries, _, err := dir.FindBooks(context.Background(), text, scope, order)
	if err != nil {
		t.Fatalf("FindBooks(%q, scope %d, order %d): %v", text, scope, order, err)
	}
	for _, entry := range entries {
		if entry.ID.Source != dir.ID() {
			t.Errorf("FindBooks(%q, scope %d, order %d) entry %q source = %q, want %q",
				text, scope, order, entry.ID.Key, entry.ID.Source, dir.ID())
		}
	}
	return entries
}

func assertFindBookKeys(t *testing.T, dir *Directory, text string, scope BookScope, order BookOrder, want ...string) []Entry {
	t.Helper()
	entries := findBookKeys(t, dir, text, scope, order)
	keys := make([]string, len(entries))
	for i, entry := range entries {
		keys[i] = entry.ID.Key
	}
	if !slices.Equal(keys, want) {
		t.Fatalf("FindBooks(%q, scope %d, order %d) keys = %v, want %v",
			text, scope, order, keys, want)
	}
	return entries
}

func entryKeys(entries []Entry) []string {
	keys := make([]string, len(entries))
	for i, entry := range entries {
		keys[i] = entry.ID.Key
	}
	return keys
}

func TestTC01_BookOrderComparatorChains(t *testing.T) {
	metadata := map[string]book.Metadata{
		"a-2.fb2":  {Title: "Beta needle", Authors: []string{"Author B"}, Series: "Series Y", SeriesNumber: book.ParseSeriesNumber("2", false)},
		"a-10.fb2": {Title: "Alpha needle", Authors: []string{"Author B"}, Series: "Series Y", SeriesNumber: book.ParseSeriesNumber("10", false)},

		"author-case-z.fb2": {Title: "Gamma needle", Authors: []string{"  author\tb "}, Series: "Series X"},
		"author-case-a.fb2": {Title: "Delta needle", Authors: []string{"AUTHOR B"}, Series: "Series A"},

		"series-case-z.fb2": {Title: "Epsilon needle", Authors: []string{"Author B"}, Series: "  SERIES\tA "},
		"series-case-a.fb2": {Title: "Zeta needle", Authors: []string{"Author A"}, Series: "series a"},

		"number-decimal-a.fb2": {Title: "Number needle", Authors: []string{"Author C"}, Series: "Decimal", SeriesNumber: book.ParseSeriesNumber("2.2", false)},
		"number-decimal-b.fb2": {Title: "Number needle", Authors: []string{"Author C"}, Series: "Decimal", SeriesNumber: book.ParseSeriesNumber("2.10", false)},

		"hier-2-2.fb2":  {Title: "Hierarchy needle", Authors: []string{"Author D"}, Series: "Hierarchy", SeriesNumber: book.ParseSeriesNumber("2.2", true)},
		"hier-2-10.fb2": {Title: "Hierarchy needle", Authors: []string{"Author D"}, Series: "Hierarchy", SeriesNumber: book.ParseSeriesNumber("2.10", true)},

		"missing-author.fb2": {Title: "Alpha needle", Authors: []string{"", " \t "}, Series: "Shared Missing Author"},
		"present-author.fb2": {Title: "Zulu needle", Authors: []string{"Author Z"}, Series: "Shared Missing Author"},

		"missing-series.fb2": {Title: "Aardvark needle", Authors: []string{"Author E"}, SeriesNumber: book.ParseSeriesNumber("1", false)},
		"present-series.fb2": {Title: "Zzz needle", Authors: []string{"Author E"}, Series: "Zzz Series", SeriesNumber: book.ParseSeriesNumber("10", false)},

		"missing-title.fb2": {Authors: []string{"Author F needle"}, Series: "Titleless Series"},

		"title-case-a.fb2": {Title: "  ATLAS\tNEEDLE ", Authors: []string{"Author Beta"}, Series: "TSeries"},
		"title-case-z.fb2": {Title: "atlas needle", Authors: []string{"Author Alpha"}, Series: "TSeries"},

		"tie-a.fb2": {Title: "Tie needle", Authors: []string{"Tie Author"}, Series: "Tie Series", SeriesNumber: book.ParseSeriesNumber("5", false)},
		"tie-B.fb2": {Title: "Tie needle", Authors: []string{"Tie Author"}, Series: "Tie Series", SeriesNumber: book.ParseSeriesNumber("5", false)},
		"tie-z.fb2": {Title: "Tie needle", Authors: []string{"Tie Author"}, Series: "Tie Series", SeriesNumber: book.ParseSeriesNumber("5", false)},
	}
	dir, reads := newNameTestDirectory(t, metadata)
	wantAuthor := []string{
		"series-case-a.fb2",    // author a
		"title-case-z.fb2",     // author alpha
		"author-case-a.fb2",    // author b, series a, title delta
		"series-case-z.fb2",    // author b, series a, title epsilon
		"author-case-z.fb2",    // author b, series x
		"a-2.fb2",              // author b, series y, number 2
		"a-10.fb2",             // author b, series y, number 10
		"title-case-a.fb2",     // author beta
		"number-decimal-b.fb2", // author c, series decimal, number 2.10
		"number-decimal-a.fb2", // author c, series decimal, number 2.2
		"hier-2-2.fb2",         // author d, series hierarchy, number 2.2
		"hier-2-10.fb2",        // author d, series hierarchy, number 2.10
		"present-series.fb2",   // author e, series zzz series
		"missing-series.fb2",   // author e, missing series last
		"missing-title.fb2",    // author f needle
		"present-author.fb2",   // author z
		"tie-B.fb2",            // tie author, key tie-B
		"tie-a.fb2",            // tie author, key tie-a
		"tie-z.fb2",            // tie author, key tie-z
		"missing-author.fb2",   // missing author last
	}
	wantSeries := []string{
		"number-decimal-b.fb2", // decimal, number 2.10
		"number-decimal-a.fb2", // decimal, number 2.2
		"hier-2-2.fb2",         // hierarchy, number 2.2
		"hier-2-10.fb2",        // hierarchy, number 2.10
		"series-case-a.fb2",    // series a, author a
		"author-case-a.fb2",    // series a, author b, title delta
		"series-case-z.fb2",    // series a, author b, title epsilon
		"author-case-z.fb2",    // series x
		"a-2.fb2",              // series y, number 2
		"a-10.fb2",             // series y, number 10
		"present-author.fb2",   // shared missing author, author z
		"missing-author.fb2",   // shared missing author, missing author last
		"tie-B.fb2",            // tie series, key tie-B
		"tie-a.fb2",            // tie series, key tie-a
		"tie-z.fb2",            // tie series, key tie-z
		"missing-title.fb2",    // titleless series
		"title-case-z.fb2",     // tseries, author alpha
		"title-case-a.fb2",     // tseries, author beta
		"present-series.fb2",   // zzz series
		"missing-series.fb2",   // missing series last
	}
	wantTitle := []string{
		"missing-series.fb2",   // aardvark needle
		"a-10.fb2",             // alpha needle, author b
		"missing-author.fb2",   // alpha needle, missing author last
		"title-case-z.fb2",     // atlas needle, author alpha
		"title-case-a.fb2",     // atlas needle, author beta
		"a-2.fb2",              // beta needle
		"author-case-a.fb2",    // delta needle
		"series-case-z.fb2",    // epsilon needle
		"author-case-z.fb2",    // gamma needle
		"hier-2-2.fb2",         // hierarchy needle, number 2.2
		"hier-2-10.fb2",        // hierarchy needle, number 2.10
		"number-decimal-b.fb2", // number needle, number 2.10
		"number-decimal-a.fb2", // number needle, number 2.2
		"tie-B.fb2",            // tie needle, key tie-B
		"tie-a.fb2",            // tie needle, key tie-a
		"tie-z.fb2",            // tie needle, key tie-z
		"series-case-a.fb2",    // zeta needle
		"present-author.fb2",   // zulu needle
		"present-series.fb2",   // zzz needle
		"missing-title.fb2",    // missing title last, not filename fallback
	}
	for _, tc := range []struct {
		order BookOrder
		want  []string
	}{
		{BookOrderAuthor, wantAuthor},
		{BookOrderSeries, wantSeries},
		{BookOrderTitle, wantTitle},
	} {
		t.Run(fmt.Sprintf("order-%d", tc.order), func(t *testing.T) {
			// Run repeatedly to catch nondeterministic sorting or snapshot mutation.
			for run := 0; run < 3; run++ {
				assertFindBookKeys(t, dir, "needle", BookScopeAll, tc.order, tc.want...)
				assertFindBookKeys(t, dir, "needle", BookScopeTitle, tc.order, slices.DeleteFunc(slices.Clone(tc.want), func(key string) bool {
					return key == "missing-title.fb2"
				})...)
			}
		})
	}

	// The comparator must not rewrite or normalize displayed metadata.
	for _, tc := range []struct {
		key     string
		authors []string
		series  string
		number  string
		title   string
		order   BookOrder
		scope   BookScope
	}{
		{"author-case-z.fb2", []string{"  author\tb "}, "Series X", "", "Gamma needle", BookOrderAuthor, BookScopeAll},
		{"series-case-z.fb2", []string{"Author B"}, "  SERIES\tA ", "", "Epsilon needle", BookOrderSeries, BookScopeAll},
		{"title-case-a.fb2", []string{"Author Beta"}, "TSeries", "", "  ATLAS\tNEEDLE ", BookOrderTitle, BookScopeAll},
		{"number-decimal-a.fb2", []string{"Author C"}, "Decimal", "2.2", "Number needle", BookOrderSeries, BookScopeAll},
		{"missing-title.fb2", []string{"Author F needle"}, "Titleless Series", "", "", BookOrderTitle, BookScopeAll},
	} {
		t.Run("metadata-"+tc.key, func(t *testing.T) {
			entries := findBookKeys(t, dir, "needle", tc.scope, tc.order)
			index := slices.IndexFunc(entries, func(entry Entry) bool { return entry.ID.Key == tc.key })
			if index < 0 {
				t.Fatalf("FindBooks missing %q in %v", tc.key, entryKeys(entries))
			}
			entry := entries[index]
			if !slices.Equal(entry.Metadata.Authors, tc.authors) || entry.Metadata.Series != tc.series ||
				entry.Metadata.Title != tc.title {
				t.Errorf("entry %q metadata = %+v, want authors %v, series %q, title %q",
					tc.key, entry.Metadata, tc.authors, tc.series, tc.title)
			}
			gotNumber := ""
			if entry.Metadata.SeriesNumber != nil {
				gotNumber = entry.Metadata.SeriesNumber.String()
			}
			if gotNumber != tc.number {
				t.Errorf("entry %q series number = %q, want %q", tc.key, gotNumber, tc.number)
			}
		})
	}

	// The default order still uses the existing relevance entry point.
	defaultKeys := entryKeys(searchCatalog(t, dir, "needle"))
	if got := entryKeys(findBookKeys(t, dir, "needle", BookScopeAll, BookOrderSource)); !slices.Equal(got, defaultKeys) {
		t.Errorf("FindBooks default keys = %v, want Search keys %v", got, defaultKeys)
	}
	if got := entryKeys(findBookKeys(t, dir, "needle", BookScopeTitle, BookOrderSource)); !slices.Equal(got, entryKeys(mustTitleSearch(t, dir, "needle"))) {
		t.Errorf("FindBooks title default keys = %v, want SearchTitles keys", got)
	}

	// Warm calls must reuse the indexed snapshot.
	if reads["a-2.fb2"] != 1 || dir.Status().BookCount != len(metadata) {
		t.Errorf("metadata reads = %v, status = %+v, want one read per book", reads, dir.Status())
	}

	// Isolated comparator cases use entry keys in the opposite lexical order
	// from the expected comparator result, so a missing comparison step cannot
	// hide behind the final entry-key tie-break.
	t.Run("second author key", func(t *testing.T) {
		secondAuthor, _ := newNameTestDirectory(t, map[string]book.Metadata{
			"author-aa.fb2": {
				Title: "Tied Needle", Authors: []string{"Same Author", "Beta"},
				Series: "Tied Series", SeriesNumber: book.ParseSeriesNumber("1", false),
			},
			"author-zz.fb2": {
				Title: "Tied Needle", Authors: []string{" same\tauthor ", "Alpha"},
				Series: "Tied Series", SeriesNumber: book.ParseSeriesNumber("1", false),
			},
		})
		for _, order := range []BookOrder{BookOrderAuthor, BookOrderSeries, BookOrderTitle} {
			assertFindBookKeys(t, secondAuthor, "needle", BookScopeAll, order, "author-zz.fb2", "author-aa.fb2")
		}
	})

	t.Run("missing number after tied earlier keys", func(t *testing.T) {
		missingNumber, _ := newNameTestDirectory(t, map[string]book.Metadata{
			"number-z.fb2": {
				Title: "Tied Needle", Authors: []string{"Number Author"}, Series: "Number Series",
				SeriesNumber: book.ParseSeriesNumber("2", false),
			},
			"number-m.fb2": {
				Title: "Tied Needle", Authors: []string{"Number Author"}, Series: "Number Series",
				SeriesNumber: book.ParseSeriesNumber("10", false),
			},
			"number-a.fb2": {
				Title: "Tied Needle", Authors: []string{"Number Author"}, Series: "Number Series",
			},
		})
		for _, order := range []BookOrder{BookOrderAuthor, BookOrderSeries, BookOrderTitle} {
			assertFindBookKeys(t, missingNumber, "needle", BookScopeAll, order,
				"number-z.fb2", "number-m.fb2", "number-a.fb2")
		}
	})

	t.Run("title order series key", func(t *testing.T) {
		titleSeries, _ := newNameTestDirectory(t, map[string]book.Metadata{
			"series-z.fb2": {
				Title: "Tied Needle", Authors: []string{"Series Author"}, Series: "Alpha Series",
				SeriesNumber: book.ParseSeriesNumber("10", false),
			},
			"series-a.fb2": {
				Title: "Tied Needle", Authors: []string{"Series Author"}, Series: "Beta Series",
				SeriesNumber: book.ParseSeriesNumber("2", false),
			},
		})
		for _, order := range []BookOrder{BookOrderAuthor, BookOrderSeries, BookOrderTitle} {
			assertFindBookKeys(t, titleSeries, "needle", BookScopeAll, order, "series-z.fb2", "series-a.fb2")
			assertFindBookKeys(t, titleSeries, "needle", BookScopeTitle, order, "series-z.fb2", "series-a.fb2")
		}
	})

	t.Run("title key after tied author and series", func(t *testing.T) {
		titleTied, _ := newNameTestDirectory(t, map[string]book.Metadata{
			// Entry keys run opposite to ascending titles, and the missing-title
			// key sorts first, so only full title comparisons produce this order.
			"aaa-missing-title.fb2": {
				Authors: []string{"Tied needle Author"}, Series: "Tied needle Series",
				SeriesNumber: book.ParseSeriesNumber("5", false),
			},
			"tie-a.fb2": {
				Title: "Zeta needle", Authors: []string{"Tied needle Author"}, Series: "Tied needle Series",
				SeriesNumber: book.ParseSeriesNumber("5", false),
			},
			"tie-b.fb2": {
				Title: "Mu needle", Authors: []string{"  tied  NEEDLE\tauthor "}, Series: " tied\tneedle series ",
				SeriesNumber: book.ParseSeriesNumber("5", false),
			},
			"tie-c.fb2": {
				Title: "Alpha needle", Authors: []string{"Tied needle Author"}, Series: "Tied needle Series",
				SeriesNumber: book.ParseSeriesNumber("5", false),
			},
		})
		for _, order := range []BookOrder{BookOrderAuthor, BookOrderSeries} {
			assertFindBookKeys(t, titleTied, "needle", BookScopeAll, order,
				"tie-c.fb2", "tie-b.fb2", "tie-a.fb2", "aaa-missing-title.fb2")
			assertFindBookKeys(t, titleTied, "needle", BookScopeTitle, order,
				"tie-c.fb2", "tie-b.fb2", "tie-a.fb2")
		}
	})
}

func mustTitleSearch(t *testing.T, dir *Directory, query string) []Entry {
	t.Helper()
	entries, err := dir.SearchTitles(context.Background(), query)
	if err != nil {
		t.Fatalf("SearchTitles(%q): %v", query, err)
	}
	return entries
}

func TestTC02_BookOrderRanksAllMatchesBeforeResultLimit(t *testing.T) {
	metadata := map[string]book.Metadata{
		"late-typo.fb2": {Title: "Comman", Authors: []string{"Aaa Typo"}, Series: "Aaa Series"},
		"nonmatch.fb2":  {Title: "Aardvark", Authors: []string{"Aaa Nonmatch"}, Series: "Aaa Nonmatch"},
	}
	const exactCount = SearchResultLimit + 20
	var exactKeys []string
	for i := 0; i < exactCount; i++ {
		key := fmt.Sprintf("exact-%03d.fb2", i)
		metadata[key] = book.Metadata{
			Title:   "Common",
			Authors: []string{"Zzz Author"},
			Series:  "Zzz Series",
		}
		if i < SearchResultLimit-1 {
			exactKeys = append(exactKeys, key)
		}
	}
	wantCustom := append([]string{"late-typo.fb2"}, exactKeys...)
	if len(wantCustom) != SearchResultLimit {
		t.Fatalf("custom expectation has %d entries, want %d", len(wantCustom), SearchResultLimit)
	}
	var wantDefault []string
	for i := 0; i < SearchResultLimit; i++ {
		wantDefault = append(wantDefault, fmt.Sprintf("exact-%03d.fb2", i))
	}
	if slices.Contains(wantDefault, "late-typo.fb2") || slices.Contains(wantDefault, "nonmatch.fb2") {
		t.Fatal("default expectation unexpectedly contains late or nonmatch entry")
	}

	dir, _ := newNameTestDirectory(t, metadata)
	for _, tc := range []struct {
		name       string
		scope      BookScope
		defaultGet func() []Entry
	}{
		{name: "general", scope: BookScopeAll, defaultGet: func() []Entry { return searchCatalog(t, dir, "common") }},
		{name: "title", scope: BookScopeTitle, defaultGet: func() []Entry { return mustTitleSearch(t, dir, "common") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defaultBefore := entryKeys(tc.defaultGet())
			if !slices.Equal(defaultBefore, wantDefault) {
				t.Fatalf("default keys = %v, want %d exact matches %v", defaultBefore, SearchResultLimit, wantDefault)
			}
			for _, order := range []BookOrder{BookOrderAuthor, BookOrderSeries, BookOrderTitle} {
				custom := assertFindBookKeys(t, dir, "common", tc.scope, order, wantCustom...)
				if custom[0].ID.Key != "late-typo.fb2" {
					t.Errorf("custom order %d first key = %q, want late typo hit", order, custom[0].ID.Key)
				}
				if slices.Contains(entryKeys(custom), "nonmatch.fb2") {
					t.Errorf("custom order %d admitted nonmatching entry: %v", order, entryKeys(custom))
				}
				assertFindBookKeys(t, dir, "common", tc.scope, BookOrderSource, wantDefault...)
				if got := entryKeys(tc.defaultGet()); !slices.Equal(got, defaultBefore) {
					t.Errorf("default keys after custom order %d = %v, want unchanged %v", order, got, defaultBefore)
				}
			}
		})
	}

	t.Run("title scope remains title-only", func(t *testing.T) {
		scoped, _ := newNameTestDirectory(t, map[string]book.Metadata{
			"title-only.fb2":   {Title: "Needle", Authors: []string{"Other"}},
			"author-match.fb2": {Title: "Other", Authors: []string{"Needle"}},
			"series-match.fb2": {Title: "Other", Series: "Needle"},
			"nonmatch.fb2":     {Title: "Aardvark", Authors: []string{"Aaa"}},
		})
		wantGeneral := map[BookOrder][]string{
			BookOrderAuthor: {"author-match.fb2", "title-only.fb2", "series-match.fb2"},
			BookOrderSeries: {"series-match.fb2", "author-match.fb2", "title-only.fb2"},
			BookOrderTitle:  {"title-only.fb2", "author-match.fb2", "series-match.fb2"},
		}
		for _, order := range []BookOrder{BookOrderAuthor, BookOrderSeries, BookOrderTitle} {
			assertFindBookKeys(t, scoped, "needle", BookScopeTitle, order, "title-only.fb2")
			general := assertFindBookKeys(t, scoped, "needle", BookScopeAll, order, wantGeneral[order]...)
			if slices.Contains(entryKeys(general), "nonmatch.fb2") {
				t.Errorf("general custom order %d admitted nonmatch: %v", order, entryKeys(general))
			}
		}
		switch {
		case !slices.Equal(entryKeys(findBookKeys(t, scoped, "needle", BookScopeAll, BookOrderSource)), entryKeys(searchCatalog(t, scoped, "needle"))):
			t.Error("general default order differs from Search")
		case !slices.Equal(entryKeys(findBookKeys(t, scoped, "needle", BookScopeTitle, BookOrderSource)), entryKeys(mustTitleSearch(t, scoped, "needle"))):
			t.Error("title default order differs from SearchTitles")
		}
	})

	t.Run("opposing scan order replaces retained worst entries", func(t *testing.T) {
		const scanCount = SearchResultLimit + 50
		metadata := make(map[string]book.Metadata, scanCount)
		oppositeKey := func(i int) string {
			return fmt.Sprintf("opposite-%03d.fb2", i)
		}
		for i := 0; i < scanCount; i++ {
			metadata[oppositeKey(i)] = book.Metadata{
				Title:   fmt.Sprintf("Needle %03d", scanCount-1-i),
				Authors: []string{fmt.Sprintf("Scan %03d", i)},
				Series:  fmt.Sprintf("Series %03d", scanCount-1-i),
			}
		}
		dir, _ := newNameTestDirectory(t, metadata)
		var scannedOrder, authorOrder, titleOrder []string
		for i := 0; i < SearchResultLimit; i++ {
			scannedOrder = append(scannedOrder, oppositeKey(i))
			authorOrder = append(authorOrder, oppositeKey(i))
			titleOrder = append(titleOrder, oppositeKey(scanCount-1-i))
		}
		if len(titleOrder) != SearchResultLimit || len(authorOrder) != SearchResultLimit {
			t.Fatalf("opposing expectations have %d/%d entries, want %d", len(titleOrder), len(authorOrder), SearchResultLimit)
		}
		// The identifier scan is ascending by i while both custom key chains
		// descend through the same rows, so retaining the first 500 entries
		// cannot satisfy the custom orders: repeated root replacements are needed.
		assertFindBookKeys(t, dir, "needle", BookScopeAll, BookOrderSource, scannedOrder...)
		assertFindBookKeys(t, dir, "needle", BookScopeAll, BookOrderAuthor, authorOrder...)
		titleEntries := assertFindBookKeys(t, dir, "needle", BookScopeAll, BookOrderTitle, titleOrder...)
		for position, entry := range titleEntries {
			if got, want := entry.Metadata.Title, fmt.Sprintf("Needle %03d", position); got != want {
				t.Fatalf("title order position %d = %q, want %q", position, got, want)
			}
		}
		seriesEntries := assertFindBookKeys(t, dir, "needle", BookScopeAll, BookOrderSeries, titleOrder...)
		for position, entry := range seriesEntries {
			if got, want := entry.Metadata.Series, fmt.Sprintf("Series %03d", position); got != want {
				t.Fatalf("series order position %d = %q, want %q", position, got, want)
			}
		}
	})

	t.Run("title scope author order opposes title document order", func(t *testing.T) {
		const titleCount = SearchResultLimit + 50
		metadata := make(map[string]book.Metadata, titleCount)
		keys := make([]string, titleCount)
		for i := 0; i < titleCount; i++ {
			key := fmt.Sprintf("titled-%03d.fb2", i)
			keys[i] = key
			metadata[key] = book.Metadata{
				Title:   fmt.Sprintf("Needle %03d", i),
				Authors: []string{fmt.Sprintf("Author %03d", titleCount-1-i)},
			}
		}
		dir, _ := newNameTestDirectory(t, metadata)
		// Title documents are ordered by ascending title text, which is the
		// reverse of ascending author order. A Title-only scan that stopped
		// once the heap filled would retain the wrong 500 titles.
		var want []string
		for i := titleCount - 1; i >= titleCount-SearchResultLimit; i-- {
			want = append(want, keys[i])
		}
		if len(want) != SearchResultLimit {
			t.Fatalf("title author-order expectation has %d entries, want %d", len(want), SearchResultLimit)
		}
		entries := assertFindBookKeys(t, dir, "needle", BookScopeTitle, BookOrderAuthor, want...)
		if len(entries) != SearchResultLimit {
			t.Fatalf("Title-scope author-order results = %d, want %d", len(entries), SearchResultLimit)
		}
		for position, entry := range entries {
			if got, wantTitle := entry.Metadata.Title, fmt.Sprintf("Needle %03d", titleCount-1-position); got != wantTitle {
				t.Fatalf("author-order position %d title = %q, want %q", position, got, wantTitle)
			}
		}
	})

	t.Run("custom order eligibility collision and augmentation", func(t *testing.T) {
		collision, _ := newNameTestDirectory(t, map[string]book.Metadata{
			"collision.fb2": {Title: "cart ward word", Authors: []string{"Same Author"}, Series: "Same Series"},
			"valid.fb2":     {Title: "cart cast ward", Authors: []string{"Same Author"}, Series: "Same Series"},
			"augment.fb2":   {Title: "cart card ward", Authors: []string{"Same Author"}, Series: "Same Series"},
		})
		want := []string{"augment.fb2", "valid.fb2"}
		for _, scope := range []BookScope{BookScopeAll, BookScopeTitle} {
			for _, order := range []BookOrder{BookOrderAuthor, BookOrderSeries, BookOrderTitle} {
				assertFindBookKeys(t, collision, "cart cast ward ", scope, order, want...)
			}
		}
	})
}

func TestTC03_BookOrderGroupsKeepAllMembers(t *testing.T) {
	ctx := context.Background()
	const groupSize = SearchResultLimit + 20
	t.Run("author group", func(t *testing.T) {
		metadata := make(map[string]book.Metadata, groupSize)
		var sourceKeys, reverseKeys []string
		for i := 0; i < groupSize; i++ {
			key := fmt.Sprintf("a-%03d.fb2", i)
			metadata[key] = book.Metadata{
				Title:   fmt.Sprintf("Title %03d", i),
				Authors: []string{"Group Author"},
				Series:  fmt.Sprintf("Series %03d", groupSize-1-i),
			}
			sourceKeys = append(sourceKeys, key)
			reverseKeys = append([]string{key}, reverseKeys...)
		}
		dir, _ := newNameTestDirectory(t, metadata)
		wantCustom := map[BookOrder][]string{
			BookOrderAuthor: reverseKeys,
			BookOrderSeries: reverseKeys,
			BookOrderTitle:  sourceKeys,
		}
		for order, want := range wantCustom {
			entries := assertFindBookKeys(t, dir, "Group Author", BookScopeAuthor, order, want...)
			if len(entries) != len(metadata) || len(entries) <= SearchResultLimit {
				t.Errorf("author group order %d returned %d books, want %d", order, len(entries), len(metadata))
			}
		}
		entries := assertFindBookKeys(t, dir, "Group Author", BookScopeAuthor, BookOrderAuthor, reverseKeys...)
		entries[0].Metadata.Authors[0] = "Mutated Author"
		entries[0].Metadata.Title = "Mutated Title"
		assertFindBookKeys(t, dir, "Group Author", BookScopeAuthor, BookOrderSource, sourceKeys...)
		assertFindBookKeys(t, dir, "Group Author", BookScopeAuthor, BookOrderAuthor, reverseKeys...)
		again := assertNamedBookKeys(t, dir, dir.BooksByAuthor, "Group Author", sourceKeys...)
		if got := again[0].Metadata.Authors[0]; got != "Group Author" {
			t.Errorf("authors after result mutation = %q, want Group Author", got)
		}
	})

	t.Run("series group", func(t *testing.T) {
		metadata := make(map[string]book.Metadata, groupSize)
		var sourceKeys, customKeys []string
		for i := 0; i < groupSize; i++ {
			key := fmt.Sprintf("s-%03d.fb2", i)
			metadata[key] = book.Metadata{
				Title:        fmt.Sprintf("Title %03d", i),
				Authors:      []string{fmt.Sprintf("Author %03d", i)},
				Series:       "Group Series",
				SeriesNumber: book.ParseSeriesNumber(fmt.Sprintf("%d", groupSize-i), false),
			}
			customKeys = append(customKeys, key)
			sourceKeys = append([]string{key}, sourceKeys...)
		}
		dir, _ := newNameTestDirectory(t, metadata)
		for _, order := range []BookOrder{BookOrderAuthor, BookOrderSeries, BookOrderTitle} {
			entries := assertFindBookKeys(t, dir, "Group Series", BookScopeSeries, order, customKeys...)
			if len(entries) <= SearchResultLimit {
				t.Errorf("series group order %d returned %d books, want more than %d", order, len(entries), SearchResultLimit)
			}
		}
		entries := assertFindBookKeys(t, dir, "Group Series", BookScopeSeries, BookOrderSeries, customKeys...)
		if entries[0].Metadata.SeriesNumber == nil || entries[0].Metadata.SeriesNumber.String() != fmt.Sprintf("%d", groupSize) {
			t.Fatalf("first series group entry number = %v, want %d", entries[0].Metadata.SeriesNumber, groupSize)
		}
		*entries[0].Metadata.SeriesNumber = *book.ParseSeriesNumber("99", false)
		entries[0].Metadata.Authors[0] = "Mutated Author"
		assertFindBookKeys(t, dir, "Group Series", BookScopeSeries, BookOrderSource, sourceKeys...)
		again := assertFindBookKeys(t, dir, "Group Series", BookScopeSeries, BookOrderSeries, customKeys...)
		number := again[0].Metadata.SeriesNumber
		if number == nil || number.String() != fmt.Sprintf("%d", groupSize) || again[0].Metadata.Authors[0] != "Author 000" {
			t.Errorf("series group metadata after mutation = authors %v number %v, want Author 000 and %d",
				again[0].Metadata.Authors, number, groupSize)
		}
		source := assertNamedBookKeys(t, dir, dir.BooksBySeries, "Group Series", sourceKeys...)
		if got, want := source[0].Metadata.Authors[0], fmt.Sprintf("Author %03d", groupSize-1); got != want {
			t.Errorf("BooksBySeries first author = %q, want %q", got, want)
		}
	})

	t.Run("no lazy indexing for blank and canceled calls", func(t *testing.T) {
		dir, reads := newNameTestDirectory(t, map[string]book.Metadata{
			"book.fb2": {Title: "Catalog", Authors: []string{"Author"}, Series: "Series"},
		})
		for _, tc := range []struct {
			text  string
			scope BookScope
			order BookOrder
		}{
			{"", BookScopeAll, BookOrderTitle},
			{" \t\u2003 ", BookScopeAll, BookOrderAuthor},
			{"...!!", BookScopeTitle, BookOrderSeries},
			{" \t ", BookScopeAuthor, BookOrderTitle},
			{"\u2003", BookScopeSeries, BookOrderSeries},
		} {
			got, total, err := dir.FindBooks(ctx, tc.text, tc.scope, tc.order)
			if err != nil || len(got) != 0 || total != 0 {
				t.Errorf("FindBooks(%q, scope %d, order %d) = %v, %d, %v, want empty, zero and nil",
					tc.text, tc.scope, tc.order, got, total, err)
			}
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		for _, tc := range []struct {
			text  string
			scope BookScope
		}{
			{"catalog", BookScopeAll},
			{"catalog", BookScopeTitle},
			{"Author", BookScopeAuthor},
			{"Series", BookScopeSeries},
			{"", BookScopeAll},
			{" ", BookScopeAuthor},
		} {
			got, total, err := dir.FindBooks(canceled, tc.text, tc.scope, BookOrderTitle)
			if got != nil || total != 0 || !errors.Is(err, context.Canceled) {
				t.Errorf("canceled FindBooks(%q, scope %d) = %v, %d, %v, want nil, zero and context.Canceled",
					tc.text, tc.scope, got, total, err)
			}
		}
		if status := dir.Status(); status != (IndexStatus{}) || len(reads) != 0 {
			t.Fatalf("blank/canceled calls status = %+v reads = %v, want unindexed with no reads", status, reads)
		}

		// Warm calls return empty for blank/no-token input without changing the snapshot.
		assertFindBookKeys(t, dir, "catalog", BookScopeAll, BookOrderTitle, "book.fb2")
		before := dir.Status()
		for _, scope := range []BookScope{BookScopeAll, BookScopeTitle, BookScopeAuthor, BookScopeSeries} {
			for _, text := range []string{"", " \t\u2003 ", "...!"} {
				if got, total, err := dir.FindBooks(ctx, text, scope, BookOrderAuthor); err != nil || len(got) != 0 || total != 0 {
					t.Errorf("warm FindBooks(%q, scope %d) = %v, %d, %v, want empty, zero and nil", text, scope, got, total, err)
				}
			}
			if got, total, err := dir.FindBooks(canceled, "catalog", scope, BookOrderSeries); got != nil || total != 0 || !errors.Is(err, context.Canceled) {
				t.Errorf("warm canceled FindBooks(scope %d) = %v, %d, %v, want nil, zero and context.Canceled", scope, got, total, err)
			}
		}
		if dir.Status() != before {
			t.Errorf("blank/canceled warm calls changed status %+v, want %+v", dir.Status(), before)
		}
		// Restore after custom sort and verify source group order is intact.
		assertFindBookKeys(t, dir, "Author", BookScopeAuthor, BookOrderSource, "book.fb2")
		assertFindBookKeys(t, dir, "Series", BookScopeSeries, BookOrderSource, "book.fb2")
	})

	t.Run("missing root propagates ordinary errors", func(t *testing.T) {
		dir := newTestDirectory(t, filepath.Join(t.TempDir(), "missing"))
		for _, scope := range []BookScope{BookScopeAll, BookScopeTitle, BookScopeAuthor, BookScopeSeries} {
			got, total, err := dir.FindBooks(ctx, "catalog", scope, BookOrderTitle)
			if got != nil || total != 0 || !errors.Is(err, os.ErrNotExist) {
				t.Errorf("FindBooks missing root scope %d = %v, %d, %v, want nil, zero and os.ErrNotExist", scope, got, total, err)
			}
		}
	})
}

func TestTC01_LibraryResultCountTotals(t *testing.T) {
	ctx := context.Background()

	t.Run("twelve matches", func(t *testing.T) {
		const matchCount = 12
		metadata := make(map[string]book.Metadata, matchCount)
		for i := 0; i < matchCount; i++ {
			key := fmt.Sprintf("twelve-%02d.fb2", i)
			metadata[key] = book.Metadata{
				Title:   fmt.Sprintf("Needle twelve %02d", i),
				Authors: []string{fmt.Sprintf("Twelve Author %02d", i)},
				Series:  fmt.Sprintf("Twelve Series %02d", i),
			}
		}
		dir, _ := newNameTestDirectory(t, metadata)
		for _, scope := range []BookScope{BookScopeAll, BookScopeTitle} {
			for _, order := range []BookOrder{BookOrderAuthor, BookOrderSeries} {
				entries, total, err := dir.FindBooks(ctx, "needle", scope, order)
				if err != nil {
					t.Fatalf("FindBooks(scope %d, order %d): %v", scope, order, err)
				}
				if total != matchCount || len(entries) != matchCount {
					t.Errorf("FindBooks(scope %d, order %d) total=%d len=%d, want %d/%d",
						scope, order, total, len(entries), matchCount, matchCount)
				}
			}
		}
	})

	t.Run("502 matches retain 500 and count the typo match outside relevance", func(t *testing.T) {
		const totalMatches = 502
		metadata := make(map[string]book.Metadata, totalMatches)
		for i := 0; i < SearchResultLimit+1; i++ {
			key := fmt.Sprintf("exact-%03d.fb2", i)
			metadata[key] = book.Metadata{
				Title:   "Common",
				Authors: []string{"Zzz Author"},
				Series:  "Zzz Series",
			}
		}
		metadata["late-typo.fb2"] = book.Metadata{
			Title:   "Comman",
			Authors: []string{"Aaa Typo"},
			Series:  "Aaa Series",
		}
		if len(metadata) != totalMatches {
			t.Fatalf("fixture has %d matches, want %d", len(metadata), totalMatches)
		}
		dir, _ := newNameTestDirectory(t, metadata)
		for _, tc := range []struct {
			name   string
			search func(context.Context, string) ([]Entry, error)
		}{
			{name: "relevance", search: dir.Search},
			{name: "title relevance", search: dir.SearchTitles},
		} {
			results, err := tc.search(ctx, "common")
			if err != nil {
				t.Fatalf("%s search: %v", tc.name, err)
			}
			if len(results) != SearchResultLimit {
				t.Errorf("%s results = %d, want %d", tc.name, len(results), SearchResultLimit)
			}
			if slices.Contains(entryKeys(results), "late-typo.fb2") {
				t.Errorf("%s results unexpectedly include late typo outside relevance cap", tc.name)
			}
		}

		for _, scope := range []BookScope{BookScopeAll, BookScopeTitle} {
			for _, order := range []BookOrder{BookOrderAuthor, BookOrderSeries} {
				entries, total, err := dir.FindBooks(ctx, "common", scope, order)
				if err != nil {
					t.Fatalf("FindBooks(scope %d, order %d): %v", scope, order, err)
				}
				if total != totalMatches {
					t.Errorf("FindBooks(scope %d, order %d) total = %d, want %d",
						scope, order, total, totalMatches)
				}
				if len(entries) != SearchResultLimit {
					t.Errorf("FindBooks(scope %d, order %d) retained = %d, want %d",
						scope, order, len(entries), SearchResultLimit)
				}
				if !slices.Contains(entryKeys(entries), "late-typo.fb2") {
					t.Errorf("FindBooks(scope %d, order %d) retained = %v, want typo match outside relevance",
						scope, order, entryKeys(entries))
				}
			}
		}
	})

	t.Run("group with 503 books", func(t *testing.T) {
		const groupSize = 503
		metadata := make(map[string]book.Metadata, groupSize)
		for i := 0; i < groupSize; i++ {
			key := fmt.Sprintf("group-%03d.fb2", i)
			metadata[key] = book.Metadata{
				Title:   fmt.Sprintf("Title %03d", i),
				Authors: []string{"Group Author"},
				Series:  "Group Series",
			}
		}
		dir, _ := newNameTestDirectory(t, metadata)
		for _, tc := range []struct {
			name  string
			text  string
			scope BookScope
		}{
			{name: "author", text: "Group Author", scope: BookScopeAuthor},
			{name: "series", text: "Group Series", scope: BookScopeSeries},
		} {
			for _, order := range []BookOrder{BookOrderAuthor, BookOrderSeries, BookOrderTitle, BookOrderSource} {
				entries, total, err := dir.FindBooks(ctx, tc.text, tc.scope, order)
				if err != nil {
					t.Fatalf("%s group order %d: %v", tc.name, order, err)
				}
				if total != groupSize || len(entries) != groupSize {
					t.Errorf("%s group order %d total=%d len=%d, want %d/%d",
						tc.name, order, total, len(entries), groupSize, groupSize)
				}
				if !slices.Contains(entryKeys(entries), "group-502.fb2") {
					t.Errorf("%s group order %d missing 503rd book group-502.fb2", tc.name, order)
				}
			}
		}
	})

	t.Run("infeasible multi-term candidate changes neither retained entries nor total", func(t *testing.T) {
		const query = "cart cast ward "
		baselineMetadata := map[string]book.Metadata{
			"augment.fb2": {Title: "cart card ward", Authors: []string{"Same Author"}, Series: "Same Series"},
			"valid.fb2":   {Title: "cart cast ward", Authors: []string{"Same Author"}, Series: "Same Series"},
		}
		withInfeasibleMetadata := map[string]book.Metadata{
			// Every term has a preliminary match ("cast" matches "cart" via the
			// typo matcher), but "cart" and "cast" both only fit the single
			// "cart" occurrence, so no distinct assignment exists.
			"collision.fb2": {Title: "cart ward word", Authors: []string{"Same Author"}, Series: "Same Series"},
			"augment.fb2":   {Title: "cart card ward", Authors: []string{"Same Author"}, Series: "Same Series"},
			"valid.fb2":     {Title: "cart cast ward", Authors: []string{"Same Author"}, Series: "Same Series"},
		}
		baselineDir, _ := newNameTestDirectory(t, baselineMetadata)
		withInfeasibleDir, _ := newNameTestDirectory(t, withInfeasibleMetadata)
		want := []string{"augment.fb2", "valid.fb2"}
		for _, scope := range []BookScope{BookScopeAll, BookScopeTitle} {
			for _, order := range []BookOrder{BookOrderAuthor, BookOrderSeries} {
				baseline, baselineTotal, err := baselineDir.FindBooks(ctx, query, scope, order)
				if err != nil {
					t.Fatalf("baseline FindBooks(scope %d, order %d): %v", scope, order, err)
				}
				if baselineTotal != len(want) || !slices.Equal(entryKeys(baseline), want) {
					t.Fatalf("baseline FindBooks(scope %d, order %d) = total %d keys %v, want %d keys %v",
						scope, order, baselineTotal, entryKeys(baseline), len(want), want)
				}
				entries, total, err := withInfeasibleDir.FindBooks(ctx, query, scope, order)
				if err != nil {
					t.Fatalf("with infeasible FindBooks(scope %d, order %d): %v", scope, order, err)
				}
				if total != baselineTotal {
					t.Errorf("infeasible candidate changed total: scope %d order %d total = %d, want %d",
						scope, order, total, baselineTotal)
				}
				if !slices.Equal(entryKeys(entries), entryKeys(baseline)) {
					t.Errorf("infeasible candidate changed retained entries: got %v, want %v",
						entryKeys(entries), entryKeys(baseline))
				}
				if slices.Contains(entryKeys(entries), "collision.fb2") {
					t.Errorf("infeasible candidate retained: %v", entryKeys(entries))
				}
			}
		}
	})
}

type cancelAfterErrCalls struct {
	context.Context
	remaining int
	calls     int
	canceled  bool
}

func (c *cancelAfterErrCalls) Err() error {
	c.calls++
	if c.canceled {
		return context.Canceled
	}
	c.remaining--
	if c.remaining <= 0 {
		c.canceled = true
		return context.Canceled
	}
	return c.Context.Err()
}

func TestTC02_LibraryResultCountCancellationAndLegacySignatures(t *testing.T) {
	ctx := context.Background()

	t.Run("custom order scan cancellation returns no offsets or count", func(t *testing.T) {
		const matchCount = SearchResultLimit + 2
		metadata := make(map[string]book.Metadata, matchCount)
		for i := 0; i < matchCount; i++ {
			key := fmt.Sprintf("scan-%03d.fb2", i)
			metadata[key] = book.Metadata{
				Title:   "Needle",
				Authors: []string{"Author"},
				Series:  "Series",
			}
		}
		dir, _ := newNameTestDirectory(t, metadata)
		if entries, total, err := dir.FindBooks(ctx, "needle", BookScopeAll, BookOrderTitle); err != nil || len(entries) == 0 || total == 0 {
			t.Fatalf("warm FindBooks = %d entries, total %d, %v; want indexed matches", len(entries), total, err)
		}
		for _, scope := range []BookScope{BookScopeAll, BookScopeTitle} {
			for _, order := range []BookOrder{BookOrderAuthor, BookOrderSeries} {
				cancelCtx := &cancelAfterErrCalls{Context: ctx, remaining: 80}
				entries, total, err := dir.FindBooks(cancelCtx, "needle", scope, order)
				if entries != nil || total != 0 || !errors.Is(err, context.Canceled) {
					t.Errorf("canceled custom FindBooks(scope %d, order %d) = %v, %d, %v; want nil, 0, context.Canceled",
						scope, order, entries, total, err)
				}
				if !cancelCtx.canceled || cancelCtx.calls < 80 {
					t.Errorf("custom scan stopped before cancellation threshold: calls=%d canceled=%t, want at least 80 calls",
						cancelCtx.calls, cancelCtx.canceled)
				}
			}
		}

		index, err := dir.acquireIndex(ctx, directoryIndexLazy, nil)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := parseSearchQuery(ctx, "needle")
		if err != nil {
			t.Fatal(err)
		}
		for _, order := range []BookOrder{BookOrderAuthor, BookOrderSeries} {
			cancelCtx := &cancelAfterErrCalls{Context: ctx, remaining: 80}
			offsets, total, err := index.search.searchOrdered(cancelCtx, parsed, index.entries, order)
			if offsets != nil || total != 0 || !errors.Is(err, context.Canceled) {
				t.Errorf("canceled searchOrdered(order %d) = %v, %d, %v; want nil, 0, context.Canceled",
					order, offsets, total, err)
			}
			if !cancelCtx.canceled || cancelCtx.calls < 80 {
				t.Errorf("searchOrdered order %d stopped before cancellation threshold: calls=%d canceled=%t",
					order, cancelCtx.calls, cancelCtx.canceled)
			}
		}
	})

	t.Run("group build cancellation returns no entries or count", func(t *testing.T) {
		const groupSize = 503
		metadata := make(map[string]book.Metadata, groupSize)
		for i := 0; i < groupSize; i++ {
			key := fmt.Sprintf("group-%03d.fb2", i)
			metadata[key] = book.Metadata{
				Title:   fmt.Sprintf("Title %03d", i),
				Authors: []string{"Group Author"},
				Series:  "Group Series",
			}
		}
		dir, _ := newNameTestDirectory(t, metadata)
		if entries, total, err := dir.FindBooks(ctx, "Group Author", BookScopeAuthor, BookOrderSource); err != nil || len(entries) != groupSize || total != groupSize {
			t.Fatalf("warm group FindBooks = %d entries, total %d, %v; want %d", len(entries), total, err, groupSize)
		}
		for _, tc := range []struct {
			name  string
			text  string
			scope BookScope
		}{
			{name: "author", text: "Group Author", scope: BookScopeAuthor},
			{name: "series", text: "Group Series", scope: BookScopeSeries},
		} {
			for _, order := range []BookOrder{BookOrderAuthor, BookOrderSeries} {
				cancelCtx := &cancelAfterErrCalls{Context: ctx, remaining: 50}
				entries, total, err := dir.FindBooks(cancelCtx, tc.text, tc.scope, order)
				if entries != nil || total != 0 || !errors.Is(err, context.Canceled) {
					t.Errorf("canceled group FindBooks(%s, order %d) = %v, %d, %v; want nil, 0, context.Canceled",
						tc.name, order, entries, total, err)
				}
				if !cancelCtx.canceled || cancelCtx.calls < 50 {
					t.Errorf("group build %s/order %d stopped before cancellation threshold: calls=%d canceled=%t",
						tc.name, order, cancelCtx.calls, cancelCtx.canceled)
				}
			}
		}
	})

	t.Run("source order total equals retained and legacy wrappers behave", func(t *testing.T) {
		const totalMatches = 502
		metadata := make(map[string]book.Metadata, totalMatches)
		for i := 0; i < SearchResultLimit+1; i++ {
			key := fmt.Sprintf("exact-%03d.fb2", i)
			metadata[key] = book.Metadata{
				Title:   "Common",
				Authors: []string{"Zzz Author"},
				Series:  "Zzz Series",
			}
		}
		metadata["late-typo.fb2"] = book.Metadata{
			Title:   "Comman",
			Authors: []string{"Aaa Typo"},
			Series:  "Aaa Series",
		}
		dir, _ := newNameTestDirectory(t, metadata)
		for _, scope := range []BookScope{BookScopeAll, BookScopeTitle} {
			entries, total, err := dir.FindBooks(ctx, "common", scope, BookOrderSource)
			if err != nil {
				t.Fatalf("FindBooks source scope %d: %v", scope, err)
			}
			if total != len(entries) || len(entries) != SearchResultLimit {
				t.Errorf("FindBooks source scope %d total=%d len=%d, want retained %d/%d",
					scope, total, len(entries), SearchResultLimit, SearchResultLimit)
			}
			if total == totalMatches {
				t.Errorf("FindBooks source scope %d total = true matching count %d, want retained count", scope, totalMatches)
			}
		}
		general, err := dir.Search(ctx, "common")
		if err != nil || len(general) != SearchResultLimit {
			t.Fatalf("Search result count = %d, %v; want %d", len(general), err, SearchResultLimit)
		}
		title, err := dir.SearchTitles(ctx, "common")
		if err != nil || len(title) != SearchResultLimit {
			t.Fatalf("SearchTitles result count = %d, %v; want %d", len(title), err, SearchResultLimit)
		}
		sourceAll, totalAll, err := dir.FindBooks(ctx, "common", BookScopeAll, BookOrderSource)
		if err != nil || totalAll != len(sourceAll) || !slices.Equal(entryKeys(sourceAll), entryKeys(general)) {
			t.Errorf("FindBooks source All keys/total differ from legacy Search: total=%d err=%v", totalAll, err)
		}
		sourceTitle, totalTitle, err := dir.FindBooks(ctx, "common", BookScopeTitle, BookOrderSource)
		if err != nil || totalTitle != len(sourceTitle) || !slices.Equal(entryKeys(sourceTitle), entryKeys(title)) {
			t.Errorf("FindBooks source Title keys/total differ from legacy SearchTitles: total=%d err=%v", totalTitle, err)
		}

		const groupSize = 503
		groupMetadata := make(map[string]book.Metadata, groupSize)
		for i := 0; i < groupSize; i++ {
			key := fmt.Sprintf("group-%03d.fb2", i)
			groupMetadata[key] = book.Metadata{
				Title:   fmt.Sprintf("Title %03d", i),
				Authors: []string{"Group Author"},
				Series:  "Group Series",
			}
		}
		groupDir, _ := newNameTestDirectory(t, groupMetadata)
		authors, err := groupDir.BooksByAuthor(ctx, "Group Author")
		if err != nil || len(authors) != groupSize {
			t.Errorf("BooksByAuthor returned %d entries, %v; want %d", len(authors), err, groupSize)
		}
		series, err := groupDir.BooksBySeries(ctx, "Group Series")
		if err != nil || len(series) != groupSize {
			t.Errorf("BooksBySeries returned %d entries, %v; want %d", len(series), err, groupSize)
		}
	})
}
