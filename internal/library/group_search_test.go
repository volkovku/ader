package library

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ader/internal/book"
)

func testGroupKey(name string) string {
	return strings.ToLower(normalizeWhitespace(name))
}

func testGroupMemberKeys(metadata map[string]book.Metadata, scope BookScope, name string) map[string]bool {
	want := testGroupKey(name)
	members := make(map[string]bool)
	for key, value := range metadata {
		switch scope {
		case BookScopeAuthor:
			for _, author := range value.Authors {
				if testGroupKey(author) == want {
					members[key] = true
				}
			}
		case BookScopeSeries:
			if testGroupKey(value.Series) == want {
				members[key] = true
			}
		}
	}
	return members
}

func testEntryKeys(entries []Entry) []string {
	keys := make([]string, len(entries))
	for i, entry := range entries {
		keys[i] = entry.ID.Key
	}
	return keys
}

func sortedTestEntryKeys(entries []Entry) []string {
	keys := testEntryKeys(entries)
	slices.Sort(keys)
	return keys
}

func filterEntriesByKeys(entries []Entry, keys map[string]bool) []Entry {
	filtered := make([]Entry, 0, len(entries))
	for _, entry := range entries {
		if keys[entry.ID.Key] {
			filtered = append(filtered, entry)
		}
	}
	return filtered
}

func requireGroupBooksMatchAll(t *testing.T, dir *Directory, ctx context.Context, query, name string, scope BookScope, members map[string]bool) []Entry {
	t.Helper()
	got, total, err := dir.FindGroupBooks(ctx, query, name, scope, BookOrderSource)
	if err != nil {
		t.Fatalf("FindGroupBooks(%q, %q, %d): %v", query, name, scope, err)
	}
	all, _, err := dir.FindBooks(ctx, query, BookScopeAll, BookOrderSource)
	if err != nil {
		t.Fatalf("FindBooks(%q, all): %v", query, err)
	}
	want := filterEntriesByKeys(all, members)
	if !slices.Equal(testEntryKeys(got), testEntryKeys(want)) {
		t.Errorf("FindGroupBooks(%q, %q, %d) keys = %v, want unrestricted All restricted to members %v",
			query, name, scope, testEntryKeys(got), testEntryKeys(want))
	}
	if total != len(want) {
		t.Errorf("FindGroupBooks(%q, %q, %d) total = %d, want %d", query, name, scope, total, len(want))
	}
	for _, entry := range got {
		if !members[entry.ID.Key] {
			t.Errorf("FindGroupBooks(%q, %q, %d) returned outside entry %q", query, name, scope, entry.ID.Key)
		}
		if entry.ID.Source != dir.ID() {
			t.Errorf("entry %q source = %q, want %q", entry.ID.Key, entry.ID.Source, dir.ID())
		}
	}
	return got
}

func TestFindGroupBooksUsesAllFieldsInExactGroup(t *testing.T) {
	ctx := context.Background()
	metadata := map[string]book.Metadata{
		"author-fuzzy.fb2": {
			Authors: []string{"Лев Толстой"},
			Title:   "Ветр",
		},
		"author-coauthor.fb2": {
			Authors: []string{"Лев Толстой", "Ветер Писатель"},
			Title:   "Тихий",
		},
		"author-series.fb2": {
			Authors: []string{"Лев Толстой"},
			Series:  "Ветер",
			Title:   "Повесть",
		},
		"author-number.fb2": {
			Authors:      []string{"Лев Толстой"},
			Series:       "Война",
			SeriesNumber: book.ParseSeriesNumber("42", false),
			Title:        "Том",
		},
		"author-case.fb2": {
			Authors: []string{"  ЛЕВ   толстой "},
			Title:   "Ветер",
		},
		"author-yo.fb2": {
			Authors: []string{"Лёв Толстой"},
			Title:   "Ветер",
		},
		"series-fuzzy.fb2": {
			Authors: []string{"Другой Автор"},
			Series:  "Хроника",
			Title:   "Ветр",
		},
		"series-coauthor.fb2": {
			Authors: []string{"Ветер Писатель"},
			Series:  "Хроника",
			Title:   "Тихий",
		},
		"series-case.fb2": {
			Authors: []string{"Третий Автор"},
			Series:  "  ХРОНИКА ",
			Title:   "Ветер",
		},
		"series-number.fb2": {
			Authors:      []string{"Четвертый Автор"},
			Series:       "Хроника",
			SeriesNumber: book.ParseSeriesNumber("42", false),
			Title:        "Том",
		},
		"series-yo.fb2": {
			Authors: []string{"Пятый Автор"},
			Series:  "Хрёника",
			Title:   "Ветер",
		},
		"outside.fb2": {
			Authors: []string{"Другой Автор"},
			Series:  "Другая",
			Title:   "Ветер",
		},
		"outside-number.fb2": {
			Authors:      []string{"Другой Автор"},
			Series:       "Другая",
			SeriesNumber: book.ParseSeriesNumber("42", false),
			Title:        "Том",
		},
	}
	dir, _ := newNameTestDirectory(t, metadata)

	authorName := "  ЛЕВ   толстой "
	authorMembers := testGroupMemberKeys(metadata, BookScopeAuthor, authorName)
	if len(authorMembers) != 5 {
		t.Fatalf("author fixture members = %v, want five exact members", authorMembers)
	}
	authorBooks := requireGroupBooksMatchAll(t, dir, ctx, "ветер", authorName, BookScopeAuthor, authorMembers)
	wantAuthor := []string{"author-case.fb2", "author-coauthor.fb2", "author-fuzzy.fb2", "author-series.fb2"}
	gotAuthor := sortedTestEntryKeys(authorBooks)
	slices.Sort(wantAuthor)
	if !slices.Equal(gotAuthor, wantAuthor) {
		t.Errorf("author filter keys = %v, want fuzzy title, coauthor and series matches %v", gotAuthor, wantAuthor)
	}
	authorNumber := requireGroupBooksMatchAll(t, dir, ctx, "42", authorName, BookScopeAuthor, authorMembers)
	if keys := testEntryKeys(authorNumber); !slices.Equal(keys, []string{"author-number.fb2"}) {
		t.Errorf("author series-number filter keys = %v, want [author-number.fb2]", keys)
	}
	for _, entry := range authorBooks {
		if entry.ID.Key == "author-yo.fb2" {
			t.Error("author filter merged the е/ё spelling variant into the exact group")
		}
	}

	seriesName := "  ХРОНИКА  "
	seriesMembers := testGroupMemberKeys(metadata, BookScopeSeries, seriesName)
	if len(seriesMembers) != 4 {
		t.Fatalf("series fixture members = %v, want four exact members", seriesMembers)
	}
	seriesBooks := requireGroupBooksMatchAll(t, dir, ctx, "ветер", seriesName, BookScopeSeries, seriesMembers)
	wantSeries := []string{"series-coauthor.fb2", "series-case.fb2", "series-fuzzy.fb2"}
	slices.Sort(wantSeries)
	if got := sortedTestEntryKeys(seriesBooks); !slices.Equal(got, wantSeries) {
		t.Errorf("series filter keys = %v, want fuzzy title, coauthor and title matches %v", got, wantSeries)
	}
	seriesNumber := requireGroupBooksMatchAll(t, dir, ctx, "42", seriesName, BookScopeSeries, seriesMembers)
	if keys := testEntryKeys(seriesNumber); !slices.Equal(keys, []string{"series-number.fb2"}) {
		t.Errorf("series number filter keys = %v, want [series-number.fb2]", keys)
	}

	// Exact group matching only lowercases and normalizes whitespace; е and ё
	// are distinct keys, and spelling-only or prefix group names do not match.
	yoAuthor := requireGroupBooksMatchAll(t, dir, ctx, "ветер", "Лёв Толстой", BookScopeAuthor,
		testGroupMemberKeys(metadata, BookScopeAuthor, "Лёв Толстой"))
	if keys := testEntryKeys(yoAuthor); !slices.Equal(keys, []string{"author-yo.fb2"}) {
		t.Errorf("ё author group keys = %v, want only author-yo.fb2", keys)
	}
	yoSeries := requireGroupBooksMatchAll(t, dir, ctx, "ветер", "Хрёника", BookScopeSeries,
		testGroupMemberKeys(metadata, BookScopeSeries, "Хрёника"))
	if keys := testEntryKeys(yoSeries); !slices.Equal(keys, []string{"series-yo.fb2"}) {
		t.Errorf("ё series group keys = %v, want only series-yo.fb2", keys)
	}
	for _, tc := range []struct {
		name  string
		scope BookScope
	}{
		{name: "Лев Толстй", scope: BookScopeAuthor},
		{name: "Лев", scope: BookScopeAuthor},
		{name: "Хроник", scope: BookScopeSeries},
	} {
		got, total, err := dir.FindGroupBooks(ctx, "ветер", tc.name, tc.scope, BookOrderSource)
		if err != nil || len(got) != 0 || total != 0 {
			t.Errorf("FindGroupBooks(%q) = %v, %d, %v, want no matches for non-exact name", tc.name, testEntryKeys(got), total, err)
		}
	}

	// Results own cloned metadata just like FindBooks.
	cloned := requireGroupBooksMatchAll(t, dir, ctx, "42", "Лев Толстой", BookScopeAuthor,
		testGroupMemberKeys(metadata, BookScopeAuthor, "Лев Толстой"))
	if len(cloned) != 1 || cloned[0].Metadata.SeriesNumber == nil {
		t.Fatalf("author number result = %+v, want one numbered entry", cloned)
	}
	cloned[0].Metadata.Title = "Mutated Title"
	cloned[0].Metadata.Authors[0] = "Mutated Author"
	*cloned[0].Metadata.SeriesNumber = *book.ParseSeriesNumber("99", false)
	again := requireGroupBooksMatchAll(t, dir, ctx, "42", "Лев Толстой", BookScopeAuthor,
		testGroupMemberKeys(metadata, BookScopeAuthor, "Лев Толстой"))
	if len(again) != 1 || again[0].Metadata.Title != "Том" || again[0].Metadata.Authors[0] != "Лев Толстой" ||
		again[0].Metadata.SeriesNumber == nil || again[0].Metadata.SeriesNumber.String() != "42" {
		t.Errorf("group result after caller mutation = %+v, want original cloned metadata", again)
	}
}

func TestFindGroupBooksCapsAfterMembershipAndSort(t *testing.T) {
	ctx := context.Background()
	const groupSize = SearchResultLimit + 20
	const outsideSize = SearchResultLimit + 20
	for _, tc := range []struct {
		name  string
		scope BookScope
	}{
		{name: "author", scope: BookScopeAuthor},
		{name: "series", scope: BookScopeSeries},
	} {
		t.Run(tc.name, func(t *testing.T) {
			groupName := "Group " + tc.name
			metadata := make(map[string]book.Metadata, groupSize+outsideSize)
			var memberKeys, sortedMembers, outsideKeys []string
			for i := 0; i < groupSize; i++ {
				key := fmt.Sprintf("%s-member-%03d.fb2", tc.name, i)
				title := fmt.Sprintf("Needle %s Member %03d", tc.name, groupSize-1-i)
				entry := book.Metadata{
					Authors: []string{fmt.Sprintf("Author %03d", i)},
					Series:  fmt.Sprintf("Series %03d", i),
					Title:   title,
				}
				switch tc.scope {
				case BookScopeAuthor:
					entry.Authors = []string{groupName}
				case BookScopeSeries:
					entry.Series = groupName
				}
				metadata[key] = entry
				memberKeys = append(memberKeys, key)
			}
			sortedMembers = slices.Clone(memberKeys)
			slices.SortFunc(sortedMembers, func(left, right string) int {
				return strings.Compare(metadata[left].Title, metadata[right].Title)
			})
			for i := 0; i < outsideSize; i++ {
				key := fmt.Sprintf("%s-outside-%03d.fb2", tc.name, i)
				metadata[key] = book.Metadata{
					Authors: []string{"Outside Author"},
					Series:  "Outside Series",
					Title:   fmt.Sprintf("A Needle Outside %03d", i),
				}
				outsideKeys = append(outsideKeys, key)
			}
			if len(outsideKeys) <= SearchResultLimit {
				t.Fatalf("fixture outside matches = %d, want more than %d", len(outsideKeys), SearchResultLimit)
			}
			want := sortedMembers[:SearchResultLimit]
			lateMember := memberKeys[groupSize-1]
			if !slices.Contains(want, lateMember) {
				t.Fatalf("fixture late member %q (traversal rank %d) missing from title top %d",
					lateMember, groupSize-1, SearchResultLimit)
			}
			if slices.Equal(memberKeys[:SearchResultLimit], want) {
				t.Fatalf("fixture title order matches document traversal; cap-before-sort would pass")
			}
			outsideLast := metadata[outsideKeys[outsideSize-1]].Title
			memberFirst := metadata[want[0]].Title
			if strings.Compare(strings.ToLower(outsideLast), strings.ToLower(memberFirst)) >= 0 {
				t.Fatalf("fixture outside title %q must sort before first retained member title %q", outsideLast, memberFirst)
			}
			dir, _ := newNameTestDirectory(t, metadata)

			got, total, err := dir.FindGroupBooks(ctx, "needle", groupName, tc.scope, BookOrderTitle)
			if err != nil {
				t.Fatalf("FindGroupBooks: %v", err)
			}
			if total != groupSize {
				t.Errorf("FindGroupBooks total = %d, want %d matching members", total, groupSize)
			}
			if len(got) != SearchResultLimit {
				t.Fatalf("FindGroupBooks returned %d books, want capped %d", len(got), SearchResultLimit)
			}
			if keys := testEntryKeys(got); !slices.Equal(keys, want) {
				t.Errorf("FindGroupBooks title-order keys = %v, want first %d sorted members %v",
					keys, SearchResultLimit, want)
			}
			for _, key := range testEntryKeys(got) {
				if slices.Contains(outsideKeys, key) {
					t.Errorf("outside book %q displaced a retained group member", key)
				}
			}

			all, exactTotal, err := dir.FindBooks(ctx, groupName, tc.scope, BookOrderSource)
			if err != nil {
				t.Fatalf("FindBooks exact group: %v", err)
			}
			if exactTotal != groupSize || len(all) != groupSize {
				t.Errorf("FindBooks exact group total=%d len=%d, want all %d members", exactTotal, len(all), groupSize)
			}
			if keys := testEntryKeys(all); !slices.Equal(keys, sortedMembers) {
				t.Errorf("FindBooks exact group keys = %v, want all members in title order %v", keys, sortedMembers)
			}
		})
	}
}

func TestFindGroupBooksBlankMissingAndCanceled(t *testing.T) {
	ctx := context.Background()
	metadata := map[string]book.Metadata{
		"book.fb2": {Title: "Needle", Authors: []string{"Author"}, Series: "Series"},
	}
	fresh, reads := newNameTestDirectory(t, metadata)
	for _, scope := range []BookScope{BookScopeAuthor, BookScopeSeries} {
		for _, query := range []string{"", " \t\u2003 ", "...!!", " — "} {
			got, total, err := fresh.FindGroupBooks(ctx, query, "Author", scope, BookOrderTitle)
			if got != nil || total != 0 || err != nil {
				t.Errorf("FindGroupBooks(%q, scope %d) = %v, %d, %v, want nil, zero and nil",
					query, scope, got, total, err)
			}
		}
	}
	if len(reads) != 0 || fresh.Status() != (IndexStatus{}) {
		t.Fatalf("blank or tokenless FindGroupBooks indexed source reads=%v status=%+v, want unindexed", reads, fresh.Status())
	}

	for _, scope := range []BookScope{BookScopeAuthor, BookScopeSeries} {
		got, total, err := fresh.FindGroupBooks(ctx, "needle", "Missing Group", scope, BookOrderTitle)
		if got != nil || total != 0 || err != nil {
			t.Errorf("missing exact name scope %d = %v, %d, %v, want nil, zero and nil", scope, got, total, err)
		}
	}
	got, total, err := fresh.FindGroupBooks(ctx, "needle", " \t ", BookScopeAuthor, BookOrderTitle)
	if got != nil || total != 0 || err != nil {
		t.Errorf("empty normalized name = %v, %d, %v, want nil, zero and nil", got, total, err)
	}

	canceledFresh, canceledReads := newNameTestDirectory(t, metadata)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for _, scope := range []BookScope{BookScopeAuthor, BookScopeSeries} {
		for _, query := range []string{"", "needle"} {
			got, total, err := canceledFresh.FindGroupBooks(canceled, query, "Author", scope, BookOrderTitle)
			if got != nil || total != 0 || !errors.Is(err, context.Canceled) {
				t.Errorf("canceled FindGroupBooks(%q, scope %d) = %v, %d, %v, want nil, zero and context.Canceled",
					query, scope, got, total, err)
			}
		}
	}
	if len(canceledReads) != 0 || canceledFresh.Status() != (IndexStatus{}) {
		t.Fatalf("canceled FindGroupBooks indexed source reads=%v status=%+v, want unindexed", canceledReads, canceledFresh.Status())
	}

	before := fresh.Status()
	for _, scope := range []BookScope{BookScopeAuthor, BookScopeSeries} {
		for _, query := range []string{"", "needle"} {
			got, total, err := fresh.FindGroupBooks(canceled, query, "Author", scope, BookOrderTitle)
			if got != nil || total != 0 || !errors.Is(err, context.Canceled) {
				t.Errorf("warm canceled FindGroupBooks(%q, scope %d) = %v, %d, %v, want nil, zero and context.Canceled",
					query, scope, got, total, err)
			}
		}
	}
	if fresh.Status() != before {
		t.Errorf("warm canceled calls changed status %+v, want %+v", fresh.Status(), before)
	}

	missing := newTestDirectory(t, filepath.Join(t.TempDir(), "missing"))
	got, total, err = missing.FindGroupBooks(ctx, "needle", "Author", BookScopeAuthor, BookOrderTitle)
	if got != nil || total != 0 || !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing root FindGroupBooks = %v, %d, %v, want nil, zero and os.ErrNotExist", got, total, err)
	}
}
