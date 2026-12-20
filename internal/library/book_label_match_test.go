package library

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"ader/internal/book"
)

type wantLabelHighlight struct {
	text       string
	occurrence int
}

func bookLabelTestEntry(key, title string, authors []string, series, number string, seriesWidth int) Entry {
	entry := Entry{
		ID: EntryID{Source: "label-source", Key: key},
		Metadata: book.Metadata{
			Title:   title,
			Authors: authors,
			Series:  series,
		},
		seriesWidth: seriesWidth,
	}
	if number != "" {
		entry.Metadata.SeriesNumber = book.ParseSeriesNumber(number, false)
	}
	return entry
}

func snapshotBookLabelEntries(entries []Entry) []Entry {
	snapshot := make([]Entry, len(entries))
	for index, entry := range entries {
		snapshot[index] = entry
		snapshot[index].Metadata.Authors = slices.Clone(entry.Metadata.Authors)
		if entry.Metadata.SeriesNumber != nil {
			number := *entry.Metadata.SeriesNumber
			snapshot[index].Metadata.SeriesNumber = &number
		}
	}
	return snapshot
}

func nthSubstringOffset(t *testing.T, text, sub string, occurrence int) int {
	t.Helper()
	offset := 0
	for index := 0; index <= occurrence; index++ {
		found := strings.Index(text[offset:], sub)
		if found < 0 {
			t.Fatalf("label %q does not contain occurrence %d of %q", text, occurrence, sub)
		}
		found += offset
		if index == occurrence {
			return found
		}
		offset = found + len(sub)
	}
	t.Fatalf("unreachable")
	return -1
}

func requireBookLabel(t *testing.T, got BookLabel, wantText string, want ...wantLabelHighlight) {
	t.Helper()
	if got.Text != wantText {
		t.Errorf("BookLabel.Text = %q, want %q", got.Text, wantText)
	}
	if len(got.Matches) != len(want) {
		t.Fatalf("BookLabel(%q).Matches = %v, want %d matches %v", wantText, got.Matches, len(want), want)
	}
	for index, span := range got.Matches {
		if span.Start < 0 || span.End < span.Start || span.End > len(got.Text) ||
			!utf8.ValidString(got.Text[span.Start:span.End]) ||
			(span.Start < len(got.Text) && !utf8.RuneStart(got.Text[span.Start])) ||
			(span.End < len(got.Text) && !utf8.RuneStart(got.Text[span.End])) {
			t.Errorf("BookLabel(%q).Matches[%d] = %+v, want valid UTF-8 byte bounds", wantText, index, span)
			continue
		}
		if index > 0 && span.Start < got.Matches[index-1].End {
			t.Errorf("BookLabel(%q).Matches = %v, want sorted nonoverlapping spans", wantText, got.Matches)
		}
		start := nthSubstringOffset(t, got.Text, want[index].text, want[index].occurrence)
		wantSpan := MatchSpan{Start: start, End: start + len(want[index].text)}
		if span != wantSpan {
			t.Errorf("BookLabel(%q).Matches[%d] = %+v (%q), want %+v (%q)",
				wantText, index, span, got.Text[span.Start:span.End], wantSpan, want[index].text)
		}
	}
}

func newBookLabelTestMatcher(t *testing.T, ctx context.Context, query string, scope BookScope, group string) *BookLabelMatcher {
	t.Helper()
	matcher, err := NewBookLabelMatcher(ctx, query, scope, group)
	if err != nil {
		t.Fatalf("NewBookLabelMatcher(%q, %v, %q): %v", query, scope, group, err)
	}
	if matcher == nil {
		t.Fatalf("NewBookLabelMatcher(%q, %v, %q) = nil, want matcher", query, scope, group)
	}
	return matcher
}

func requireBookLabelFor(t *testing.T, matcher *BookLabelMatcher, entry Entry, wantText string, want ...wantLabelHighlight) {
	t.Helper()
	label, err := matcher.Label(context.Background(), entry)
	if err != nil {
		t.Fatalf("Label(%q): %v", entry.ID.Key, err)
	}
	requireBookLabel(t, label, wantText, want...)
}

type cancelAfterChecksContext struct {
	context.Context
	cancel    context.CancelFunc
	remaining int
	canceled  bool
}

func (ctx *cancelAfterChecksContext) Err() error {
	if err := ctx.Context.Err(); err != nil {
		return err
	}
	if ctx.remaining > 0 {
		ctx.remaining--
		return nil
	}
	if !ctx.canceled {
		ctx.canceled = true
		ctx.cancel()
	}
	return context.Canceled
}

func newBookLabelINPXDirectory(t *testing.T) *Directory {
	t.Helper()
	root := t.TempDir()
	writeZipMembers(t, filepath.Join(root, "catalog.inpx"),
		zipTestEntry{name: "books.inp", data: tableText(
			defaultSchemaRow("Ursula", "Shared", "Cycle", "2", "padded/cycle-two", "1", "0", "fb2"),
			defaultSchemaRow("Ursula", "Shared Ten", "Cycle", "10", "padded/cycle-ten", "2", "0", "fb2"),
			defaultSchemaRow("Ursula", "Shared Two Long", "Long", "2", "padded/long-two", "3", "0", "fb2"),
			defaultSchemaRow("Ursula", "Shared Hundred", "Long", "100", "padded/long-hundred", "4", "0", "fb2"),
			defaultSchemaRow("Atlas Writer", " \t", "", "0", "sub/secret-member", "5", "0", "fb2"),
			defaultSchemaRow("Other Writer", "", "", "", "nested/loose", "6", "0", "fb2"),
		)},
	)
	dir := newTestDirectory(t, root)
	if err := dir.Reindex(context.Background()); err != nil {
		t.Fatalf("index INPX fixture: %v", err)
	}
	status := dir.Status()
	if !status.Indexed || !status.INPX || status.BookCount != 6 || status.SkippedINPXFiles != 0 || status.SkippedINPXRows != 0 {
		t.Fatalf("INPX fixture status = %+v, want six indexed INPX books without warnings", status)
	}
	return dir
}

func TestTC01_BookLabelMatcherExplainsAllAndTitleHits(t *testing.T) {
	ctx := context.Background()

	exact := bookLabelTestEntry("exact.fb2", "Atlas", nil, "", "", 0)
	similar := bookLabelTestEntry("similar.fb2", "Atlas Atlan", nil, "", "", 0)
	repeatSingle := bookLabelTestEntry("repeat-single.fb2", "Atlas Atlas", nil, "", "", 0)
	prefix := bookLabelTestEntry("prefix.fb2", "Windward", nil, "", "", 0)
	exactOverPrefix := bookLabelTestEntry("catalog-cat.fb2", "Catalog Cat", nil, "", "", 0)
	seriesEntry := bookLabelTestEntry("series.fb2", "A Shared World", []string{"Ursula K. Le Guin"}, "Cycle", "2", 2)
	authorOnly := bookLabelTestEntry("author-only.fb2", "Wind Book", []string{"Atlas Writer"}, "", "", 0)
	titleOnly := bookLabelTestEntry("title-only.fb2", "Atlas Book", []string{"Other Writer"}, "", "", 0)
	echoRepeat := bookLabelTestEntry("echo-repeat.fb2", "Echo Echo", nil, "", "", 0)
	echoSingle := bookLabelTestEntry("echo-single.fb2", "Echo", nil, "", "", 0)
	echoPrefix := bookLabelTestEntry("echo-prefix.fb2", "Echo Echoing", nil, "", "", 0)
	windConflict := bookLabelTestEntry("wind-conflict.fb2", "Winds Wind", nil, "", "", 0)
	windSeparated := bookLabelTestEntry("wind-separated.fb2", "Wind of Winds", nil, "", "", 0)
	phrase := bookLabelTestEntry("phrase.fb2", "Blue Red Red Blue", nil, "", "", 0)

	t.Run("exact typo and whole-word alternatives", func(t *testing.T) {
		atlas := newBookLabelTestMatcher(t, ctx, "atlas", BookScopeAll, "")
		requireBookLabelFor(t, atlas, exact, "Atlas", wantLabelHighlight{"Atlas", 0})
		requireBookLabelFor(t, atlas, similar, "Atlas Atlan", wantLabelHighlight{"Atlas", 0})
		requireBookLabelFor(t, atlas, repeatSingle, "Atlas Atlas", wantLabelHighlight{"Atlas", 0})

		typo := newBookLabelTestMatcher(t, ctx, "atles", BookScopeAll, "")
		requireBookLabelFor(t, typo, exact, "Atlas", wantLabelHighlight{"Atlas", 0})

		prefixMatcher := newBookLabelTestMatcher(t, ctx, "wind", BookScopeAll, "")
		requireBookLabelFor(t, prefixMatcher, prefix, "Windward", wantLabelHighlight{"Wind", 0})
		noSubstring := newBookLabelTestMatcher(t, ctx, "ward", BookScopeAll, "")
		requireBookLabelFor(t, noSubstring, prefix, "Windward")

		exactMatcher := newBookLabelTestMatcher(t, ctx, "cat", BookScopeAll, "")
		requireBookLabelFor(t, exactMatcher, exactOverPrefix, "Catalog Cat", wantLabelHighlight{"Cat", 1})
	})

	t.Run("searched fields and true title scope", func(t *testing.T) {
		allCycle := newBookLabelTestMatcher(t, ctx, "cycle", BookScopeAll, "")
		requireBookLabelFor(t, allCycle, seriesEntry,
			"Ursula K. Le Guin. Cycle #02. A Shared World", wantLabelHighlight{"Cycle", 0})

		titleCycle := newBookLabelTestMatcher(t, ctx, "cycle", BookScopeTitle, "")
		requireBookLabelFor(t, titleCycle, seriesEntry, "Ursula K. Le Guin. Cycle #02. A Shared World")

		titleShared := newBookLabelTestMatcher(t, ctx, "shared", BookScopeTitle, "")
		requireBookLabelFor(t, titleShared, seriesEntry,
			"Ursula K. Le Guin. Cycle #02. A Shared World", wantLabelHighlight{"Shared", 0})

		titleAuthor := newBookLabelTestMatcher(t, ctx, "ursula", BookScopeTitle, "")
		requireBookLabelFor(t, titleAuthor, seriesEntry, "Ursula K. Le Guin. Cycle #02. A Shared World")

		allAuthor := newBookLabelTestMatcher(t, ctx, "ursula", BookScopeAll, "")
		requireBookLabelFor(t, allAuthor, seriesEntry,
			"Ursula K. Le Guin. Cycle #02. A Shared World", wantLabelHighlight{"Ursula", 0})

		titleDistractor := newBookLabelTestMatcher(t, ctx, "atlas", BookScopeTitle, "")
		requireBookLabelFor(t, titleDistractor, authorOnly, "Atlas Writer. Wind Book")

		allAuthorDistractor := newBookLabelTestMatcher(t, ctx, "atlas", BookScopeAll, "")
		requireBookLabelFor(t, allAuthorDistractor, authorOnly, "Atlas Writer. Wind Book", wantLabelHighlight{"Atlas", 0})

		titleHit := newBookLabelTestMatcher(t, ctx, "atlas", BookScopeTitle, "")
		requireBookLabelFor(t, titleHit, titleOnly, "Other Writer. Atlas Book", wantLabelHighlight{"Atlas", 0})
	})

	t.Run("distinct minimum-cost occurrences and phrase preference", func(t *testing.T) {
		echo := newBookLabelTestMatcher(t, ctx, "echo echo", BookScopeAll, "")
		requireBookLabelFor(t, echo, echoRepeat, "Echo Echo", wantLabelHighlight{"Echo", 0}, wantLabelHighlight{"Echo", 1})
		requireBookLabelFor(t, echo, echoSingle, "Echo")
		requireBookLabelFor(t, echo, echoPrefix, "Echo Echoing", wantLabelHighlight{"Echo", 0}, wantLabelHighlight{"Echo", 1})

		wind := newBookLabelTestMatcher(t, ctx, "wind wind", BookScopeAll, "")
		requireBookLabelFor(t, wind, windConflict, "Winds Wind", wantLabelHighlight{"Wind", 0}, wantLabelHighlight{"Wind", 1})
		requireBookLabelFor(t, wind, windSeparated, "Wind of Winds", wantLabelHighlight{"Wind", 0}, wantLabelHighlight{"Wind", 1})

		phraseMatcher := newBookLabelTestMatcher(t, ctx, "red blue", BookScopeAll, "")
		requireBookLabelFor(t, phraseMatcher, phrase, "Blue Red Red Blue",
			wantLabelHighlight{"Red", 1}, wantLabelHighlight{"Blue", 1})
	})

	t.Run("Batch labels align with supplied entries", func(t *testing.T) {
		entries := []Entry{similar, exact, phrase}
		snapshot := snapshotBookLabelEntries(entries)
		matcher := newBookLabelTestMatcher(t, ctx, "atlas", BookScopeAll, "")
		labels, err := matcher.Labels(ctx, entries)
		if err != nil || len(labels) != len(entries) {
			t.Fatalf("Labels() = %d labels, %v, want %d labels and nil error", len(labels), err, len(entries))
		}
		requireBookLabel(t, labels[0], "Atlas Atlan", wantLabelHighlight{"Atlas", 0})
		requireBookLabel(t, labels[1], "Atlas", wantLabelHighlight{"Atlas", 0})
		requireBookLabel(t, labels[2], "Blue Red Red Blue")
		if !reflect.DeepEqual(entries, snapshot) {
			t.Errorf("Labels() changed source entries: got %+v, want %+v", entries, snapshot)
		}
	})
}

func TestTC02_BookLabelMatcherMapsPaddedFallbackGroupsAndCancellation(t *testing.T) {
	ctx := context.Background()
	dir := newBookLabelINPXDirectory(t)

	t.Run("padded series digits", func(t *testing.T) {
		lookup := searchCatalog(t, dir, "2")
		if len(lookup) != 2 {
			t.Fatalf("INPX search %q = %+v, want the two number-2 books", "2", lookup)
		}
		paddedTwo := entryByKey(t, lookup, "books.zip\x00padded/cycle-two.fb2")
		paddedThree := entryByKey(t, lookup, "books.zip\x00padded/long-two.fb2")

		matcher := newBookLabelTestMatcher(t, ctx, "2", BookScopeAll, "")
		requireBookLabelFor(t, matcher, paddedTwo, "Ursula. Cycle #02. Shared", wantLabelHighlight{"02", 0})
		requireBookLabelFor(t, matcher, paddedThree, "Ursula. Long #002. Shared Two Long", wantLabelHighlight{"002", 0})

		titleMatcher := newBookLabelTestMatcher(t, ctx, "2", BookScopeTitle, "")
		requireBookLabelFor(t, titleMatcher, paddedTwo, "Ursula. Cycle #02. Shared")

		cycleMatcher := newBookLabelTestMatcher(t, ctx, "cycle", BookScopeAll, "")
		requireBookLabelFor(t, cycleMatcher, paddedTwo, "Ursula. Cycle #02. Shared", wantLabelHighlight{"Cycle", 0})
	})

	t.Run("untitled indexed member fallback is never matched", func(t *testing.T) {
		lookup := searchCatalog(t, dir, "writer")
		if len(lookup) != 2 {
			t.Fatalf("INPX search %q = %+v, want the two untitled books", "writer", lookup)
		}
		member := entryByKey(t, lookup, "books.zip\x00sub/secret-member.fb2")
		loose := entryByKey(t, lookup, "books.zip\x00nested/loose.fb2")
		const memberLabel = "Atlas Writer. secret-member.fb2"
		const looseLabel = "Other Writer. loose.fb2"

		atlas := newBookLabelTestMatcher(t, ctx, "atlas", BookScopeAll, "")
		requireBookLabelFor(t, atlas, member, memberLabel, wantLabelHighlight{"Atlas", 0})
		requireBookLabelFor(t, atlas, loose, looseLabel)

		for _, query := range []string{"secret", "member", "fb2", "loose"} {
			if results := searchCatalog(t, dir, query); len(results) != 0 {
				t.Errorf("fallback filename query %q returned %+v, want no indexed entries", query, results)
			}
			fallback := newBookLabelTestMatcher(t, ctx, query, BookScopeAll, "")
			requireBookLabelFor(t, fallback, member, memberLabel)
			requireBookLabelFor(t, fallback, loose, looseLabel)
		}

		title := newBookLabelTestMatcher(t, ctx, "atlas", BookScopeTitle, "")
		requireBookLabelFor(t, title, member, memberLabel)
		requireBookLabelFor(t, title, loose, looseLabel)
	})

	t.Run("multilingual direct hits preserve text", func(t *testing.T) {
		entry := bookLabelTestEntry("multi.fb2", "Ёлка и Ветер",
			[]string{"Лев Толстой", "Ёжик Колючий"}, "Хроника", "", 0)
		const label = "Лев Толстой, Ёжик Колючий. Хроника. Ёлка и Ветер"

		yo := newBookLabelTestMatcher(t, ctx, "елка", BookScopeAll, "")
		requireBookLabelFor(t, yo, entry, label, wantLabelHighlight{"Ёлка", 0})

		series := newBookLabelTestMatcher(t, ctx, "хроника", BookScopeAll, "")
		requireBookLabelFor(t, series, entry, label, wantLabelHighlight{"Хроника", 0})

		title := newBookLabelTestMatcher(t, ctx, "ветер", BookScopeAll, "")
		requireBookLabelFor(t, title, entry, label, wantLabelHighlight{"Ветер", 0})

		exactYo := newBookLabelTestMatcher(t, ctx, "ёлка", BookScopeAll, "")
		requireBookLabelFor(t, exactYo, entry, label, wantLabelHighlight{"Ёлка", 0})
	})

	t.Run("author group partial query maps rune offsets across case variants", func(t *testing.T) {
		const selected = "İskele Yazar"
		matcher := newBookLabelTestMatcher(t, ctx, "iskel", BookScopeAuthor, selected)

		firstAuthor := bookLabelTestEntry("author-1.fb2", "İskele Hikayesi",
			[]string{"İskele Yazar", "Другой Автор"}, "İskele Serisi", "1", 1)
		requireBookLabelFor(t, matcher, firstAuthor,
			"İskele Yazar, Другой Автор. İskele Serisi #1. İskele Hikayesi", wantLabelHighlight{"İskel", 0})

		lowerCase := bookLabelTestEntry("author-2.fb2", "Другая", []string{"iskele yazar"}, "", "", 0)
		requireBookLabelFor(t, matcher, lowerCase, "iskele yazar. Другая", wantLabelHighlight{"iskel", 0})

		secondAuthor := bookLabelTestEntry("author-3.fb2", "Другая",
			[]string{"Другой Автор", "İskele Yazar"}, "", "", 0)
		requireBookLabelFor(t, matcher, secondAuthor,
			"Другой Автор, İskele Yazar. Другая", wantLabelHighlight{"İskel", 0})

		repeated := bookLabelTestEntry("author-repeat.fb2", "Повтор",
			[]string{"İskele Yazar", "İskele Yazar"}, "", "", 0)
		requireBookLabelFor(t, matcher, repeated,
			"İskele Yazar, İskele Yazar. Повтор", wantLabelHighlight{"İskel", 0})

		other := bookLabelTestEntry("author-other.fb2", "İskele Hikayesi",
			[]string{"Другой Автор"}, "İskele Serisi", "1", 1)
		requireBookLabelFor(t, matcher, other,
			"Другой Автор. İskele Serisi #1. İskele Hikayesi")
	})

	t.Run("series group typo query maps only the series field", func(t *testing.T) {
		const selected = "Хроника Морей"
		matcher := newBookLabelTestMatcher(t, ctx, "хронка", BookScopeSeries, selected)

		upper := bookLabelTestEntry("series-1.fb2", "Хроника Книга",
			[]string{"Хроника Автор"}, "ХРОНИКА МОРЕЙ", "2", 1)
		requireBookLabelFor(t, matcher, upper,
			"Хроника Автор. ХРОНИКА МОРЕЙ #2. Хроника Книга", wantLabelHighlight{"ХРОНИКА", 0})

		mixed := bookLabelTestEntry("series-2.fb2", "Другая",
			[]string{"Другой"}, "Хроника Морей", "", 0)
		requireBookLabelFor(t, matcher, mixed,
			"Другой. Хроника Морей. Другая", wantLabelHighlight{"Хроника", 0})

		other := bookLabelTestEntry("series-other.fb2", "Хроника Книга",
			[]string{"Хроника Автор"}, "Другая Серия", "", 0)
		requireBookLabelFor(t, matcher, other,
			"Хроника Автор. Другая Серия. Хроника Книга")
	})

	t.Run("group identities are not merged across yo folding", func(t *testing.T) {
		const selected = "Ёж Писатель"
		matcher := newBookLabelTestMatcher(t, ctx, "писат", BookScopeAuthor, selected)

		matching := bookLabelTestEntry("yo.fb2", "Лес", []string{"Ёж Писатель"}, "", "", 0)
		requireBookLabelFor(t, matcher, matching, "Ёж Писатель. Лес", wantLabelHighlight{"Писат", 0})

		otherIdentity := bookLabelTestEntry("e-other.fb2", "Лес", []string{" Еж   Писатель "}, "", "", 0)
		requireBookLabelFor(t, matcher, otherIdentity, "Еж Писатель. Лес")

		both := bookLabelTestEntry("yo-both.fb2", "Лес",
			[]string{"Ёж Писатель", "Еж Писатель"}, "", "", 0)
		requireBookLabelFor(t, matcher, both,
			"Ёж Писатель, Еж Писатель. Лес", wantLabelHighlight{"Писат", 0})

		unmatched := newBookLabelTestMatcher(t, ctx, "кот", BookScopeAuthor, selected)
		requireBookLabelFor(t, unmatched, matching, "Ёж Писатель. Лес")
	})

	t.Run("cancellation yields no partial output and calls do not mutate entries", func(t *testing.T) {
		entries := []Entry{
			bookLabelTestEntry("batch-1.fb2", "Atlas", []string{"Иван"}, "Серия", "7", 2),
			bookLabelTestEntry("batch-2.fb2", "Atlas Two", nil, "", "", 0),
		}
		snapshot := snapshotBookLabelEntries(entries)

		matcher := newBookLabelTestMatcher(t, ctx, "atlas", BookScopeAll, "")
		labels, err := matcher.Labels(ctx, entries)
		if err != nil || len(labels) != len(entries) {
			t.Fatalf("Labels() = %d labels, %v, want %d and nil error", len(labels), err, len(entries))
		}
		requireBookLabel(t, labels[0], "Иван. Серия #07. Atlas", wantLabelHighlight{"Atlas", 0})
		requireBookLabel(t, labels[1], "Atlas Two", wantLabelHighlight{"Atlas", 0})
		if !reflect.DeepEqual(entries, snapshot) {
			t.Errorf("Labels() changed entries: got %+v, want %+v", entries, snapshot)
		}

		canceled, cancel := context.WithCancel(ctx)
		cancel()

		if got, err := NewBookLabelMatcher(canceled, "atlas", BookScopeAll, ""); got != nil || !errors.Is(err, context.Canceled) {
			t.Errorf("canceled NewBookLabelMatcher = %v, %v, want nil and context.Canceled", got, err)
		}
		if got, err := NewBookLabelMatcher(canceled, "atlas", BookScopeAuthor, "Ёж Писатель"); got != nil || !errors.Is(err, context.Canceled) {
			t.Errorf("canceled group NewBookLabelMatcher = %v, %v, want nil and context.Canceled", got, err)
		}
		if got, err := NewBookLabelMatcher(canceled, " \t", BookScopeAll, ""); got != nil || !errors.Is(err, context.Canceled) {
			t.Errorf("canceled blank NewBookLabelMatcher = %v, %v, want nil and context.Canceled", got, err)
		}

		label, err := matcher.Label(canceled, entries[0])
		if label.Text != "" || len(label.Matches) != 0 || !errors.Is(err, context.Canceled) {
			t.Errorf("canceled Label = %+v, %v, want zero label and context.Canceled", label, err)
		}
		gotLabels, err := matcher.Labels(canceled, entries)
		if gotLabels != nil || !errors.Is(err, context.Canceled) {
			t.Errorf("canceled Labels = %v, %v, want nil and context.Canceled", gotLabels, err)
		}
		if !reflect.DeepEqual(entries, snapshot) {
			t.Errorf("canceled calls changed entries: got %+v, want %+v", entries, snapshot)
		}
	})

	t.Run("in-flight cancellation returns no partial labels", func(t *testing.T) {
		batch := []Entry{
			{ID: EntryID{Source: "label-source", Key: "first.fb2"}},
			bookLabelTestEntry("second.fb2", "Atlas", nil, "", "", 0),
			bookLabelTestEntry("third.fb2", "Atlas Three", []string{"Writer"}, "Cycle", "2", 2),
			{ID: EntryID{Source: "label-source", Key: "fourth.fb2"}},
			bookLabelTestEntry("fifth.fb2", "Atlas Five", nil, "", "", 0),
		}
		snapshot := snapshotBookLabelEntries(batch)
		base, cancel := context.WithCancel(ctx)
		defer cancel()
		live := &searchPhaseCancelContext{
			Context: base, cancel: cancel, phase: "scanSearchTokensDetailed", remaining: 1,
		}

		matcher := newBookLabelTestMatcher(t, ctx, "atlas", BookScopeAll, "")
		gotLabels, err := matcher.Labels(live, batch)
		if !live.triggered {
			t.Fatal("test context was not canceled during Labels processing")
		}
		if gotLabels != nil || !errors.Is(err, context.Canceled) {
			t.Errorf("in-flight canceled Labels = %v, %v, want nil and context.Canceled", gotLabels, err)
		}
		if !reflect.DeepEqual(batch, snapshot) {
			t.Errorf("in-flight canceled Labels changed entries: got %+v, want %+v", batch, snapshot)
		}
	})

	t.Run("canceled single group label returns context error", func(t *testing.T) {
		const selected = "Atlas Writer"
		matcher := newBookLabelTestMatcher(t, ctx, "atlas", BookScopeAuthor, selected)
		entry := bookLabelTestEntry("other.fb2", "Atlas Story",
			[]string{"Other Author", "Second Writer"}, "Atlas Series", "1", 1)
		base, cancel := context.WithCancel(ctx)
		defer cancel()
		live := &cancelAfterChecksContext{Context: base, cancel: cancel, remaining: 3}

		label, err := matcher.Label(live, entry)
		if !live.canceled {
			t.Fatal("test context was not canceled during Label processing")
		}
		if label.Text != "" || len(label.Matches) != 0 || !errors.Is(err, context.Canceled) {
			t.Errorf("in-flight canceled group Label = %+v, %v, want zero label and context.Canceled", label, err)
		}
	})
}
