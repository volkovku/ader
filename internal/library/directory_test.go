package library

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ader/internal/book"
	"ader/internal/bookfile"
	"ader/internal/mobi/mobitest"
)

func TestMOBIDirectorySearch(t *testing.T) {
	root := t.TempDir()
	input := mobitest.Book{Title: "Original", Updated: "Choice", Authors: []string{"Ada", "Boris"}, Text: [][]byte{[]byte("body")}}
	input.Write(t, root, "book.MoBi")
	input.Updated = " "
	input.Length = 100
	path := input.Write(t, root, "truncated.mobi")
	metadata, err := bookfile.ReadMetadata(path)
	if err != nil || metadata.Title != "Original" || !reflect.DeepEqual(metadata.Authors, input.Authors) {
		t.Fatalf("metadata = %+v, %v", metadata, err)
	}
	if _, err := bookfile.Open(path); err == nil {
		t.Fatal("truncated text opened")
	}
	mobitest.Book{Text: input.Text}.Write(t, root, "untitled.mobi")
	writeLibraryFile(t, root, "broken.mobi", "invalid header")
	dir := newTestDirectory(t, root)
	assertSearchKeys(t, dir, "choice", "book.MoBi")
	assertSearchKeys(t, dir, "original", "truncated.mobi")
	assertSearchKeys(t, dir, "boris", "book.MoBi", "truncated.mobi")
	if count := dir.Status().BookCount; count != 3 {
		t.Fatalf("indexed %d books, want 3", count)
	}
}

type stubBookReader struct {
	readMetadata func(string) (book.Metadata, error)
	open         func(string) (*book.Book, error)
}

func (stub stubBookReader) ReadMetadata(path string) (book.Metadata, error) {
	return stub.readMetadata(path)
}

func (stub stubBookReader) Open(path string) (*book.Book, error) {
	return stub.open(path)
}

func TestTC07_FirstSearchIndexesSupportedBooksAndReturnsStableIDs(t *testing.T) {
	root := t.TempDir()
	writeLibraryFile(t, root, "nested/one.FB2", fb2Fixture("Catalog One", ""))
	writeLibraryArchive(t, root, "two.ZIP", map[string]string{
		"in/book.fb2": fb2Fixture("Catalog Two", ""),
	})
	writeEPUBFixture(t, root, "three.EpUb", "Catalog Three", "")
	writeLibraryFile(t, root, "unsupported.txt", fb2Fixture("Catalog Ignored", ""))
	writeLibraryFile(t, root, "broken.fb2", "invalid XML")
	dir := newTestDirectory(t, root)

	if got, want := dir.ID(), SourceID("directory:"+root); got != want {
		t.Errorf("ID() = %q, want %q", got, want)
	}
	sameRoot := newTestDirectory(t, root+string(filepath.Separator)+".")
	if sameRoot.ID() != dir.ID() {
		t.Errorf("equivalent root ID = %q, want %q", sameRoot.ID(), dir.ID())
	}
	if got := dir.Status(); got != (IndexStatus{}) {
		t.Fatalf("status after construction = %+v, want zero", got)
	}
	assertSearchKeys(t, dir, " \t\u2003 ")
	if got := dir.Status(); got != (IndexStatus{}) {
		t.Fatalf("status after blank search = %+v, want zero", got)
	}
	keys := []string{"nested/one.FB2", "three.EpUb", "two.ZIP"}
	assertSearchKeys(t, dir, " \tCatALog\u2003 ", keys...)
	if status := dir.Status(); !status.Indexed || status.BookCount != 3 {
		t.Fatalf("status = %+v, want three indexed books", status)
	}

	first := searchCatalog(t, dir, "Catalog One")[0]
	wantID := EntryID{Source: dir.ID(), Key: "nested/one.FB2"}
	if first.ID != wantID {
		t.Fatalf("first ID = %+v, want %+v", first.ID, wantID)
	}
	opened, err := dir.Open(context.Background(), first.ID)
	if err != nil || opened == nil || opened.Title != "Catalog One" || len(opened.Contents) == 0 {
		t.Fatalf("Open(%+v) = %+v, %v, want Catalog One with content", first.ID, opened, err)
	}
	if err := dir.Reindex(context.Background()); err != nil {
		t.Fatal(err)
	}
	assertSearchKeys(t, dir, "catalog", keys...)
	if got := searchCatalog(t, dir, "Catalog One")[0].ID; got != wantID {
		t.Errorf("ID after reindex = %+v, want %+v", got, wantID)
	}
}

func TestTC08_SeriesPaddingUsesGroupCountAndLongestInteger(t *testing.T) {
	root := t.TempDir()
	type seriesBook struct {
		key, name, number, want string
	}
	var books []seriesBook
	for i := 1; i <= 10; i++ {
		number := strconv.Itoa(i * 3)
		books = append(books, seriesBook{fmt.Sprintf("a%02d.fb2", i), "Azure Saga", number, "Azure Saga #" + fmt.Sprintf("%02d", i*3)})
		books = append(books, seriesBook{fmt.Sprintf("b%02d.fb2", i), "Obsidian Chronicles", number, "Obsidian Chronicles #" + fmt.Sprintf("%04d", i*3)})
	}
	books[0] = seriesBook{"a01.epub", "AZURE\u2003Saga", "3", "AZURE Saga #03"}
	books[1] = seriesBook{"b01.epub", "Obsidian Chronicles", "2.10", "Obsidian Chronicles #2.10"}
	books[2] = seriesBook{"a02.fb2", "Azure Saga", "+6", "Azure Saga #+6"}
	books[3] = seriesBook{"b02.fb2", "Obsidian Chronicles", "2000", "Obsidian Chronicles #2000"}
	books[18] = seriesBook{"a10.fb2", "Azure Saga", "", "Azure Saga"}

	for _, item := range books {
		if filepath.Ext(item.key) == ".epub" {
			metadata := fmt.Sprintf(`<meta property="belongs-to-collection" id="series">%s</meta>
				<meta property="group-position" refines="#series">%s</meta>`, item.name, item.number)
			writeEPUBFixture(t, root, item.key, "", metadata)
			continue
		}
		sequence := fmt.Sprintf(`<sequence name="%s" number="%s"/>`, item.name, item.number)
		writeLibraryFile(t, root, item.key, fb2Fixture("", sequence))
	}

	dir := newTestDirectory(t, root)
	for _, group := range []struct {
		name   string
		prefix byte
	}{{"Azure Saga", 'a'}, {"Obsidian Chronicles", 'b'}} {
		results := searchCatalog(t, dir, group.name)
		if len(results) != 10 {
			t.Fatalf("Search(%q) returned %d results, want 10", group.name, len(results))
		}
		byKey := make(map[string]Entry, len(results))
		for _, entry := range results {
			byKey[entry.ID.Key] = entry
		}
		for _, item := range books {
			if item.key[0] != group.prefix {
				continue
			}
			result, ok := byKey[item.key]
			if !ok {
				t.Errorf("Search(%q) is missing %q", group.name, item.key)
				continue
			}
			if got := result.SearchText(); got != item.want {
				t.Errorf("%s search text = %q, want %q", item.key, got, item.want)
			}
			var gotNumber string
			if result.Metadata.SeriesNumber != nil {
				gotNumber = result.Metadata.SeriesNumber.String()
			}
			if gotNumber != item.number {
				t.Errorf("%s source number = %q, want %q", item.key, gotNumber, item.number)
			}
		}
	}
}

func TestTC09_SearchRanksEntireSnapshotAndLimitsTies(t *testing.T) {
	const tieCount = SearchResultLimit + 20
	root := t.TempDir()
	// Search documents sort by search text, so the first optimal hit is the
	// first document, the weaker ties fill the result heap to its limit, and
	// the zzz-author optimal hit is the last document in document-ID order.
	writeLibraryFile(t, root, "early-optimal.fb2", fb2Fixture("Needle", ""))
	for i := 0; i < tieCount; i++ {
		writeLibraryFile(t, root, fmt.Sprintf("tie-%03d.fb2", i), fb2Fixture("Needle story", ""))
	}
	writeLibraryFile(t, root, "late-optimal.fb2", fb2Fixture("Needle", `<author><nickname>Zzz Author</nickname></author>`))
	dir := newTestDirectory(t, root)
	// The late optimal hit must displace the worst retained weaker tie, so
	// only the first SearchResultLimit-2 ties remain in document-ID order.
	keys := []string{"early-optimal.fb2", "late-optimal.fb2"}
	for i := 0; i < SearchResultLimit-2; i++ {
		keys = append(keys, fmt.Sprintf("tie-%03d.fb2", i))
	}
	if SearchResultLimit != 500 {
		t.Fatalf("SearchResultLimit = %d, want 500", SearchResultLimit)
	}
	if len(keys) != SearchResultLimit {
		t.Fatalf("expected keys = %d, want %d", len(keys), SearchResultLimit)
	}
	assertSearchKeys(t, dir, "needle", keys...)
	if status := dir.Status(); status.BookCount != tieCount+2 {
		t.Errorf("status count = %d, want %d", status.BookCount, tieCount+2)
	}
}

func TestTC10_SearchMatchesWholeWordsAcrossFields(t *testing.T) {
	root := t.TempDir()
	writeLibraryFile(t, root, "match.fb2", fb2Fixture("Янтарный ветер",
		`<sequence name="Дальний берег"/><author><nickname>Михаил Зорин</nickname></author>`))
	writeLibraryFile(t, root, "fewer.fb2", fb2Fixture("БОР. ЛУЧ", ""))
	writeLibraryFile(t, root, "more.fb2", fb2Fixture("А БО_Р. ЛУЧ", ""))
	writeLibraryFile(t, root, "first-forward.fb2", fb2Fixture("А Б_О_Р. Б_ОР. ЛУЧ", ""))
	dir := newTestDirectory(t, root)

	assertSearchKeys(t, dir, "\tЯНТРНЙ\u2003ДЛЬНЙ зОИн ")
	assertSearchKeys(t, dir, "луч бор", "fewer.fb2")
	assertSearchKeys(t, dir, "янтарный дальний зорин", "match.fb2")
	assertSearchKeys(t, dir, "хризантема")
}

func TestTC11_ReindexPublishesEmptyAndRefreshedSnapshots(t *testing.T) {
	root := t.TempDir()
	dir := newTestDirectory(t, root)
	ctx := context.Background()

	start := time.Now()
	if err := dir.Reindex(ctx); err != nil {
		t.Fatal(err)
	}
	empty := dir.Status()
	if !empty.Indexed || empty.BookCount != 0 || empty.IndexedAt.Location() != time.UTC ||
		empty.IndexedAt.Before(start) || empty.IndexedAt.After(time.Now()) {
		t.Fatalf("empty snapshot status = %+v, want a current UTC completion time and zero books", empty)
	}

	writeLibraryFile(t, root, "old.fb2", fb2Fixture("Catalog Old", ""))
	writeLibraryFile(t, root, "empty.fb2", fb2Fixture("", ""))
	assertSearchKeys(t, dir, "catalog")
	if got := dir.Status(); got != empty {
		t.Errorf("status before refresh = %+v, want %+v", got, empty)
	}
	if err := dir.Reindex(ctx); err != nil {
		t.Fatal(err)
	}
	assertSearchKeys(t, dir, "catalog", "old.fb2")
	if got := dir.Status(); got.BookCount != 2 || !got.IndexedAt.After(empty.IndexedAt) {
		t.Fatalf("after adding books status = %+v, want two books and a later timestamp", got)
	}

	if err := os.Remove(filepath.Join(root, "old.fb2")); err != nil {
		t.Fatal(err)
	}
	writeLibraryFile(t, root, "new.fb2", fb2Fixture("Catalog New", ""))
	assertSearchKeys(t, dir, "catalog", "old.fb2")
	beforeRefresh := dir.Status()
	if err := dir.Reindex(ctx); err != nil {
		t.Fatal(err)
	}
	assertSearchKeys(t, dir, "catalog", "new.fb2")
	if got := dir.Status(); !got.Indexed || got.BookCount != 2 || !got.IndexedAt.After(beforeRefresh.IndexedAt) {
		t.Errorf("refreshed status = %+v, want two books and a later timestamp", got)
	}
}

func TestTC12_CanceledRefreshPreservesUsableOldSnapshot(t *testing.T) {
	root := t.TempDir()
	path := writeLibraryFile(t, root, "book.fb2", "")
	dir := newTestDirectory(t, root)
	started := make(chan struct{})
	unblock, release := scanBarrier(t)
	var calls atomic.Int32
	dir.reader = stubBookReader{
		readMetadata: func(string) (book.Metadata, error) {
			if calls.Add(1) == 1 {
				return book.Metadata{Title: "Old catalog"}, nil
			}
			close(started)
			<-unblock
			return book.Metadata{Title: "New catalog"}, nil
		},
		open: func(gotPath string) (*book.Book, error) {
			if gotPath != path {
				return nil, fmt.Errorf("Open called for %q, want %q", gotPath, path)
			}
			return &book.Book{Title: "Old catalog"}, nil
		},
	}
	assertSearchKeys(t, dir, "catalog", "book.fb2")
	before := dir.Status()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	refresh := startLibraryCall(func() error { return dir.Reindex(ctx) })
	awaitLibraryCall(t, started)

	oldStatus := startLibraryCall(dir.Status)
	if got := awaitLibraryCall(t, oldStatus); got != before {
		t.Errorf("status during refresh = %+v, want %+v", got, before)
	}
	during := startSearch(dir, context.Background(), "catalog")
	got := awaitLibraryCall(t, during)
	if got.err != nil || len(got.entries) != 1 || got.entries[0].Metadata.Title != "Old catalog" {
		t.Fatalf("Search during refresh = %+v, %v, want old entry", got.entries, got.err)
	}
	id := got.entries[0].ID
	open := startLibraryCall(func() error {
		opened, err := dir.Open(context.Background(), id)
		if err == nil && (opened == nil || opened.Title != "Old catalog") {
			return fmt.Errorf("unexpected opened book: %+v", opened)
		}
		return err
	})
	if err := awaitLibraryCall(t, open); err != nil {
		t.Fatalf("Open during refresh: %v", err)
	}

	cancel()
	release()
	if err := awaitLibraryCall(t, refresh); !errors.Is(err, context.Canceled) {
		t.Errorf("Reindex error = %v, want context.Canceled", err)
	}
	assertSearchKeys(t, dir, "old catalog", "book.fb2")
	assertSearchKeys(t, dir, "new catalog")
	if got := dir.Status(); got != before {
		t.Errorf("status after canceled refresh = %+v, want %+v", got, before)
	}
}

func TestTC13_FirstSearchesShareScanAndCancelIndependently(t *testing.T) {
	root := t.TempDir()
	writeLibraryFile(t, root, "book.fb2", "")
	dir := newTestDirectory(t, root)
	started := make(chan struct{})
	unblock, release := scanBarrier(t)
	var calls atomic.Int32
	dir.reader = stubBookReader{readMetadata: func(string) (book.Metadata, error) {
		if calls.Add(1) == 1 {
			close(started)
		}
		<-unblock
		return book.Metadata{Title: "Catalog book"}, nil
	}}
	first := startSearch(dir, context.Background(), "catalog")
	awaitLibraryCall(t, started)

	status := startLibraryCall(dir.Status)
	if got := awaitLibraryCall(t, status); got != (IndexStatus{}) {
		t.Errorf("status before first scan finished = %+v, want zero", got)
	}
	secondContext, secondWaiting := observeSearchWait(context.Background())
	second := startSearch(dir, secondContext, "catalog")
	awaitLibraryCall(t, secondWaiting)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	waitingContext, waiterWaiting := observeSearchWait(ctx)
	waiting := startSearch(dir, waitingContext, "catalog")
	awaitLibraryCall(t, waiterWaiting)
	cancel()
	if got := awaitLibraryCall(t, waiting); got.entries != nil || !errors.Is(got.err, context.Canceled) {
		t.Errorf("canceled Search = %+v, %v, want nil and context.Canceled", got.entries, got.err)
	}

	release()
	for _, search := range []<-chan searchOutcome{first, second} {
		got := awaitLibraryCall(t, search)
		if got.err != nil || len(got.entries) != 1 || got.entries[0].ID.Key != "book.fb2" {
			t.Errorf("successful Search = %+v, %v, want book.fb2", got.entries, got.err)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("metadata reads = %d, want 1", got)
	}
}

func TestTC14_FailedScansLeaveStatusIntactAndCanRetry(t *testing.T) {
	root := filepath.Join(t.TempDir(), "missing")
	dir := newTestDirectory(t, root)
	ctx := context.Background()

	assertSearchKeys(t, dir, "\u2002\t")
	if results, err := dir.Search(ctx, "catalog"); results != nil || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Search with missing root = %+v, %v, want nil and os.ErrNotExist", results, err)
	}
	if got := dir.Status(); got != (IndexStatus{}) {
		t.Fatalf("status after failed initial search = %+v, want zero", got)
	}
	writeLibraryFile(t, root, "a.fb2", fb2Fixture("Catalog Book", ""))
	writeLibraryFile(t, root, "z/nested.fb2", fb2Fixture("Other Book", ""))
	assertSearchKeys(t, dir, "catalog", "a.fb2")
	before := dir.Status()

	// The root listing already includes z when metadata for a is read.
	dir.reader = stubBookReader{readMetadata: func(string) (book.Metadata, error) {
		if err := os.RemoveAll(filepath.Join(root, "z")); err != nil {
			t.Error(err)
		}
		return book.Metadata{Title: "Different Book"}, nil
	}}
	if err := dir.Reindex(ctx); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Reindex after a traversal error = %v, want os.ErrNotExist", err)
	}
	if got := dir.Status(); got != before {
		t.Errorf("status after failed refresh = %+v, want %+v", got, before)
	}
	assertSearchKeys(t, dir, "catalog", "a.fb2")
	assertSearchKeys(t, dir, "different")

	if _, err := NewDirectory(""); !errors.Is(err, ErrInvalidDirectory) {
		t.Errorf("NewDirectory(\"\") error = %v, want ErrInvalidDirectory", err)
	}
	file := writeLibraryFile(t, root, "root.txt", "")
	fileDir := newTestDirectory(t, file)
	if err := fileDir.Reindex(ctx); !errors.Is(err, ErrInvalidDirectory) {
		t.Errorf("Reindex with a file root = %v, want ErrInvalidDirectory", err)
	}
}

func TestTC15_OpenChecksContextAndSnapshotMembership(t *testing.T) {
	root := filepath.Join(t.TempDir(), "missing")
	dir := newTestDirectory(t, root)
	ctx := context.Background()
	known := EntryID{Source: dir.ID(), Key: "book.fb2"}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	expired, expire := context.WithDeadline(ctx, time.Now().Add(-time.Hour))
	defer expire()
	assertOpenError(t, dir, canceled, EntryID{}, context.Canceled)
	assertOpenError(t, dir, expired, known, context.DeadlineExceeded)
	if entries, err := dir.Search(expired, "\t"); entries != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Search with expired context = %+v, %v, want nil and context.DeadlineExceeded", entries, err)
	}
	if err := dir.Reindex(canceled); !errors.Is(err, context.Canceled) {
		t.Errorf("Reindex with canceled context = %v, want context.Canceled", err)
	}
	assertOpenError(t, dir, ctx, EntryID{Source: dir.ID()}, ErrEntryNotFound)
	assertOpenError(t, dir, ctx, EntryID{Source: "other", Key: known.Key}, ErrEntryNotFound)
	if got := dir.Status(); got != (IndexStatus{}) {
		t.Errorf("status after rejected operations = %+v, want zero", got)
	}

	path := writeLibraryFile(t, root, known.Key, fb2Fixture("Catalog Book", ""))
	unknownKey := writeLibraryFile(t, root, "available.txt", fb2Fixture("Ignored Book", ""))
	opened, err := dir.Open(ctx, known)
	if err != nil || opened == nil || opened.Title != "Catalog Book" || dir.Status().BookCount != 1 {
		t.Fatalf("lazy Open = %+v, %v, status %+v, want Catalog Book and one indexed book", opened, err, dir.Status())
	}
	assertOpenError(t, dir, ctx, EntryID{Source: dir.ID(), Key: filepath.Base(unknownKey)}, ErrEntryNotFound)
	assertOpenError(t, dir, ctx, EntryID{Source: dir.ID(), Key: "../" + known.Key}, ErrEntryNotFound)

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	assertOpenError(t, dir, ctx, known, os.ErrNotExist)
	if err := dir.Reindex(ctx); err != nil {
		t.Fatal(err)
	}
	assertOpenError(t, dir, ctx, known, ErrEntryNotFound)

	t.Run("context canceled during book read", func(t *testing.T) {
		writeLibraryFile(t, root, known.Key, fb2Fixture("Catalog Book", ""))
		if err := dir.Reindex(ctx); err != nil {
			t.Fatal(err)
		}
		started := make(chan struct{})
		unblock, release := scanBarrier(t)
		dir.reader = stubBookReader{open: func(string) (*book.Book, error) {
			close(started)
			<-unblock
			return &book.Book{Title: "Catalog Book"}, nil
		}}
		openContext, cancelOpen := context.WithCancel(ctx)
		defer cancelOpen()
		type openOutcome struct {
			book *book.Book
			err  error
		}
		result := startLibraryCall(func() openOutcome {
			opened, err := dir.Open(openContext, known)
			return openOutcome{opened, err}
		})
		awaitLibraryCall(t, started)
		cancelOpen()
		release()
		if got := awaitLibraryCall(t, result); got.book != nil || !errors.Is(got.err, context.Canceled) {
			t.Errorf("canceled Open = %+v, %v, want nil and context.Canceled", got.book, got.err)
		}
	})
}

func TestTC16_SearchResultsOwnTheirAuthorSlices(t *testing.T) {
	root := t.TempDir()
	writeLibraryFile(t, root, "book.fb2", fb2Fixture("A Title", `<author><nickname>Pen Name</nickname></author>`))
	dir := newTestDirectory(t, root)

	first := searchCatalog(t, dir, "pen name")
	if len(first) != 1 || len(first[0].Metadata.Authors) != 1 {
		t.Fatalf("first search = %+v, want one book with one author", first)
	}
	first[0].Metadata.Authors[0] = "Changed name"

	second := searchCatalog(t, dir, "pen name")
	if len(second) != 1 || !reflect.DeepEqual(second[0].Metadata.Authors, []string{"Pen Name"}) {
		t.Fatalf("second search = %+v, want Pen Name", second)
	}
	if got, want := second[0].SearchText(), "Pen Name. A Title"; got != want {
		t.Errorf("search text = %q, want %q", got, want)
	}
	assertSearchKeys(t, dir, "changed name")
}

func TestTC17_ScanSkipsInteriorSymlinksButFollowsRootSymlink(t *testing.T) {
	root := t.TempDir()
	target := writeLibraryFile(t, root, "nested/book.fb2", fb2Fixture("Catalog Book", ""))
	outside := writeLibraryFile(t, t.TempDir(), "outside.fb2", fb2Fixture("Catalog Outside", ""))
	links := map[string]string{
		filepath.Join(root, "linked-book.fb2"):     target,
		filepath.Join(root, "linked-directory"):    filepath.Dir(target),
		filepath.Join(root, "linked-outside.fb2"):  outside,
		filepath.Join(t.TempDir(), "library-root"): root,
	}
	var linkedRoot string
	for link, target := range links {
		if err := os.Symlink(target, link); err != nil {
			t.Fatalf("symlink %s: %v", link, err)
		}
		if target == root {
			linkedRoot = link
		}
	}

	for _, path := range []string{root, linkedRoot} {
		t.Run(filepath.Base(path), func(t *testing.T) {
			dir := newTestDirectory(t, path)
			assertSearchKeys(t, dir, "catalog", "nested/book.fb2")
			if got := dir.Status().BookCount; got != 1 {
				t.Errorf("indexed count = %d, want 1", got)
			}
		})
	}
}

func assertOpenError(t *testing.T, dir *Directory, ctx context.Context, id EntryID, want error) {
	t.Helper()
	if got, err := dir.Open(ctx, id); got != nil || !errors.Is(err, want) {
		t.Errorf("Open(%+v) = %+v, %v, want nil and %v", id, got, err, want)
	}
}

func newTestDirectory(t *testing.T, root string) *Directory {
	t.Helper()
	dir, err := NewDirectory(root)
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func searchCatalog(t *testing.T, dir *Directory, query string) []Entry {
	t.Helper()
	results, err := dir.Search(context.Background(), query)
	if err != nil {
		t.Fatalf("Search(%q): %v", query, err)
	}
	return results
}

func assertSearchKeys(t *testing.T, dir *Directory, query string, want ...string) {
	t.Helper()
	results := searchCatalog(t, dir, query)
	var got []string
	for _, entry := range results {
		got = append(got, entry.ID.Key)
		if entry.ID.Source != dir.ID() {
			t.Errorf("source for %q = %q, want %q", entry.ID.Key, entry.ID.Source, dir.ID())
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Search(%q) keys = %v, want %v", query, got, want)
	}
}

type searchOutcome struct {
	entries []Entry
	err     error
}

func startSearch(dir *Directory, ctx context.Context, query string) <-chan searchOutcome {
	return startLibraryCall(func() searchOutcome {
		entries, err := dir.Search(ctx, query)
		return searchOutcome{entries, err}
	})
}

func startLibraryCall[T any](call func() T) <-chan T {
	result := make(chan T, 1)
	go func() { result <- call() }()
	return result
}

func awaitLibraryCall[T any](t *testing.T, result <-chan T) T {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case value := <-result:
		return value
	case <-timer.C:
		t.Fatal("timed out waiting for library operation")
		var zero T
		return zero
	}
}

func scanBarrier(t *testing.T) (<-chan struct{}, func()) {
	t.Helper()
	unblock := make(chan struct{})
	release := sync.OnceFunc(func() { close(unblock) })
	t.Cleanup(release)
	return unblock, release
}

// scanWaitContext signals when Search gets Done to wait for the active scan.
type scanWaitContext struct {
	context.Context
	waiting func()
}

func (ctx scanWaitContext) Done() <-chan struct{} {
	ctx.waiting()
	return ctx.Context.Done()
}

func observeSearchWait(ctx context.Context) (context.Context, <-chan struct{}) {
	waiting := make(chan struct{})
	return scanWaitContext{ctx, sync.OnceFunc(func() { close(waiting) })}, waiting
}

func writeLibraryFile(t *testing.T, root, key, contents string) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(key))
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func fb2Fixture(title, metadata string) string {
	return fmt.Sprintf(`<FictionBook><description><title-info><book-title>%s</book-title>%s
		</title-info></description><body><section><p>Book content</p></section></body></FictionBook>`, title, metadata)
}

func writeEPUBFixture(t *testing.T, root, key, title, metadata string) {
	t.Helper()
	writeLibraryArchive(t, root, key, map[string]string{
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="book.opf"
			media-type="application/oebps-package+xml"/></rootfiles></container>`,
		"book.opf": fmt.Sprintf(`<package><metadata><title>%s</title>%s</metadata></package>`, title, metadata),
	})
}

func writeLibraryArchive(t *testing.T, root, key string, members map[string]string) {
	t.Helper()
	path := filepath.Join(root, key)
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	archive := zip.NewWriter(file)
	for name, contents := range members {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(contents)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
}
