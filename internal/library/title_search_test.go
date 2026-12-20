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

func TestTC01_TitleSearchUsesOnlyMetadataTitles(t *testing.T) {
	dir, _ := newNameTestDirectory(t, map[string]book.Metadata{
		"z.fb2":          {Title: "Atlas Wind"},
		"b.fb2":          {Title: "The Atlas\u2003Wind"},
		"c.fb2":          {Title: "Wind Atlas"},
		"d.fb2":          {Title: "A_tlas W_ind"},
		"a.fb2":          {Title: "Atlsa Wind"},
		"author.fb2":     {Title: "Novel", Authors: []string{"Atlas Wind"}},
		"series.fb2":     {Title: "Novel", Series: "Atlas Wind"},
		"Atlas Wind.fb2": {},
	})
	assertTitleSearchKeys(t, dir, "\tATLAS  WIND ", "z.fb2", "b.fb2", "c.fb2", "a.fb2", "d.fb2")
	assertTitleSearchKeys(t, dir, "atlsa wind", "a.fb2", "z.fb2", "b.fb2", "c.fb2")
	general := searchCatalog(t, dir, "atlas wind")
	for _, key := range []string{"author.fb2", "series.fb2"} {
		if !slices.ContainsFunc(general, func(entry Entry) bool { return entry.ID.Key == key }) {
			t.Errorf("general search omitted %q: %+v", key, general)
		}
	}
	metadata := make(map[string]book.Metadata)
	var want []string
	for i := 0; i < SearchResultLimit+1; i++ {
		key := fmt.Sprintf("tie-%02d.fb2", i)
		metadata[key] = book.Metadata{Title: "Catalog"}
		if i < SearchResultLimit {
			want = append(want, key)
		}
	}
	dir, _ = newNameTestDirectory(t, metadata)
	assertTitleSearchKeys(t, dir, "catalog", want...)
}

func TestTC02_TitleSearchReusesAndRefreshesSnapshot(t *testing.T) {
	metadata := map[string]book.Metadata{
		"old.fb2": {Title: "Old catalog", Authors: []string{"Lem"}},
	}
	dir, reads := newNameTestDirectory(t, metadata)
	ctx := context.Background()
	assertTitleSearchKeys(t, dir, "\u2003\t")
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for _, query := range []string{"old catalog", " "} {
		if got, err := dir.SearchTitles(canceled, query); got != nil || !errors.Is(err, context.Canceled) {
			t.Errorf("canceled title query %q = %v, %v, want nil and context.Canceled", query, got, err)
		}
	}
	if len(reads) != 0 || dir.Status() != (IndexStatus{}) {
		t.Fatalf("blank and canceled searches read metadata %v or published status %+v", reads, dir.Status())
	}

	results := assertTitleSearchKeys(t, dir, "old catalog", "old.fb2")
	results[0].Metadata.Authors[0] = "changed by caller"
	metadata["old.fb2"] = book.Metadata{Title: "New catalog", Authors: []string{"Le Guin"}}
	if got := assertTitleSearchKeys(t, dir, "old catalog", "old.fb2")[0].Metadata.Authors[0]; got != "Lem" {
		t.Errorf("indexed author = %q, want Lem", got)
	}
	assertTitleSearchKeys(t, dir, "new catalog")
	if got := reads["old.fb2"]; got != 1 {
		t.Errorf("metadata reads before refresh = %d, want 1", got)
	}
	oldReader := dir.reader
	refresh, cancelRefresh := context.WithCancel(ctx)
	defer cancelRefresh()
	dir.reader = stubBookReader{readMetadata: func(path string) (book.Metadata, error) {
		cancelRefresh()
		return oldReader.ReadMetadata(path)
	}}
	before := dir.Status()
	if err := dir.Reindex(refresh); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled refresh = %v, want context.Canceled", err)
	}
	assertTitleSearchKeys(t, dir, "old catalog", "old.fb2")
	assertTitleSearchKeys(t, dir, "new catalog")

	// Force a traversal error after metadata has changed but before publish.
	writeLibraryFile(t, dir.root, "z/nested.fb2", "")
	dir.reader = stubBookReader{readMetadata: func(path string) (book.Metadata, error) {
		if err := os.Remove(filepath.Join(dir.root, "z", "nested.fb2")); err != nil {
			t.Error(err)
		}
		if err := os.Remove(filepath.Join(dir.root, "z")); err != nil {
			t.Error(err)
		}
		return oldReader.ReadMetadata(path)
	}}
	if err := dir.Reindex(ctx); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed refresh = %v, want os.ErrNotExist", err)
	}
	if got := dir.Status(); got != before {
		t.Errorf("status after rejected refreshes = %+v, want %+v", got, before)
	}
	assertTitleSearchKeys(t, dir, "old catalog", "old.fb2")
	assertTitleSearchKeys(t, dir, "new catalog")

	dir.reader = oldReader
	if err := dir.Reindex(ctx); err != nil {
		t.Fatal(err)
	}
	assertTitleSearchKeys(t, dir, "old catalog")
	assertTitleSearchKeys(t, dir, "new catalog", "old.fb2")
	assertSearchKeys(t, dir, "le guin", "old.fb2")
	assertNameSearch(t, dir.SearchAuthors, "le guin", "Le Guin")
}

func TestTC03_OpenWithLocationUsesSnapshotAndReturnsAbsolutePath(t *testing.T) {
	root := t.TempDir()
	path := writeLibraryFile(t, root, "nested/book.fb2", fb2Fixture("Atlas", ""))
	dir := newTestDirectory(t, root)
	ctx := context.Background()
	id := EntryID{Source: dir.ID(), Key: "nested/book.fb2"}
	opened, gotLocation, err := dir.OpenWithLocation(ctx, id)
	if err != nil || gotLocation != (book.Location{Path: path}) || opened == nil || opened.Title != "Atlas" {
		t.Fatalf("OpenWithLocation = %+v, %+v, %v, want decoded Atlas at %q", opened, gotLocation, err, path)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for _, tc := range []struct {
		ctx  context.Context
		id   EntryID
		want error
	}{
		{ctx, EntryID{Source: "other", Key: id.Key}, ErrEntryNotFound},
		{ctx, EntryID{Source: dir.ID(), Key: "missing.fb2"}, ErrEntryNotFound},
		{canceled, id, context.Canceled},
	} {
		opened, location, err := dir.OpenWithLocation(tc.ctx, tc.id)
		_, openErr := dir.Open(tc.ctx, tc.id)
		if opened != nil || location != (book.Location{}) || !errors.Is(err, tc.want) ||
			!errors.Is(openErr, tc.want) || err.Error() != openErr.Error() {
			t.Errorf("OpenWithLocation(%+v) = %+v, %+v, %v, want nil, empty location and same error as Open (%v)", tc.id, opened, location, err, openErr)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if opened, gotLocation, err := dir.OpenWithLocation(ctx, id); opened != nil || gotLocation != (book.Location{}) || !errors.Is(err, os.ErrNotExist) {
		t.Errorf("OpenWithLocation for removed file = %+v, %+v, %v, want nil, empty location and os.ErrNotExist", opened, gotLocation, err)
	}
}

func assertTitleSearchKeys(t *testing.T, dir *Directory, query string, want ...string) []Entry {
	t.Helper()
	got, err := dir.SearchTitles(context.Background(), query)
	if err != nil {
		t.Fatalf("title search for %q: %v", query, err)
	}
	keys := make([]string, len(got))
	for i, entry := range got {
		keys[i] = entry.ID.Key
	}
	if !slices.Equal(keys, want) {
		t.Fatalf("title search for %q = %v, want %v", query, keys, want)
	}
	return got
}
