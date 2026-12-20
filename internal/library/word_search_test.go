package library

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"ader/internal/book"
)

func TestTC01_WordSearchINPXSeriesSpellings(t *testing.T) {
	root := t.TempDir()
	rows := tableText(
		defaultSchemaRow("", "Эпоха мёртвых. Прорыв", "Эпоха мертвых", "", "186056", "1", "0", "fb2"),
		defaultSchemaRow("", "Я еду домой!", "Эпоха мертвых", "", "190677", "2", "0", "fb2"),
		defaultSchemaRow("", "Я! Еду! Домой! От чужих берегов", "Эпоха мертвых", "", "202151", "3", "0", "fb2"),
		defaultSchemaRow("", "Эпоха мертвых. Долгий путь", "", "", "300001", "4", "0", "fb2"),
		defaultSchemaRow("", "Эп оха мер твых", "", "", "300002", "5", "0", "fb2"),
	)
	writeZipMembers(t, filepath.Join(root, "catalog.inpx"), zipTestEntry{name: "catalog.inp", data: rows})
	dir := newTestDirectory(t, root)

	const (
		key186056 = "catalog.zip\x00186056.fb2"
		key190677 = "catalog.zip\x00190677.fb2"
		key202151 = "catalog.zip\x00202151.fb2"
		keyLong   = "catalog.zip\x00300001.fb2"
	)
	want := []string{key186056, key190677, key202151, keyLong}
	wantTitles := map[string]string{
		key186056: "Эпоха мёртвых. Прорыв",
		key190677: "Я еду домой!",
		key202151: "Я! Еду! Домой! От чужих берегов",
		keyLong:   "Эпоха мертвых. Долгий путь",
	}
	for _, query := range []string{"Эпоха мертвых", "Эпоха мёртвых"} {
		assertSearchKeys(t, dir, query, want...)
		for _, entry := range searchCatalog(t, dir, query) {
			if got := entry.Metadata.Title; got != wantTitles[entry.ID.Key] {
				t.Errorf("search %q title for %q = %q, want %q", query, entry.ID.Key, got, wantTitles[entry.ID.Key])
			}
			if entry.ID.Key != keyLong && entry.Metadata.Series != "Эпоха мертвых" {
				t.Errorf("search %q series for %q = %q, want original Эпоха мертвых", query, entry.ID.Key, entry.Metadata.Series)
			}
		}
	}

	for _, query := range []string{"Эпоха мертвых", "Эпоха мёртвых"} {
		series := assertNameSearch(t, dir.SearchSeries, query, "Эпоха мертвых")
		entries := assertNamedBookKeys(t, dir, dir.BooksBySeries, series[0], key186056, key190677, key202151)
		for _, entry := range entries {
			if got := entry.Metadata.Title; got != wantTitles[entry.ID.Key] {
				t.Errorf("series lookup title for %q = %q, want %q", entry.ID.Key, got, wantTitles[entry.ID.Key])
			}
			if entry.Metadata.Series != "Эпоха мертвых" {
				t.Errorf("series lookup series for %q = %q, want original Эпоха мертвых", entry.ID.Key, entry.Metadata.Series)
			}
		}
	}
	if books, err := dir.BooksBySeries(context.Background(), "Эпоха мёртвых"); err != nil || len(books) != 0 {
		t.Errorf("BooksBySeries(Эпоха мёртвых) = %v, %v, want no merged group", books, err)
	}
}

func TestTC02_WordSearchGlobalAssignment(t *testing.T) {
	dir, _ := newNameTestDirectory(t, map[string]book.Metadata{
		"cart-cast.fb2": {Title: "cart cast"},
		"cart-last.fb2": {Title: "cart last"},
		"cart-card.fb2": {Title: "cart card"},
		"cart.fb2":      {Title: "cart"},
	})
	assertSearchKeys(t, dir, "cart cast ", "cart-cast.fb2", "cart-last.fb2", "cart-card.fb2")

	t.Run("minimum complete assignment beats expensive valid assignment", func(t *testing.T) {
		assignDir, _ := newNameTestDirectory(t, map[string]book.Metadata{
			"word-words.fb2":         {Title: "word words"},
			"aardvark-word-ward.fb2": {Title: "aardvark word ward"},
		})
		assertSearchKeys(t, assignDir, "word word", "word-words.fb2", "aardvark-word-ward.fb2")
		assertSearchKeys(t, assignDir, "word word ", "aardvark-word-ward.fb2", "word-words.fb2")
	})

	t.Run("reject infeasible assignment when every row has an edge", func(t *testing.T) {
		assignDir, _ := newNameTestDirectory(t, map[string]book.Metadata{
			"valid.fb2":     {Title: "cart cast ward"},
			"collision.fb2": {Title: "cart ward word"},
		})
		assertSearchKeys(t, assignDir, "cart cast ward ", "valid.fb2")
	})

	ctx := context.Background()
	scratch := &searchAssignmentScratch{}
	cost, ok, err := searchAssignmentCost(ctx, 2, 2, []uint8{0, 2, 2, unmatchedSearchCost}, scratch)
	if err != nil || !ok || cost != 4 {
		t.Errorf("searchAssignmentCost(non-greedy) = %d, %t, %v, want 4, true, nil", cost, ok, err)
	}
	cost, ok, err = searchAssignmentCost(ctx, 2, 2, []uint8{1, 2, 3, 4}, scratch)
	if err != nil || !ok || cost != 5 {
		t.Errorf("searchAssignmentCost(reused scratch) = %d, %t, %v, want 5, true, nil", cost, ok, err)
	}
	cost, ok, err = searchAssignmentCost(ctx, 2, 2, []uint8{0, 4, 2, 10}, scratch)
	if err != nil || !ok || cost != 6 {
		t.Errorf("searchAssignmentCost(conflicting row minima) = %d, %t, %v, want 6, true, nil", cost, ok, err)
	}
	if _, ok, err := searchAssignmentCost(ctx, 2, 2, []uint8{0, unmatchedSearchCost, unmatchedSearchCost, unmatchedSearchCost}, scratch); err != nil || ok {
		t.Errorf("searchAssignmentCost(absent edges) complete = %t, error %v, want false, nil", ok, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := searchAssignmentCost(canceled, 2, 2, []uint8{0, 2, 2, unmatchedSearchCost}, scratch); !errors.Is(err, context.Canceled) {
		t.Errorf("searchAssignmentCost(canceled) error = %v, want %v", err, context.Canceled)
	}
}

func TestTC03_WordSearchRepeatedWords(t *testing.T) {
	dir, _ := newNameTestDirectory(t, map[string]book.Metadata{
		"mare-mare.fb2": {Title: "mare mare"},
		"mare-male.fb2": {Title: "mare male"},
		"mare.fb2":      {Title: "mare"},
	})
	assertSearchKeys(t, dir, "mare mare ", "mare-mare.fb2", "mare-male.fb2")
}

func TestTC04_WordSearchBoundariesPrefixAndTypos(t *testing.T) {
	t.Run("unicode case and diacritics", func(t *testing.T) {
		dir, _ := newNameTestDirectory(t, map[string]book.Metadata{
			"yo.fb2":     {Title: "Ёжик Мёд"},
			"accent.fb2": {Title: "é"},
			"plain.fb2":  {Title: "e"},
			"marked.fb2": {Title: "atlas\u0301"},
		})
		assertSearchKeys(t, dir, "ёжик мёд", "yo.fb2")
		assertSearchKeys(t, dir, "ЕЖИК МЕД", "yo.fb2")
		assertSearchKeys(t, dir, "ЁЖИК-МЁД", "yo.fb2")
		assertSearchKeys(t, dir, "É", "accent.fb2")
		assertSearchKeys(t, dir, "e", "plain.fb2")
		assertSearchKeys(t, dir, "è")
		assertSearchKeys(t, dir, "atlas ")
		assertSearchKeys(t, dir, "\u0301")
		results := searchCatalog(t, dir, "ёжик мёд")
		if len(results) != 1 || results[0].Metadata.Title != "Ёжик Мёд" {
			t.Errorf("search ёжик мёд = %+v, want original title Ёжик Мёд", results)
		}
	})

	t.Run("punctuation and final prefix", func(t *testing.T) {
		dir, _ := newNameTestDirectory(t, map[string]book.Metadata{
			"hyphen.fb2": {Title: "sun-flower"},
			"work.fb2":   {Title: "flower work"},
			"punct.fb2":  {Title: "one, two!"},
		})
		assertSearchKeys(t, dir, "sun flower", "hyphen.fb2")
		assertSearchKeys(t, dir, "SUN-FLOWER", "hyphen.fb2")
		assertSearchKeys(t, dir, "sunflower")
		assertSearchKeys(t, dir, "one two", "punct.fb2")
		assertSearchKeys(t, dir, "onetwo")
		assertSearchKeys(t, dir, "sun-fl", "hyphen.fb2")
		assertSearchKeys(t, dir, "sun-fl ")
		assertSearchKeys(t, dir, "sun-fl!")
		assertSearchKeys(t, dir, "flo work")
		assertSearchKeys(t, dir, "flower work", "work.fb2")
		assertSearchKeys(t, dir, "flower wor", "work.fb2")
		assertSearchKeys(t, dir, "flower wor ")
		assertSearchKeys(t, dir, "flower wor.")
	})

	t.Run("numeric exactness and series number padding", func(t *testing.T) {
		metadata := map[string]book.Metadata{
			"digits.fb2": {Title: "123"},
			"room.fb2":   {Title: "Room 404"},
		}
		for i := 0; i < 10; i++ {
			n := i + 1
			key := fmt.Sprintf("cycle-%02d.fb2", n)
			metadata[key] = book.Metadata{
				Title:        "Story",
				Series:       "Cycle",
				SeriesNumber: book.ParseSeriesNumber(strconv.Itoa(n), false),
			}
		}
		dir, _ := newNameTestDirectory(t, metadata)
		results := searchCatalog(t, dir, "2")
		if len(results) != 1 || results[0].ID.Key != "cycle-02.fb2" {
			t.Fatalf("Search(2) = %+v, want cycle-02.fb2", results)
		}
		if number := results[0].Metadata.SeriesNumber; number == nil || number.String() != "2" {
			t.Errorf("cycle-02 series number = %v, want 2", number)
		}
		if got := results[0].SearchText(); got != "Cycle #02. Story" {
			t.Errorf("cycle-02 SearchText = %q, want padded display text Cycle #02. Story", got)
		}
		assertSearchKeys(t, dir, "02")
		assertSearchKeys(t, dir, "20")
		assertSearchKeys(t, dir, "10", "cycle-10.fb2")
		assertSearchKeys(t, dir, "404", "room.fb2")
		assertSearchKeys(t, dir, "405")
		assertSearchKeys(t, dir, "04")
		assertSearchKeys(t, dir, "123", "digits.fb2")
		assertSearchKeys(t, dir, "12")
	})

	t.Run("typo budgets", func(t *testing.T) {
		dir, _ := newNameTestDirectory(t, map[string]book.Metadata{
			"cot.fb2":        {Title: "cot"},
			"ward.fb2":       {Title: "ward"},
			"warm.fb2":       {Title: "warm"},
			"catalogue.fb2":  {Title: "catalogue"},
			"catxlogxe.fb2":  {Title: "catxlogxe"},
			"catxxlogxe.fb2": {Title: "catxxlogxe"},
			"seven.fb2":      {Title: "abcdefg"},
			"eight.fb2":      {Title: "abcdefgh"},
		})
		assertSearchKeys(t, dir, "cat ")
		assertSearchKeys(t, dir, "cot", "cot.fb2")
		assertSearchKeys(t, dir, "word", "ward.fb2")
		assertSearchKeys(t, dir, "catalogue", "catalogue.fb2", "catxlogxe.fb2")
		assertSearchKeys(t, dir, "abxdeyg")
		assertSearchKeys(t, dir, "abxdeygh", "eight.fb2")
	})

	t.Run("prefix and typo cost", func(t *testing.T) {
		index := buildTestSearchIndex(t, []Entry{
			searchEntry("word", "word"),
			searchEntry("words", "words"),
		})
		wordID, ok := index.wordIDs["word"]
		if !ok {
			t.Fatal("vocabulary is missing word")
		}
		wordsID, ok := index.wordIDs["words"]
		if !ok {
			t.Fatal("vocabulary is missing words")
		}
		for _, tc := range []struct {
			name                string
			prefix              bool
			wantWord, wantWords uint8
		}{
			{name: "prefix and typo", prefix: true, wantWord: 0, wantWords: 1},
			{name: "typo only", prefix: false, wantWord: 0, wantWords: 2},
		} {
			matches, err := index.wordMatches(context.Background(), "word", tc.prefix)
			if err != nil {
				t.Fatal(err)
			}
			if got, ok := matches[wordID]; !ok || got != tc.wantWord {
				t.Errorf("%s wordMatches[word] = %d, %t, want %d", tc.name, got, ok, tc.wantWord)
			}
			if got, ok := matches[wordsID]; !ok || got != tc.wantWords {
				t.Errorf("%s wordMatches[words] = %d, %t, want %d", tc.name, got, ok, tc.wantWords)
			}
			if len(matches) != 2 {
				t.Errorf("%s wordMatches = %v, want exactly two words", tc.name, matches)
			}
		}
	})
}

func TestTC05_WordSearchPhraseAndFieldPrecedence(t *testing.T) {
	dir, _ := newNameTestDirectory(t, map[string]book.Metadata{
		"1-title.fb2":           {Title: "Atlas Wind"},
		"2-author.fb2":          {Title: "Novel", Authors: []string{"Atlas Wind"}},
		"3-series.fb2":          {Title: "Other Book", Series: "Atlas Wind", Authors: []string{"Other Author"}},
		"4-embedded-title.fb2":  {Title: "The Atlas Wind Story"},
		"5-reversed-title.fb2":  {Title: "Wind Atlas"},
		"6-split-fields.fb2":    {Title: "Atlas", Series: "Wind"},
		"7-typo-title.fb2":      {Title: "Atlsa Wind"},
		"8-embedded-author.fb2": {Title: "Novel Two", Authors: []string{"The Atlas Wind Writer"}},
		"9-embedded-series.fb2": {Title: "Other Two", Series: "Atlas Wind Chronicle"},
	})
	wantGeneral := []string{
		"1-title.fb2", "2-author.fb2", "3-series.fb2",
		"9-embedded-series.fb2", "4-embedded-title.fb2", "8-embedded-author.fb2",
		"5-reversed-title.fb2", "6-split-fields.fb2",
		"7-typo-title.fb2",
	}
	assertSearchKeys(t, dir, "atlas wind", wantGeneral...)
	assertTitleSearchKeys(t, dir, "atlas wind",
		"1-title.fb2", "4-embedded-title.fb2", "5-reversed-title.fb2", "7-typo-title.fb2")
	assertNameSearch(t, dir.SearchSeries, "atlas wind", "Atlas Wind", "Atlas Wind Chronicle")
	assertNameSearch(t, dir.SearchAuthors, "atlas wind", "Atlas Wind", "The Atlas Wind Writer")

	results := searchCatalog(t, dir, "atlas wind")
	for i := range results {
		switch results[i].ID.Key {
		case "3-series.fb2":
			if results[i].Metadata.Title != "Other Book" || results[i].Metadata.Series != "Atlas Wind" {
				t.Errorf("full-series metadata = %+v, want title Other Book and series Atlas Wind", results[i].Metadata)
			}
		case "2-author.fb2":
			if !slices.Equal(results[i].Metadata.Authors, []string{"Atlas Wind"}) {
				t.Errorf("full-author metadata authors = %v, want [Atlas Wind]", results[i].Metadata.Authors)
			}
			results[i].Metadata.Authors[0] = "Mutated Author"
		}
	}
	assertNameSearch(t, dir.SearchAuthors, "atlas wind", "Atlas Wind", "The Atlas Wind Writer")
	assertSearchKeys(t, dir, "mutated")
	again := searchCatalog(t, dir, "atlas wind")
	foundAuthor := false
	for _, entry := range again {
		if entry.ID.Key == "2-author.fb2" {
			foundAuthor = true
			if !slices.Equal(entry.Metadata.Authors, []string{"Atlas Wind"}) {
				t.Errorf("author metadata after result mutation = %v, want [Atlas Wind]", entry.Metadata.Authors)
			}
		}
	}
	if !foundAuthor {
		t.Error("search atlas wind is missing 2-author.fb2 after result mutation")
	}

	t.Run("more costly consecutive alignment loses to minimum-cost phrase", func(t *testing.T) {
		phraseDir, _ := newNameTestDirectory(t, map[string]book.Metadata{
			"phrase.fb2": {Title: "The Atlas Wind Story"},
			"costly.fb2": {Title: "Atlsa Wind Atlas"},
			"full.fb2":   {Title: "Atlas Wind"},
		})
		assertSearchKeys(t, phraseDir, "atlas wind", "full.fb2", "phrase.fb2", "costly.fb2")
		assertTitleSearchKeys(t, phraseDir, "atlas wind", "full.fb2", "phrase.fb2", "costly.fb2")
	})
}

func TestTC06_WordSearchNoTokensCancellationAndSnapshot(t *testing.T) {
	t.Run("empty tokens and cancellation", func(t *testing.T) {
		dir, reads := newNameTestDirectory(t, map[string]book.Metadata{
			"book.fb2": {Title: "Catalog Book", Authors: []string{"Author Name"}, Series: "Series Name"},
		})
		ctx := context.Background()
		for _, query := range []string{"", " \t\u2003 ", "...!! --", "\u0301"} {
			if got, err := dir.Search(ctx, query); err != nil || len(got) != 0 {
				t.Errorf("Search(%q) = %v, %v, want zero results and nil error", query, got, err)
			}
			if got, err := dir.SearchTitles(ctx, query); err != nil || len(got) != 0 {
				t.Errorf("SearchTitles(%q) = %v, %v, want zero results and nil error", query, got, err)
			}
			if got, err := dir.SearchAuthors(ctx, query); err != nil || len(got) != 0 {
				t.Errorf("SearchAuthors(%q) = %v, %v, want zero results and nil error", query, got, err)
			}
			if got, err := dir.SearchSeries(ctx, query); err != nil || len(got) != 0 {
				t.Errorf("SearchSeries(%q) = %v, %v, want zero results and nil error", query, got, err)
			}
		}
		if status := dir.Status(); status != (IndexStatus{}) {
			t.Fatalf("status after empty-token searches = %+v, want unindexed", status)
		}
		if len(reads) != 0 {
			t.Fatalf("metadata reads after empty-token searches = %v, want none", reads)
		}

		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if got, err := dir.Search(canceled, "catalog"); got != nil || !errors.Is(err, context.Canceled) {
			t.Errorf("Search(canceled) = %v, %v, want nil and context.Canceled", got, err)
		}
		if got, err := dir.SearchTitles(canceled, "catalog"); got != nil || !errors.Is(err, context.Canceled) {
			t.Errorf("SearchTitles(canceled) = %v, %v, want nil and context.Canceled", got, err)
		}
		if got, err := dir.SearchAuthors(canceled, "catalog"); got != nil || !errors.Is(err, context.Canceled) {
			t.Errorf("SearchAuthors(canceled) = %v, %v, want nil and context.Canceled", got, err)
		}
		if got, err := dir.SearchSeries(canceled, "catalog"); got != nil || !errors.Is(err, context.Canceled) {
			t.Errorf("SearchSeries(canceled) = %v, %v, want nil and context.Canceled", got, err)
		}
		if status := dir.Status(); status != (IndexStatus{}) {
			t.Fatalf("status after canceled searches = %+v, want unindexed", status)
		}
		if len(reads) != 0 {
			t.Fatalf("metadata reads after canceled searches = %v, want none", reads)
		}
	})

	t.Run("broad cap and selective postings", func(t *testing.T) {
		const tieCount = SearchResultLimit + 20
		metadata := map[string]book.Metadata{
			"exact.fb2": {Title: "Common"},
			"rare.fb2":  {Title: "Zephyrquill"},
			"blank.fb2": {Title: " "},
		}
		for i := 0; i < tieCount; i++ {
			metadata[fmt.Sprintf("tie-%03d.fb2", i)] = book.Metadata{Title: "Common story"}
		}
		dir, _ := newNameTestDirectory(t, metadata)
		want := []string{"exact.fb2"}
		for i := 0; i < SearchResultLimit-1; i++ {
			want = append(want, fmt.Sprintf("tie-%03d.fb2", i))
		}
		assertSearchKeys(t, dir, "common", want...)
		assertSearchKeys(t, dir, "zephyrquill", "rare.fb2")
		assertSearchKeys(t, dir, "zephryquill", "rare.fb2")

		ctx := context.Background()
		index, err := dir.acquireIndex(ctx, directoryIndexLazy, nil)
		if err != nil {
			t.Fatal(err)
		}
		wordID, ok := index.search.wordIDs["zephyrquill"]
		if !ok {
			t.Fatalf("vocabulary = %+v, want zephyrquill", index.search.words)
		}
		matches, err := index.search.wordMatches(ctx, "zephyrquill", false)
		if err != nil {
			t.Fatal(err)
		}
		if cost, ok := matches[wordID]; !ok || cost != 0 || len(matches) != 1 {
			t.Fatalf("wordMatches(zephyrquill) = %v, want only word %d at cost 0", matches, wordID)
		}
		var documentIDs []int
		if err := index.search.visitWordCandidates(ctx, matches, func(id int) bool {
			documentIDs = append(documentIDs, id)
			return true
		}); err != nil {
			t.Fatal(err)
		}
		if len(documentIDs) != 1 {
			t.Fatalf("rare word candidates = %v, want one document", documentIDs)
		}
		document := index.search.documents[documentIDs[0]]
		if document.entryIndex < 0 || document.entryIndex >= len(index.entries) || index.entries[document.entryIndex].ID.Key != "rare.fb2" {
			t.Fatalf("rare candidate entry = %+v, want rare.fb2", document)
		}
	})

	t.Run("immutable published snapshots", func(t *testing.T) {
		metadata := map[string]book.Metadata{
			"snap.fb2": {Title: "Stable Catalog", Authors: []string{"Original Author"}},
		}
		dir, reads := newNameTestDirectory(t, metadata)
		ctx := context.Background()
		first := searchCatalog(t, dir, "stable catalog")
		if len(first) != 1 || first[0].ID.Key != "snap.fb2" ||
			!slices.Equal(first[0].Metadata.Authors, []string{"Original Author"}) {
			t.Fatalf("initial search = %+v, want snap.fb2 with Original Author", first)
		}
		first[0].Metadata.Authors[0] = "Mutated Author"
		again := searchCatalog(t, dir, "stable catalog")
		if len(again) != 1 || !slices.Equal(again[0].Metadata.Authors, []string{"Original Author"}) {
			t.Fatalf("search after result mutation = %+v, want Original Author", again)
		}
		assertSearchKeys(t, dir, "mutated")

		metadata["snap.fb2"] = book.Metadata{Title: "Fresh Edition", Authors: []string{"New Author"}}
		assertSearchKeys(t, dir, "stable catalog", "snap.fb2")
		assertSearchKeys(t, dir, "fresh")
		assertTitleSearchKeys(t, dir, "stable", "snap.fb2")
		assertTitleSearchKeys(t, dir, "fresh")
		assertNameSearch(t, dir.SearchAuthors, "original author", "Original Author")
		if reads["snap.fb2"] != 1 {
			t.Fatalf("metadata reads before refresh = %d, want 1", reads["snap.fb2"])
		}

		if err := dir.Reindex(ctx); err != nil {
			t.Fatal(err)
		}
		assertSearchKeys(t, dir, "stable catalog")
		assertSearchKeys(t, dir, "fresh", "snap.fb2")
		assertTitleSearchKeys(t, dir, "stable")
		assertTitleSearchKeys(t, dir, "fresh", "snap.fb2")
		assertNameSearch(t, dir.SearchAuthors, "original author")
		assertNameSearch(t, dir.SearchAuthors, "new author", "New Author")
		if reads["snap.fb2"] != 2 {
			t.Fatalf("metadata reads after refresh = %d, want 2", reads["snap.fb2"])
		}
	})

	t.Run("in-flight cancellation during discovery and scoring", func(t *testing.T) {
		discoveryDir, _ := newNameTestDirectory(t, map[string]book.Metadata{
			"a.fb2": {Title: "Common Book"},
			"b.fb2": {Title: "Common Book"},
			"c.fb2": {Title: "Common Book"},
		})
		searchCatalog(t, discoveryDir, "common")
		discoveryBase, discoveryCancel := context.WithCancel(context.Background())
		defer discoveryCancel()
		discoveryCtx := &searchPhaseCancelContext{
			Context: discoveryBase, cancel: discoveryCancel, phase: "visitWordCandidates", remaining: 1,
		}
		if got, err := discoveryDir.Search(discoveryCtx, "common"); got != nil || !errors.Is(err, context.Canceled) {
			t.Errorf("Search canceled during candidate discovery = %v, %v, want nil and context.Canceled", got, err)
		}
		if !discoveryCtx.triggered {
			t.Error("context was not canceled during candidate discovery")
		}

		largeTitle := strings.TrimSpace(strings.Repeat("needle ", 2048))
		scoringDir, _ := newNameTestDirectory(t, map[string]book.Metadata{
			"large.fb2": {Title: largeTitle},
		})
		searchCatalog(t, scoringDir, "needle")
		scoringBase, scoringCancel := context.WithCancel(context.Background())
		defer scoringCancel()
		scoringCtx := &searchPhaseCancelContext{
			Context: scoringBase, cancel: scoringCancel, phase: "searchAssignmentCost", remaining: 1,
		}
		if got, err := scoringDir.Search(scoringCtx, "needle needle "); got != nil || !errors.Is(err, context.Canceled) {
			t.Errorf("Search canceled while scoring large candidate = %v, %v, want nil and context.Canceled", got, err)
		}
		if !scoringCtx.triggered {
			t.Error("context was not canceled while scoring large candidate")
		}
	})
}

func TestTC07_WordSearchTokenLengthLimit(t *testing.T) {
	word50 := strings.Repeat("ж", 50)
	word51 := strings.Repeat("ж", 51)

	t.Run("fifty code points match in all modes", func(t *testing.T) {
		dir, _ := newNameTestDirectory(t, map[string]book.Metadata{
			"boundary.fb2": {Title: word50, Authors: []string{word50}, Series: word50},
		})
		for _, query := range []string{word50, word50 + " "} {
			assertSearchKeys(t, dir, query, "boundary.fb2")
			assertTitleSearchKeys(t, dir, query, "boundary.fb2")
			assertNameSearch(t, dir.SearchAuthors, query, word50)
			assertNameSearch(t, dir.SearchSeries, query, word50)
		}
	})

	t.Run("overlong query returns nothing without indexing in all modes", func(t *testing.T) {
		metadata := map[string]book.Metadata{
			"book.fb2": {Title: "keyword " + word50, Authors: []string{"keyword"}, Series: "keyword"},
		}
		queries := []string{
			word51,
			"keyword " + word51,
			"keyword " + word51 + " ",
			word51 + " keyword",
		}
		modes := []struct {
			name   string
			search func(*Directory, context.Context, string) (int, error)
		}{
			{"general", func(dir *Directory, ctx context.Context, query string) (int, error) {
				results, err := dir.Search(ctx, query)
				return len(results), err
			}},
			{"title", func(dir *Directory, ctx context.Context, query string) (int, error) {
				results, err := dir.SearchTitles(ctx, query)
				return len(results), err
			}},
			{"authors", func(dir *Directory, ctx context.Context, query string) (int, error) {
				results, err := dir.SearchAuthors(ctx, query)
				return len(results), err
			}},
			{"series", func(dir *Directory, ctx context.Context, query string) (int, error) {
				results, err := dir.SearchSeries(ctx, query)
				return len(results), err
			}},
		}
		for _, mode := range modes {
			mode := mode
			t.Run(mode.name, func(t *testing.T) {
				dir, reads := newNameTestDirectory(t, metadata)
				for _, query := range queries {
					got, err := mode.search(dir, context.Background(), query)
					if err != nil || got != 0 {
						t.Errorf("%s(%q) = %d results, %v, want 0 and nil error", mode.name, query, got, err)
					}
					if status := dir.Status(); status != (IndexStatus{}) {
						t.Fatalf("%s(%q) started indexing: status %+v, want unindexed", mode.name, query, status)
					}
					if len(reads) != 0 {
						t.Fatalf("%s(%q) read metadata %v, want none", mode.name, query, reads)
					}
				}
			})
		}
	})

	t.Run("overlong metadata is not matched by a truncated prefix", func(t *testing.T) {
		dir, _ := newNameTestDirectory(t, map[string]book.Metadata{
			"boundary.fb2":        {Title: word50, Authors: []string{word50}, Series: word50},
			"overlong-title.fb2":  {Title: word51},
			"overlong-author.fb2": {Title: "Other", Authors: []string{word51}},
			"overlong-series.fb2": {Title: "Another", Series: word51},
		})
		for _, query := range []string{word50, word50 + " "} {
			assertSearchKeys(t, dir, query, "boundary.fb2")
			assertTitleSearchKeys(t, dir, query, "boundary.fb2")
			assertNameSearch(t, dir.SearchAuthors, query, word50)
			assertNameSearch(t, dir.SearchSeries, query, word50)
		}
	})

	t.Run("overlong barrier blocks phrase bonus and exact field promotion", func(t *testing.T) {
		dir, _ := newNameTestDirectory(t, map[string]book.Metadata{
			"barrier.fb2":       {Title: "alpha " + word51 + " beta"},
			"phrase-target.fb2": {Title: "zeta alpha beta"},
			"edge-decoy.fb2":    {Title: "! beta " + word51},
			"exact-target.fb2":  {Title: "beta"},
		})
		phraseWant := []string{"phrase-target.fb2", "barrier.fb2"}
		betaWant := []string{"exact-target.fb2", "edge-decoy.fb2", "barrier.fb2", "phrase-target.fb2"}
		for _, query := range []string{"alpha beta", "beta"} {
			want := betaWant
			if query == "alpha beta" {
				want = phraseWant
			}
			assertSearchKeys(t, dir, query, want...)
			assertTitleSearchKeys(t, dir, query, want...)
		}
	})

	t.Run("authors and series preserve barriers and partial fields", func(t *testing.T) {
		dir, _ := newNameTestDirectory(t, map[string]book.Metadata{
			"barrier.fb2": {Title: "A", Authors: []string{"alpha " + word51 + " beta"}, Series: "sigma " + word51 + " tau"},
			"phrase.fb2":  {Title: "B", Authors: []string{"zeta alpha beta"}, Series: "omega sigma tau"},
			"edge.fb2":    {Title: "C", Authors: []string{"! beta " + word51}, Series: "! tau " + word51},
			"exact.fb2":   {Title: "D", Authors: []string{"beta"}, Series: "tau"},
		})
		assertNameSearch(t, dir.SearchAuthors, "alpha beta", "zeta alpha beta", "alpha "+word51+" beta")
		assertNameSearch(t, dir.SearchSeries, "sigma tau", "omega sigma tau", "sigma "+word51+" tau")
		assertNameSearch(t, dir.SearchAuthors, "beta",
			"beta", "! beta "+word51, "alpha "+word51+" beta", "zeta alpha beta")
		assertNameSearch(t, dir.SearchSeries, "tau",
			"tau", "! tau "+word51, "omega sigma tau", "sigma "+word51+" tau")
	})
}

type searchPhaseCancelContext struct {
	context.Context
	cancel    context.CancelFunc
	phase     string
	remaining int
	triggered bool
}

func (ctx *searchPhaseCancelContext) Err() error {
	if err := ctx.Context.Err(); err != nil {
		return err
	}
	if !stackHasFunction(ctx.phase) {
		return nil
	}
	if ctx.remaining > 0 {
		ctx.remaining--
		return nil
	}
	ctx.triggered = true
	ctx.cancel()
	return ctx.Context.Err()
}
