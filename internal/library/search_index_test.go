package library

import (
	"context"
	"errors"
	"fmt"
	"math/bits"
	"reflect"
	"runtime"
	"testing"

	"ader/internal/book"
)

func TestTC01_WordSearchExactAndTypoOrdering(t *testing.T) {
	entries := []Entry{
		searchEntry("z", "atlas wind"),
		searchEntry("b", "the atlas wind"),
		searchEntry("c", "wind atlas"),
		searchEntry("d", "a_tlas w_ind"),
		searchEntry("a", "atlsa wind"),
	}
	index := buildTestSearchIndex(t, entries)
	assertIndexedSearchKeys(t, index, entries, "atlas wind", "z", "b", "c", "a", "d")
	assertIndexedSearchKeys(t, index, entries, "")
}

func TestTC02_DirectorySearchCorrectsUnicodeAndReusesMetadata(t *testing.T) {
	root := t.TempDir()
	writeLibraryFile(t, root, "war.fb2", "")
	dir := newTestDirectory(t, root)
	reads := 0
	dir.reader = stubBookReader{
		readMetadata: func(string) (book.Metadata, error) {
			reads++
			return book.Metadata{
				Title:   "Война и мир",
				Series:  "Catalog",
				Authors: []string{"Lem"},
			}, nil
		},
	}

	for _, query := range []string{"ctaalog", "caxalog", "cattalog", "ВОЙАН", "  ВОЙАН\u2003LEM "} {
		assertSearchKeys(t, dir, query, "war.fb2")
	}
	if reads != 1 {
		t.Errorf("metadata read count = %d, want 1", reads)
	}
}

func TestTC03_TypoEligibilityAndEditBudgets(t *testing.T) {
	number := searchEntry("number", "")
	number.Metadata.SeriesNumber = book.ParseSeriesNumber("123", false)
	entries := []Entry{searchEntry("atlas", "atlas"), searchEntry("catalogue", "catalogue"), number}
	index := buildTestSearchIndex(t, entries)

	for _, query := range []string{"axl", "atxxs", "ctaalgoeu", "ax1", "124", "atla\u0301s"} {
		assertIndexedSearchKeys(t, index, entries, query)
	}
	assertIndexedSearchKeys(t, index, entries, "atlsa!", "atlas")
	assertIndexedSearchKeys(t, index, entries, "catxlogxe", "catalogue")
}

func TestTC04_BoundedWordDistanceUsesOptimalStringAlignment(t *testing.T) {
	cases := []struct {
		name, query, word string
		want              [2]int
	}{
		{name: "insertion", query: "atls", word: "atlas", want: [2]int{1, 1}},
		{name: "deletion", query: "atllas", word: "atlas", want: [2]int{1, 1}},
		{name: "replacement", query: "mâre", word: "mare", want: [2]int{1, 1}},
		{name: "transposition", query: "войан", word: "война", want: [2]int{1, 1}},
		{name: "overlapping edits", query: "ca", word: "abc", want: [2]int{2, 3}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for i, want := range tc.want {
				limit := i + 1
				if got := boundedWordDistance([]rune(tc.query), []rune(tc.word), limit); got != want {
					t.Errorf("boundedWordDistance(%q, %q, %d) = %d, want %d", tc.query, tc.word, limit, got, want)
				}
			}
		})
	}
}

func TestTC05_WordSearchTypoMatchesRankByEdits(t *testing.T) {
	entries := []Entry{
		searchEntry("z", "atlas wind"),
		searchEntry("a", "atlas wind"),
		searchEntry("b", "atlas w_i_n_d"),
		searchEntry("c", "atlas wend"),
		searchEntry("d", "atlas dawn"),
	}
	index := buildTestSearchIndex(t, entries)
	assertIndexedSearchKeys(t, index, entries, "atlsa wind", "a", "z", "c")
}

func TestTC06_TypoResultsFillRemainingSlotsInKeyOrder(t *testing.T) {
	const atlasCount = SearchResultLimit + 20
	entries := []Entry{searchEntry("empty", ""), searchEntry("legacy", "Atlsa daily")}
	for i := atlasCount - 1; i >= 0; i-- {
		entries = append(entries, searchEntry(fmt.Sprintf("atlas-%03d", i), "Atlas"))
	}
	want := []string{"legacy"}
	for i := 0; i < SearchResultLimit-1; i++ {
		want = append(want, fmt.Sprintf("atlas-%03d", i))
	}
	index := buildTestSearchIndex(t, entries)
	assertIndexedSearchKeys(t, index, entries, "atlsa", want...)
}

func TestTC07_TypoVocabularyUsesWholeUnicodeWords(t *testing.T) {
	entries := []Entry{
		searchEntry("standalone", "atlas"),
		searchEntry("hyphenated", "at-las"),
		searchEntry("numbered", "atlas123"),
		searchEntry("catalogue", "catalogue"),
		searchEntry("delimited", "the atlas"),
		searchEntry("marked", "atlas\u0301"),
	}
	index := buildTestSearchIndex(t, entries)
	assertIndexedSearchKeys(t, index, entries, "atlsa", "standalone", "delimited")
	assertIndexedSearchKeys(t, index, entries, "ctaalgoue", "catalogue")
}

func TestTC08_WordPostingsDensityAndCancellation(t *testing.T) {
	ctx := context.Background()
	entries := []Entry{searchEntry("empty", ""), searchEntry("unique", "unique ž")}
	for i := 199; i >= 0; i-- {
		entries = append(entries, searchEntry(fmt.Sprintf("common-%03d", i), "common"))
	}
	index := buildTestSearchIndex(t, entries)

	žID, ok := index.wordIDs["ž"]
	if !ok {
		t.Fatal("vocabulary is missing ž")
	}
	matches, err := index.wordMatches(ctx, "ž", false)
	if err != nil {
		t.Fatal(err)
	}
	if got := matches[žID]; got != 0 || len(matches) != 1 {
		t.Errorf("wordMatches(ž) = %v, want only word %d at cost 0", matches, žID)
	}
	for _, tc := range []struct {
		term string
		stop bool
		want []int
	}{
		{term: "ž", want: []int{200}},
		{term: "common", stop: true, want: []int{0}},
	} {
		matches, err := index.wordMatches(ctx, tc.term, false)
		if err != nil {
			t.Fatal(err)
		}
		var got []int
		err = index.visitWordCandidates(ctx, matches, func(id int) bool {
			got = append(got, id)
			return !tc.stop
		})
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("visitWordCandidates(%q, stop=%t) = %v, %v, want %v, nil", tc.term, tc.stop, got, err, tc.want)
		}
	}
	commonMatches, err := index.wordMatches(ctx, "common", false)
	if err != nil {
		t.Fatal(err)
	}
	var commonIDs []int
	if err := index.visitWordCandidates(ctx, commonMatches, func(id int) bool {
		commonIDs = append(commonIDs, id)
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if len(commonIDs) != 200 {
		t.Fatalf("common candidate count = %d, want 200", len(commonIDs))
	}
	for want, got := range commonIDs {
		if got != want {
			t.Fatalf("common candidate at position %d = %d, want %d", want, got, want)
		}
	}
	if absentMatches, err := index.wordMatches(ctx, "absent", false); err != nil || len(absentMatches) != 0 {
		t.Errorf("wordMatches(absent) = %v, %v, want no matches and nil error", absentMatches, err)
	}
	for _, query := range [][]string{{"common", "ž"}, {"absent"}} {
		if got, err := index.search(ctx, searchQuery{terms: query}); err != nil || len(got) != 0 {
			t.Errorf("search(%q) = %v, %v, want no results and nil error", query, got, err)
		}
	}

	commonID, ok := index.wordIDs["common"]
	if !ok {
		t.Fatal("vocabulary is missing common")
	}
	if postings := index.words[žID].documents; postings.count != 1 ||
		!reflect.DeepEqual(postings.sparse, []int{200}) || len(postings.dense) != 0 {
		t.Errorf("postings for ž = %+v, want the sparse ID 200", postings)
	}
	if postings := index.words[commonID].documents; postings.count != 200 ||
		len(postings.sparse) != 0 || !reflect.DeepEqual(postings.dense, []uint64{^uint64(0), ^uint64(0), ^uint64(0), 255}) {
		t.Errorf("postings for common = %+v, want IDs 0 through 199 in a bitmap", postings)
	}

	t.Run("equal sparse and bitmap byte counts", func(t *testing.T) {
		const documentCount = 300
		const bitmapBytes = ((documentCount + 63) / 64) * 8
		const intBytes = bits.UintSize / 8
		const matchingCount = bitmapBytes / intBytes
		boundaryEntries := make([]Entry, documentCount)
		for i := range boundaryEntries {
			title := "a"
			if i < matchingCount {
				title = "ž"
			}
			boundaryEntries[i] = searchEntry(fmt.Sprintf("boundary-%03d", i), title)
		}
		boundaryIndex := buildTestSearchIndex(t, boundaryEntries)
		want := make([]int, matchingCount)
		for i := range want {
			want[i] = documentCount - matchingCount + i
		}
		var žID, aID = -1, -1
		for id, word := range boundaryIndex.words {
			switch word.text {
			case "ž":
				žID = id
			case "a":
				aID = id
			}
		}
		if žID < 0 || aID < 0 {
			t.Fatalf("vocabulary = %+v, want both a and ž", boundaryIndex.words)
		}
		postings := boundaryIndex.words[žID].documents
		if postings.count != matchingCount || len(postings.dense) != 0 ||
			!reflect.DeepEqual(postings.sparse, want) {
			t.Errorf("ž postings = %+v, want sparse IDs %v", postings, want)
		}
		if got := cap(postings.sparse) * intBytes; got > bitmapBytes {
			t.Errorf("ž sparse backing uses %d bytes, want at most %d", got, bitmapBytes)
		}
		if dense := boundaryIndex.words[aID].documents; dense.count != documentCount-matchingCount ||
			len(dense.sparse) != 0 || len(dense.dense) != (documentCount+63)/64 {
			t.Errorf("a postings = %+v, want %d dense IDs", dense, documentCount-matchingCount)
		}
	})

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if got, err := index.search(canceled, searchQuery{terms: []string{"common"}}); got != nil || !errors.Is(err, context.Canceled) {
		t.Errorf("canceled search = %v, %v, want nil, %v", got, err, context.Canceled)
	}
	if got, err := buildSearchIndex(canceled, entries, indexBuildSpan{}); got != nil || !errors.Is(err, context.Canceled) {
		t.Errorf("canceled build returned an index: %t, error: %v, want nil index and %v", got != nil, err, context.Canceled)
	}
	if _, err := index.wordMatches(canceled, "common", false); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled wordMatches error = %v, want %v", err, context.Canceled)
	}
	if err := index.visitWordCandidates(canceled, commonMatches, func(int) bool { return true }); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled visitWordCandidates error = %v, want %v", err, context.Canceled)
	}
}

func TestTC09_ReindexReplacesTypoMatchesAndMetadataTogether(t *testing.T) {
	root := t.TempDir()
	writeLibraryFile(t, root, "book.fb2", fb2Fixture("atlas", ""))
	dir := newTestDirectory(t, root)

	before := searchCatalog(t, dir, "atlsa")
	if len(before) != 1 || before[0].Metadata.Title != "atlas" {
		t.Fatalf("initial typo search = %+v, want one atlas entry", before)
	}
	writeLibraryFile(t, root, "book.fb2", fb2Fixture("catalogue", ""))
	assertSearchKeys(t, dir, "atlsa", "book.fb2")
	assertSearchKeys(t, dir, "ctaalgoue")
	if err := dir.Reindex(context.Background()); err != nil {
		t.Fatal(err)
	}
	assertSearchKeys(t, dir, "atlsa")
	after := searchCatalog(t, dir, "ctaalgoue")
	if len(after) != 1 || after[0].ID != before[0].ID || after[0].Metadata.Title != "catalogue" {
		t.Errorf("refreshed typo search = %+v, want catalogue with ID %+v", after, before[0].ID)
	}
}

func searchEntry(key, title string) Entry {
	return Entry{ID: EntryID{Key: key}, Metadata: book.Metadata{Title: title}}
}

func buildTestSearchIndex(t testing.TB, entries []Entry) *searchIndex {
	t.Helper()
	index, err := buildSearchIndex(context.Background(), entries, indexBuildSpan{})
	if err != nil {
		t.Fatal(err)
	}
	return index
}

func assertIndexedSearchKeys(t *testing.T, index *searchIndex, entries []Entry, query string, want ...string) {
	t.Helper()
	ctx := context.Background()
	parsed, err := parseSearchQuery(ctx, query)
	if err != nil {
		t.Fatalf("parse search query %q: %v", query, err)
	}
	offsets, err := index.search(ctx, parsed)
	if err != nil {
		t.Fatalf("indexed search for %q: %v", query, err)
	}
	var got []string
	for _, offset := range offsets {
		if offset < 0 || offset >= len(entries) {
			t.Fatalf("indexed search for %q returned offset %d outside %d entries", query, offset, len(entries))
		}
		got = append(got, entries[offset].ID.Key)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("indexed search for %q = %v, want %v", query, got, want)
	}
}

func BenchmarkLibrarySearchMillion(b *testing.B) {
	const entryCount = 1_000_000
	entries := make([]Entry, entryCount)
	entries[0] = searchEntry("rare", "Zephyrquill")
	entries[1] = searchEntry("first-common", "Shared")
	entries[1].Metadata.Authors = []string{"Aaa"}
	const vocabularySize = 4096
	titles := make([]string, vocabularySize)
	authors := make([][]string, 53)
	series := make([]string, 127)
	for i := range titles {
		suffix := []byte("aaaa")
		for n, position := i, len(suffix)-1; n > 0; n, position = n/26, position-1 {
			suffix[position] += byte(n % 26)
		}
		titles[i] = "Shared Chronicle" + string(suffix)
	}
	for i := range authors {
		authors[i] = []string{"Author " + titles[i][len("Shared Chronicle"):]}
	}
	for i := range series {
		series[i] = "Series " + titles[i][len("Shared Chronicle"):]
	}
	for i := 2; i < len(entries); i++ {
		entries[i] = searchEntry(fmt.Sprintf("book-%07d", i), titles[i%len(titles)])
		entries[i].Metadata.Authors = authors[i%len(authors)]
		entries[i].Metadata.Series = series[i%len(series)]
	}

	ctx := context.Background()
	b.Run("build", func(b *testing.B) {
		b.StopTimer()
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		b.ReportAllocs()
		b.ResetTimer()
		b.StartTimer()
		var index *searchIndex
		for i := 0; i < b.N; i++ {
			var err error
			index, err = buildSearchIndex(ctx, entries, indexBuildSpan{})
			if err != nil {
				b.Fatal(err)
			}
		}
		b.StopTimer()
		runtime.GC()
		runtime.ReadMemStats(&after)
		b.ReportMetric(float64(int64(after.HeapAlloc)-int64(before.HeapAlloc)), "index-B")
		runtime.KeepAlive(index)
		runtime.KeepAlive(entries)
	})

	index := buildTestSearchIndex(b, entries)
	for _, tc := range []struct {
		name, query, first string
		count              int
	}{
		{name: "selective", query: "zephyrquill", first: "rare", count: 1},
		{name: "common", query: "shared", first: "first-common", count: SearchResultLimit},
		{name: "typo", query: "zephryquill", first: "rare", count: 1},
	} {
		b.Run(tc.name, func(b *testing.B) {
			query, err := parseSearchQuery(ctx, tc.query)
			if err != nil {
				b.Fatal(err)
			}
			results, err := index.search(ctx, query)
			if err != nil || len(results) != tc.count || entries[results[0]].ID.Key != tc.first {
				b.Fatalf("search for %q returned offsets %v and error %v, want %d results with first key %q",
					tc.query, results, err, tc.count, tc.first)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := index.search(ctx, query); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
