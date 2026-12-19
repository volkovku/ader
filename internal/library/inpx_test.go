package library

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"ader/internal/book"
	"ader/internal/bookfile"
)

type zipTestEntry struct {
	name   string
	data   []byte
	stored bool
}

func writeZipMembers(t *testing.T, path string, entries ...zipTestEntry) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	for _, entry := range entries {
		method := uint16(zip.Deflate)
		if entry.stored {
			method = zip.Store
		}
		writer, err := archive.CreateHeader(&zip.FileHeader{Name: entry.name, Method: method})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write(entry.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func corruptStoredMember(t *testing.T, path string, payload []byte) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	offset := bytes.Index(raw, payload)
	if offset < 0 {
		t.Fatalf("stored payload not found in %q", path)
	}
	raw[offset] ^= 0xff
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func inpxRow(fields ...string) string {
	return strings.Join(fields, "\x04")
}

func tableText(lines ...string) []byte {
	return []byte(strings.Join(lines, "\n"))
}

func defaultSchemaRow(author, title, series, serno, file, libid, del, ext string) string {
	return inpxRow(author, "", title, series, serno, file, "", libid, del, ext, "", "", "", "")
}

func fb2Book(title, text string) string {
	return fmt.Sprintf(`<FictionBook><description><title-info><book-title>%s</book-title></title-info></description><body><section><p>%s</p></section></body></FictionBook>`, title, text)
}

func epubArchiveBytes(t *testing.T, title, author, text string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	add := func(name, contents string, stored bool) {
		t.Helper()
		method := uint16(zip.Deflate)
		if stored {
			method = zip.Store
		}
		writer, err := archive.CreateHeader(&zip.FileHeader{Name: name, Method: method})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write([]byte(contents)); err != nil {
			t.Fatal(err)
		}
	}
	add("mimetype", "application/epub+zip", true)
	add("META-INF/container.xml", `<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
		<rootfiles><rootfile full-path="OPS/book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`, false)
	add("OPS/book.opf", fmt.Sprintf(`<package><metadata><title>%s</title><creator>%s</creator></metadata>
		<manifest><item id="text" href="read.xhtml" media-type="application/xhtml+xml"/></manifest>
		<spine><itemref idref="text"/></spine></package>`, title, author), false)
	add("OPS/read.xhtml", fmt.Sprintf(`<html><body><p>%s</p></body></html>`, text), false)
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func writeOpenableEPUBFixture(t *testing.T, root, key, title, author, text string) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(key))
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, epubArchiveBytes(t, title, author, text), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func entryByKey(t *testing.T, entries []Entry, key string) Entry {
	t.Helper()
	for _, entry := range entries {
		if entry.ID.Key == key {
			return entry
		}
	}
	t.Fatalf("entry %q not found in %+v", key, entries)
	return Entry{}
}

func entryByTitle(t *testing.T, dir *Directory, query, title string) Entry {
	t.Helper()
	var matches []Entry
	for _, entry := range searchCatalog(t, dir, query) {
		if entry.Metadata.Title == title {
			matches = append(matches, entry)
		}
	}
	if len(matches) != 1 {
		t.Fatalf("search %q entries with title %q = %+v, want exactly one", query, title, matches)
	}
	return matches[0]
}

func bookText(b *book.Book) string {
	var parts []string
	var walk func([]book.Block)
	walk = func(blocks []book.Block) {
		for _, block := range blocks {
			for _, inline := range block.Inlines {
				if inline.Kind == book.Text {
					parts = append(parts, inline.Text)
				}
			}
			walk(block.Children)
		}
	}
	walk(b.Contents)
	return strings.Join(parts, " ")
}

func listTree(t *testing.T, root string) []string {
	t.Helper()
	var paths []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		paths = append(paths, filepath.ToSlash(relative))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(paths)
	return paths
}

func TestTC01_INPXSelectionIgnoresFilesystemBooks(t *testing.T) {
	root := t.TempDir()
	writeLibraryFile(t, root, "ordinary.fb2", fb2Fixture("Filesystem Ordinary", ""))
	writeZipMembers(t, filepath.Join(root, "CATALOG.INPX"),
		zipTestEntry{name: "vol1.inp", data: tableText(
			defaultSchemaRow("Author One", "Missing Volume One", "Series", "1", "absent/one", "10", "0", "fb2"),
			defaultSchemaRow("Author Two", "Missing Volume Two", "", "", "absent/two", "11", "0", "fb2"),
		)},
		zipTestEntry{name: "vol2.inp", data: tableText(
			defaultSchemaRow("Author Three", "Missing Volume Three", "", "", "absent/three", "12", "0", "fb2"),
		)},
	)
	dir := newTestDirectory(t, root)
	ctx := context.Background()

	if got := dir.Status(); got != (IndexStatus{}) {
		t.Fatalf("status after construction = %+v, want zero", got)
	}
	results, err := dir.Search(ctx, " \t\u2003 ")
	if err != nil || len(results) != 0 {
		t.Fatalf("blank search = %+v, %v, want zero results and nil error", results, err)
	}
	if got := dir.Status(); got != (IndexStatus{}) {
		t.Fatalf("status after blank search = %+v, want zero", got)
	}

	results = searchCatalog(t, dir, "missing")
	wantKeys := []string{"vol1.zip\x00absent/one.fb2", "vol1.zip\x00absent/two.fb2", "vol2.zip\x00absent/three.fb2"}
	gotKeys := make([]string, 0, len(results))
	for _, entry := range results {
		if entry.ID.Source != dir.ID() {
			t.Errorf("source for %q = %q, want %q", entry.ID.Key, entry.ID.Source, dir.ID())
		}
		gotKeys = append(gotKeys, entry.ID.Key)
	}
	slices.Sort(gotKeys)
	if !reflect.DeepEqual(gotKeys, wantKeys) {
		t.Fatalf("INPX keys = %v, want %v", gotKeys, wantKeys)
	}
	if got := entryByKey(t, results, wantKeys[0]).Filename(); got != "one.fb2" {
		t.Errorf("Filename() = %q, want one.fb2", got)
	}
	if results := searchCatalog(t, dir, "Filesystem Ordinary"); len(results) != 0 {
		t.Fatalf("filesystem book was indexed alongside INPX catalog: %+v", results)
	}
	status := dir.Status()
	if !status.Indexed || !status.INPX || status.BookCount != 3 || status.SkippedINPXFiles != 0 || status.SkippedINPXRows != 0 {
		t.Fatalf("INPX status = %+v, want indexed INPX snapshot with three books and no warnings", status)
	}
}

func TestTC02_INPXRequiresDirectRegularCatalogFiles(t *testing.T) {
	root := t.TempDir()
	writeLibraryFile(t, root, "nested/book.fb2", fb2Fixture("Ordinary Nested", ""))
	writeZipMembers(t, filepath.Join(root, "nested", "nested.inpx"),
		zipTestEntry{name: "nested.inp", data: tableText(
			defaultSchemaRow("Nested", "Nested Catalog Should Not Appear", "", "", "book", "1", "0", "fb2"),
		)},
	)
	target := filepath.Join(t.TempDir(), "target.inpx")
	writeZipMembers(t, target,
		zipTestEntry{name: "target.inp", data: tableText(
			defaultSchemaRow("Linked", "Symlink Catalog Should Not Appear", "", "", "book", "1", "0", "fb2"),
		)},
	)
	if err := os.Symlink(target, filepath.Join(root, "linked.inpx")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, ".inpx"), 0700); err != nil {
		t.Fatal(err)
	}

	dir := newTestDirectory(t, root)
	if results := searchCatalog(t, dir, "catalog"); len(results) != 0 {
		t.Fatalf("nested or symlinked INPX was selected: %+v", results)
	}
	entries := searchCatalog(t, dir, "ordinary")
	if len(entries) != 1 || entries[0].ID.Key != "nested/book.fb2" {
		t.Fatalf("ordinary search = %+v, want only nested/book.fb2", entries)
	}
	if got := entries[0].Filename(); got != "book.fb2" {
		t.Errorf("Filename() = %q, want book.fb2", got)
	}
	status := dir.Status()
	if !status.Indexed || status.INPX || status.BookCount != 1 || status.SkippedINPXFiles != 0 || status.SkippedINPXRows != 0 {
		t.Fatalf("filesystem fallback status = %+v, want non-INPX snapshot with one book", status)
	}
}

func TestTC03_INPXDefaultSchemaMultipleTablesAndOpen(t *testing.T) {
	root := t.TempDir()
	firstRow := inpxRow(
		" Толстой , Лев , Николаевич : : Лем , Станислав ",
		"FantasyGenreMarker",
		"  Кириллический роман  ",
		"  Хроника ",
		" 7 ",
		"cyr/book",
		"1234",
		"ABC-55",
		"0",
		"fb2",
		"2020-01-01",
		"ru",
		"1",
		"KeywordMarker",
	)
	extraRow := defaultSchemaRow("Автор Дополнительный", "Дополнительный роман", "", "", "cyr/extra", "57", "0", "fb2")
	firstTable := append([]byte{0xEF, 0xBB, 0xBF}, []byte(firstRow+"\r\n"+extraRow)...)

	secondRow := defaultSchemaRow("Автор Без Названия", "   ", "   ", "0", "blank", "2", "", "fb2")
	secondTable := append([]byte{0xEF, 0xBB, 0xBF}, []byte(secondRow)...)
	writeZipMembers(t, filepath.Join(root, "catalog.inpx"),
		zipTestEntry{name: "books/vol.INP", data: firstTable},
		zipTestEntry{name: "Extra.INP", data: tableText(defaultSchemaRow("ExtraAuthor7Q9", "ExtraTitle3W8", "", "", "online", "9", "0", "fb2"))},
		zipTestEntry{name: "z-more.inp", data: secondTable},
	)
	writeZipMembers(t, filepath.Join(root, "books", "vol.zip"),
		zipTestEntry{name: "cyr/book.fb2", data: []byte(fb2Book("Книга из тома", "Текст книги"))},
	)

	dir := newTestDirectory(t, root)
	ctx := context.Background()
	entries := searchCatalog(t, dir, "кириллический")
	if len(entries) != 1 {
		t.Fatalf("title search = %+v, want one Cyrillic record", entries)
	}
	entry := entries[0]
	if want := "books/vol.zip\x00cyr/book.fb2"; entry.ID.Key != want {
		t.Fatalf("entry key = %q, want %q", entry.ID.Key, want)
	}
	if want := []string{"Толстой Лев Николаевич", "Лем Станислав"}; !reflect.DeepEqual(entry.Metadata.Authors, want) {
		t.Errorf("authors = %v, want %v", entry.Metadata.Authors, want)
	}
	if entry.Metadata.Title != "Кириллический роман" || entry.Metadata.Series != "Хроника" ||
		entry.Metadata.SeriesNumber == nil || entry.Metadata.SeriesNumber.String() != "7" {
		t.Errorf("metadata = %+v, want title, series and number 7", entry.Metadata)
	}
	if got, want := entry.SearchText(), "Толстой Лев Николаевич, Лем Станислав. Хроника #7. Кириллический роман"; got != want {
		t.Errorf("SearchText() = %q, want %q", got, want)
	}
	if got := entry.Filename(); got != "book.fb2" {
		t.Errorf("Filename() = %q, want book.fb2", got)
	}
	authors := assertNameSearch(t, dir.SearchAuthors, "толстой", "Толстой Лев Николаевич")
	if len(authors) != 1 {
		t.Fatalf("author search = %v", authors)
	}
	assertNameSearch(t, dir.SearchAuthors, "лем", "Лем Станислав")
	assertNameSearch(t, dir.SearchSeries, "хроника", "Хроника")
	assertTitleSearchKeys(t, dir, "кириллический", entry.ID.Key)
	assertTitleSearchKeys(t, dir, "автор без названия")

	blank := searchCatalog(t, dir, "Автор Без Названия")
	if len(blank) != 1 {
		t.Fatalf("blank-metadata record search = %+v, want one entry", blank)
	}
	if blank[0].Metadata.Title != "" || blank[0].Metadata.Series != "" || blank[0].Metadata.SeriesNumber != nil {
		t.Errorf("blank metadata = %+v, want empty title and series and no number", blank[0].Metadata)
	}
	if want := "z-more.zip\x00blank.fb2"; blank[0].ID.Key != want {
		t.Errorf("blank record key = %q, want %q", blank[0].ID.Key, want)
	}
	for _, query := range []string{"FantasyGenreMarker", "KeywordMarker", "ExtraAuthor7Q9", "ExtraTitle3W8"} {
		if results := searchCatalog(t, dir, query); len(results) != 0 {
			t.Errorf("ignored metadata or extra.inp matched %q: %+v", query, results)
		}
	}

	status := dir.Status()
	if !status.Indexed || !status.INPX || status.BookCount != 3 || status.SkippedINPXFiles != 0 || status.SkippedINPXRows != 0 {
		t.Fatalf("status = %+v, want three INPX books and no warnings", status)
	}

	opened, location, err := dir.OpenWithLocation(ctx, entry.ID)
	if err != nil || opened == nil || opened.Title != "Книга из тома" || !strings.Contains(bookText(opened), "Текст книги") {
		t.Fatalf("OpenWithLocation = %+v, %+v, %v, want Cyrillic volume record", opened, location, err)
	}
	wantLocation := book.Location{Path: filepath.Join(root, "books", "vol.zip"), Member: "cyr/book.fb2"}
	if location != wantLocation || !filepath.IsAbs(location.Path) {
		t.Fatalf("location = %+v, want %+v", location, wantLocation)
	}
}

func TestTC04_INPXSchemaOrderLocationsDeduplicationAndOpen(t *testing.T) {
	root := t.TempDir()
	windowsHost := runtime.GOOS == "windows"
	writeLibraryFile(t, root, "books/sub/fb2book.fb2", fb2Book("Standalone FB2 Content", "FB2 body"))
	writeLibraryFile(t, root, "rootbook.fb2", fb2Book("Root FB2 Content", "Root body"))
	writeOpenableEPUBFixture(t, root, "books/other.epub", "Standalone EPUB Content", "Author EPUB", "EPUB body")
	if !windowsHost {
		writeLibraryFile(t, root, "books/sub/What?.fb2", fb2Book("Question Mark Content", "Question body"))
	}
	writeZipMembers(t, filepath.Join(root, "vols", "vol.zip"),
		zipTestEntry{name: "one.fb2", data: []byte(fb2Book("Archived One Content", "One body"))},
		zipTestEntry{name: "two.fb2", data: []byte(fb2Book("Archived Two Content", "Two body"))},
		zipTestEntry{name: "sub/dir/story.fb2", data: []byte(fb2Book("Archived Story Content", "Story body"))},
	)

	schemaA := []byte(" TITLE ; Author ; UNKNOWN ; FILE ; EXT ; FOLDER ; DEL ; LIBID ; SERIES ; SERNO ;")
	tableA := tableText(
		inpxRow("First Archive First Table", "Author First", "IgnoredMarker", "fb2book", "fb2", `books\sub\`, "0", "1", "Series A", "2"),
		inpxRow("First Archive Second Line", "Author Two", "", "fb2book", "fb2", `books\sub`, "0", "2", "", ""),
		inpxRow("Archived One", "Author Vol", "", "one", "fb2", `vols\vol.zip`, "0", "777", "Volume Series", "1"),
		inpxRow("Archived Two", "Author Vol", "", "two", "fb2", `vols\vol.zip`, "000", "777", "Volume Series", "2"),
		inpxRow("Archived Story", "Author Vol", "", `sub\dir\story`, "fb2", `vols\vol.zip`, "0", "777", "", ""),
		inpxRow("Deleted Leading", "Author", "", "deleted", "fb2", `books\sub`, "0001", "5", "", ""),
		inpxRow("Deleted Huge", "Author", "", "deleted2", "fb2", `books\sub`, "000000000000000000000001", "6", "", ""),
		inpxRow("Ignored PDF", "Author", "", "ignored", "pdf", "books", "0", "7", "", ""),
		inpxRow("Ignored TXT", "Author", "", "ignored", ".TXT", "books", "0", "8", "", ""),
		inpxRow("Root FB2", "Author Root", "IgnoredTrailing", "rootbook", "fb2"),
		inpxRow("Question Mark Catalog", "Author Question", "", "What?", "fb2", `books\sub`, "0", "51", "", ""),
	)
	tableSecond := tableText(
		inpxRow("Second Table Duplicate", "Author Second Table", "", "fb2book", "fb2", `books\sub\`, "0", "999", "", ""),
	)
	writeZipMembers(t, filepath.Join(root, "a.inpx"),
		zipTestEntry{name: "structure.info", data: schemaA},
		zipTestEntry{name: "a.inp", data: tableA},
		zipTestEntry{name: "b.inp", data: tableSecond},
	)

	schemaB := append([]byte{0xEF, 0xBB, 0xBF}, []byte("FILE;FOLDER;EXT;LIBID;DEL;SERNO;SERIES;UNKNOWN;AUTHOR;TITLE")...)
	tableB := tableText(
		inpxRow(`books\other`, ".", "epub", "50", "0", "", "Standalone Series", "BUnknownMarker", "Author EPUB", "Standalone EPUB"),
		inpxRow("fb2book", `books\sub`, "fb2", "999", "0", "", "", "", "Author Second Archive", "Second Archive Duplicate"),
	)
	writeZipMembers(t, filepath.Join(root, "b.inpx"),
		zipTestEntry{name: "structure.info", data: schemaB},
		zipTestEntry{name: "b.inp", data: tableB},
	)

	dir := newTestDirectory(t, root)
	ctx := context.Background()

	status := dir.Status()
	if status != (IndexStatus{}) {
		t.Fatalf("status before indexing = %+v, want zero", status)
	}
	assertSearchKeys(t, dir, "First Archive First Table", "books/sub/fb2book.fb2")
	wantBooks, wantSkippedRows := 6, 1
	if !windowsHost {
		wantBooks, wantSkippedRows = 7, 0
	}
	status = dir.Status()
	if !status.Indexed || !status.INPX || status.BookCount != wantBooks || status.SkippedINPXFiles != 0 || status.SkippedINPXRows != wantSkippedRows {
		t.Fatalf("status = %+v, want %d INPX entries and %d skipped rows", status, wantBooks, wantSkippedRows)
	}

	winner := entryByTitle(t, dir, "First Archive First Table", "First Archive First Table")
	if winner.ID.Key != "books/sub/fb2book.fb2" || !reflect.DeepEqual(winner.Metadata.Authors, []string{"Author First"}) ||
		winner.Metadata.Series != "Series A" || winner.Metadata.SeriesNumber == nil || winner.Metadata.SeriesNumber.String() != "2" {
		t.Fatalf("winning duplicate metadata = %+v, want first archive/table/line record", winner)
	}
	for _, query := range []string{"Second Table Duplicate", "Second Archive Duplicate", "First Archive Second Line", "IgnoredMarker", "IgnoredTrailing", "BUnknownMarker", "Deleted Leading", "Deleted Huge", "Ignored PDF", "Ignored TXT"} {
		if results := searchCatalog(t, dir, query); len(results) != 0 {
			t.Errorf("unexpected search result for %q: %+v", query, results)
		}
	}

	rootEntry := entryByTitle(t, dir, "Root FB2", "Root FB2")
	if rootEntry.ID.Key != "rootbook.fb2" || rootEntry.Filename() != "rootbook.fb2" {
		t.Errorf("root standalone entry key/filename = %q/%q, want rootbook.fb2", rootEntry.ID.Key, rootEntry.Filename())
	}
	epubEntry := entryByTitle(t, dir, "Standalone EPUB", "Standalone EPUB")
	if epubEntry.ID.Key != "books/other.epub" || epubEntry.Filename() != "other.epub" ||
		!reflect.DeepEqual(epubEntry.Metadata.Authors, []string{"Author EPUB"}) || epubEntry.Metadata.Series != "Standalone Series" {
		t.Errorf("standalone EPUB entry = %+v", epubEntry)
	}
	story := entryByTitle(t, dir, "Archived Story", "Archived Story")
	if story.ID.Key != "vols/vol.zip\x00sub/dir/story.fb2" || story.Filename() != "story.fb2" {
		t.Errorf("archived story key/filename = %q/%q", story.ID.Key, story.Filename())
	}
	one := entryByTitle(t, dir, "Archived One", "Archived One")
	two := entryByTitle(t, dir, "Archived Two", "Archived Two")
	if one.ID.Key != "vols/vol.zip\x00one.fb2" || two.ID.Key != "vols/vol.zip\x00two.fb2" || one.ID == two.ID {
		t.Errorf("same-LIBID archived entries = %+v and %+v, want distinct locations", one, two)
	}
	if one.Metadata.SeriesNumber == nil || one.Metadata.SeriesNumber.String() != "1" ||
		two.Metadata.SeriesNumber == nil || two.Metadata.SeriesNumber.String() != "2" {
		t.Errorf("volume series numbers = %+v / %+v, want 1 and 2", one.Metadata, two.Metadata)
	}

	openCases := []struct {
		name     string
		entry    Entry
		title    string
		path     string
		member   string
		bodyPart string
	}{
		{"standalone FB2", winner, "Standalone FB2 Content", filepath.Join(root, "books", "sub", "fb2book.fb2"), "", "FB2 body"},
		{"standalone EPUB", epubEntry, "Standalone EPUB Content", filepath.Join(root, "books", "other.epub"), "", "EPUB body"},
		{"archived FB2", one, "Archived One Content", filepath.Join(root, "vols", "vol.zip"), "one.fb2", "One body"},
		{"archived story", story, "Archived Story Content", filepath.Join(root, "vols", "vol.zip"), "sub/dir/story.fb2", "Story body"},
	}
	for _, tc := range openCases {
		t.Run(tc.name, func(t *testing.T) {
			opened, location, err := dir.OpenWithLocation(ctx, tc.entry.ID)
			if err != nil || opened == nil || opened.Title != tc.title || !strings.Contains(bookText(opened), tc.bodyPart) {
				t.Fatalf("OpenWithLocation(%q) = %+v, %+v, %v, want %q", tc.entry.ID.Key, opened, location, err, tc.title)
			}
			if want := (book.Location{Path: tc.path, Member: tc.member}); location != want {
				t.Errorf("location = %+v, want %+v", location, want)
			}
		})
	}
	if windowsHost {
		if results := searchCatalog(t, dir, "Question Mark Catalog"); len(results) != 0 {
			t.Errorf("non-Windows filename was not skipped with a warning on Windows: %+v", results)
		}
		return
	}
	question := entryByTitle(t, dir, "Question Mark Catalog", "Question Mark Catalog")
	if question.ID.Key != "books/sub/What?.fb2" || question.Filename() != "What?.fb2" {
		t.Fatalf("question mark entry key/filename = %q/%q, want books/sub/What?.fb2 and What?.fb2", question.ID.Key, question.Filename())
	}
	opened, location, err := dir.OpenWithLocation(ctx, question.ID)
	if err != nil || opened == nil || opened.Title != "Question Mark Content" || !strings.Contains(bookText(opened), "Question body") {
		t.Fatalf("OpenWithLocation(%q) = %+v, %+v, %v, want Question Mark Content", question.ID.Key, opened, location, err)
	}
	if want := (book.Location{Path: filepath.Join(root, "books", "sub", "What?.fb2")}); location != want {
		t.Errorf("question mark location = %+v, want %+v", location, want)
	}
}

func TestTC05_INPXMalformedRowsAndFailedArchives(t *testing.T) {
	root := t.TempDir()
	writeLibraryFile(t, root, "ordinary.fb2", fb2Fixture("Filesystem Secret", ""))

	schema := []byte("AUTHOR;TITLE;FILE;EXT;DEL;FOLDER")
	goodRows := tableText(
		inpxRow("Good Author", "Good One", "one", "fb2", "0", "books"),
		inpxRow("Good Author 2", "Good Two", "two", "fb2"),
		inpxRow("Good Author 3", "Good Trailing", "trailing", "fb2", "0", "books", ""),
		inpxRow("Short Author", "Short Row", "file"),
		inpxRow("Bad Author", "Invalid \xff Title", "badutf", "fb2"),
		inpxRow("Bad Del", "Invalid DEL", "del", "fb2", "-1", ""),
		inpxRow("Missing Locator", "Missing File", "", "fb2"),
		inpxRow("Missing Ext", "Empty Ext", "file", ""),
		inpxRow("Abs Path", "Absolute", "/abs/book", "fb2", "0", ""),
		inpxRow("Parent Path", "Parent", "../escape", "fb2", "0", ""),
		inpxRow("Drive Path", "Drive", "book", "fb2", "0", `C:\books`),
		inpxRow("Nul Field", "Nul\x00Title", "nul", "fb2"),
		inpxRow("Overflow", "Overflow Nonempty", "over", "fb2", "0", "", "extra"),
		inpxRow("Overflow2", "Overflow Multiple", "over2", "fb2", "0", "", "", ""),
	)
	writeZipMembers(t, filepath.Join(root, "good.inpx"),
		zipTestEntry{name: "structure.info", data: schema},
		zipTestEntry{name: "a.inp", data: goodRows},
	)

	if err := os.WriteFile(filepath.Join(root, "broken.inpx"), []byte("not a zip file"), 0600); err != nil {
		t.Fatal(err)
	}
	writeZipMembers(t, filepath.Join(root, "bad-schema.inpx"),
		zipTestEntry{name: "structure.info", data: []byte("TITLE;FILE;file;EXT")},
		zipTestEntry{name: "a.inp", data: tableText(inpxRow("Failed Schema", "Failed Schema Secret", "schema", "fb2"))},
	)
	writeZipMembers(t, filepath.Join(root, "no-tables.inpx"),
		zipTestEntry{name: "structure.info", data: []byte("TITLE;FILE;EXT")},
		zipTestEntry{name: "extra.inp", data: tableText(inpxRow("Failed Extra Secret", "extra", "fb2"))},
		zipTestEntry{name: "notes.txt", data: []byte("ignored")},
	)
	corruptPath := filepath.Join(root, "corrupt.inpx")
	corruptPayload := []byte(inpxRow("Corrupt Secret", "corrupt", "fb2"))
	writeZipMembers(t, corruptPath,
		zipTestEntry{name: "structure.info", data: []byte("TITLE;FILE;EXT")},
		zipTestEntry{name: "a.inp", data: tableText(inpxRow("Partial Secret", "partial", "fb2"))},
		zipTestEntry{name: "b.inp", data: corruptPayload, stored: true},
	)
	corruptStoredMember(t, corruptPath, corruptPayload)

	dir := newTestDirectory(t, root)
	entries := searchCatalog(t, dir, "Good")
	wantKeys := []string{"books/one.fb2", "two.fb2", "books/trailing.fb2"}
	gotKeys := make([]string, 0, len(entries))
	for _, entry := range entries {
		gotKeys = append(gotKeys, entry.ID.Key)
	}
	slices.Sort(gotKeys)
	slices.Sort(wantKeys)
	if !reflect.DeepEqual(gotKeys, wantKeys) {
		t.Fatalf("readable catalog keys = %v, want %v", gotKeys, wantKeys)
	}
	status := dir.Status()
	if !status.Indexed || !status.INPX || status.BookCount != 3 || status.SkippedINPXFiles != 4 || status.SkippedINPXRows != 11 {
		t.Fatalf("status = %+v, want three usable books, four skipped files and eleven skipped rows", status)
	}
	for _, query := range []string{"Failed Schema Secret", "Failed Extra Secret", "Partial Secret", "Corrupt Secret", "Filesystem Secret"} {
		if results := searchCatalog(t, dir, query); len(results) != 0 {
			t.Errorf("failed archive or filesystem fallback leaked %q: %+v", query, results)
		}
	}
}

func TestTC06_INPXAllInvalidFailsAndRecoveryUsesEmptyCatalog(t *testing.T) {
	root := t.TempDir()
	writeLibraryFile(t, root, "ordinary.fb2", fb2Fixture("Filesystem Book", ""))
	if err := os.WriteFile(filepath.Join(root, "alpha.inpx"), []byte("broken catalog"), 0600); err != nil {
		t.Fatal(err)
	}
	writeZipMembers(t, filepath.Join(root, "beta.INPX"),
		zipTestEntry{name: "structure.info", data: []byte("FILE")},
		zipTestEntry{name: "a.inp", data: tableText("ignored")},
	)

	dir := newTestDirectory(t, root)
	ctx := context.Background()
	results, err := dir.Search(ctx, "filesystem")
	if results != nil || !errors.Is(err, ErrInvalidINPX) {
		t.Fatalf("Search with all-invalid INPX = %+v, %v, want nil and ErrInvalidINPX", results, err)
	}
	if message := err.Error(); !strings.Contains(message, "alpha.inpx") || !strings.Contains(message, "beta.INPX") {
		t.Fatalf("invalid INPX error %q does not list both failing filenames", message)
	}
	if got := dir.Status(); got != (IndexStatus{}) {
		t.Fatalf("status after failed scan = %+v, want zero", got)
	}

	writeZipMembers(t, filepath.Join(root, "alpha.inpx"),
		zipTestEntry{name: "empty.inp", data: nil},
	)
	results, err = dir.Search(ctx, "filesystem")
	if err != nil || len(results) != 0 {
		t.Fatalf("Search after repairing alpha = %+v, %v, want empty success", results, err)
	}
	status := dir.Status()
	if !status.Indexed || !status.INPX || status.BookCount != 0 || status.SkippedINPXFiles != 1 || status.SkippedINPXRows != 0 {
		t.Fatalf("status after repair = %+v, want empty INPX snapshot with one failed companion", status)
	}
	if results := searchCatalog(t, dir, "Filesystem Book"); len(results) != 0 {
		t.Fatalf("filesystem fallback returned after empty INPX snapshot: %+v", results)
	}
}

type importCancelingContext struct {
	context.Context
	cancel    context.CancelFunc
	triggered bool
}

func (ctx *importCancelingContext) Err() error {
	if err := ctx.Context.Err(); err != nil {
		return err
	}
	if ctx.triggered || !stackHasFunction("readINPXTable") {
		return nil
	}
	ctx.triggered = true
	ctx.cancel()
	return ctx.Context.Err()
}

func stackHasFunction(name string) bool {
	var pcs [32]uintptr
	count := runtime.Callers(2, pcs[:])
	frames := runtime.CallersFrames(pcs[:count])
	for {
		frame, more := frames.Next()
		if strings.HasSuffix(frame.Function, "."+name) {
			return true
		}
		if !more {
			return false
		}
	}
}

func TestTC07_INPXRefreshTransitionsAndCancellation(t *testing.T) {
	root := t.TempDir()
	writeLibraryFile(t, root, "a.fb2", fb2Fixture("Filesystem Alpha", ""))
	writeLibraryFile(t, root, "b.fb2", fb2Fixture("Filesystem Beta", ""))
	dir := newTestDirectory(t, root)
	ctx := context.Background()

	assertSearchKeys(t, dir, "filesystem", "a.fb2", "b.fb2")
	initialStatus := dir.Status()
	if initialStatus.INPX || initialStatus.BookCount != 2 || initialStatus.SkippedINPXFiles != 0 || initialStatus.SkippedINPXRows != 0 {
		t.Fatalf("filesystem status = %+v, want two books without warnings", initialStatus)
	}

	catalogPath := filepath.Join(root, "catalog.inpx")
	writeCatalog := func(title string) {
		t.Helper()
		writeZipMembers(t, catalogPath,
			zipTestEntry{name: "structure.info", data: []byte("AUTHOR;TITLE;FILE;EXT;FOLDER")},
			zipTestEntry{name: "catalog.inp", data: tableText(
				inpxRow("Gamma Author", title, "catalog", "fb2", ""),
				inpxRow("Malformed row", "missing locator"),
			)},
		)
	}
	writeCatalog("Catalog Gamma")

	if results := searchCatalog(t, dir, "catalog"); len(results) != 0 {
		t.Fatalf("INPX appeared before refresh: %+v", results)
	}
	if got := dir.Status(); got != initialStatus {
		t.Fatalf("status before refresh = %+v, want %+v", got, initialStatus)
	}
	if err := dir.Reindex(ctx); err != nil {
		t.Fatal(err)
	}
	assertSearchKeys(t, dir, "filesystem")
	assertSearchKeys(t, dir, "Catalog Gamma", "catalog.fb2")
	inpxStatus := dir.Status()
	if !inpxStatus.INPX || inpxStatus.BookCount != 1 || inpxStatus.SkippedINPXFiles != 0 || inpxStatus.SkippedINPXRows != 1 ||
		!inpxStatus.IndexedAt.After(initialStatus.IndexedAt) {
		t.Fatalf("INPX status = %+v, want one-book INPX snapshot with one malformed-row warning after %+v", inpxStatus, initialStatus)
	}
	publishedEntries := searchCatalog(t, dir, "Catalog Gamma")

	if err := os.WriteFile(catalogPath, []byte("invalid catalog"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := dir.Reindex(ctx); !errors.Is(err, ErrInvalidINPX) {
		t.Fatalf("Reindex with invalid catalog = %v, want ErrInvalidINPX", err)
	}
	if got := dir.Status(); got != inpxStatus {
		t.Fatalf("status after failed refresh = %+v, want unchanged %+v", got, inpxStatus)
	}
	assertSearchKeys(t, dir, "Catalog Gamma", "catalog.fb2")
	assertSearchKeys(t, dir, "filesystem")

	writeCatalog("Catalog Delta")
	baseCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	canceled := &importCancelingContext{Context: baseCtx, cancel: cancel}
	if err := dir.Reindex(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("in-flight canceled Reindex = %v, want context.Canceled", err)
	}
	if !canceled.triggered {
		t.Fatal("test context was not canceled during INPX table import")
	}
	afterCanceled := dir.Status()
	if afterCanceled != inpxStatus || afterCanceled.BookCount != 1 || afterCanceled.SkippedINPXRows == 0 ||
		!afterCanceled.IndexedAt.Equal(inpxStatus.IndexedAt) {
		t.Fatalf("status after in-flight canceled refresh = %+v, want unchanged %+v", afterCanceled, inpxStatus)
	}
	if got := searchCatalog(t, dir, "Catalog Gamma"); !reflect.DeepEqual(got, publishedEntries) {
		t.Fatalf("entries after in-flight canceled refresh = %+v, want unchanged %+v", got, publishedEntries)
	}
	assertSearchKeys(t, dir, "Catalog Gamma", "catalog.fb2")
	if results := searchCatalog(t, dir, "Catalog Delta"); len(results) != 0 {
		t.Fatalf("canceled refresh published delta catalog: %+v", results)
	}

	if err := os.Remove(catalogPath); err != nil {
		t.Fatal(err)
	}
	if err := dir.Reindex(ctx); err != nil {
		t.Fatal(err)
	}
	assertSearchKeys(t, dir, "filesystem", "a.fb2", "b.fb2")
	for _, query := range []string{"Catalog Gamma", "Catalog Delta"} {
		if results := searchCatalog(t, dir, query); len(results) != 0 {
			t.Fatalf("INPX results remained after removing catalog: %+v", results)
		}
	}
	filesystemStatus := dir.Status()
	if !filesystemStatus.Indexed || filesystemStatus.INPX || filesystemStatus.BookCount != 2 ||
		filesystemStatus.SkippedINPXFiles != 0 || filesystemStatus.SkippedINPXRows != 0 ||
		!filesystemStatus.IndexedAt.After(inpxStatus.IndexedAt) {
		t.Fatalf("filesystem status after removing INPX = %+v, want refreshed non-INPX snapshot", filesystemStatus)
	}
}

func TestTC08_INPXArchiveMembersLocationsErrorsAndNoExtraction(t *testing.T) {
	root := t.TempDir()
	volume := filepath.Join(root, "shared.zip")
	writeZipMembers(t, filepath.Join(root, "shared.zip"),
		zipTestEntry{name: "books/alpha.fb2", data: []byte(fb2Book("Alpha Content", "Alpha body text"))},
		zipTestEntry{name: "decoys/alpha.fb2", data: []byte(fb2Book("Decoy Alpha Content", "Decoy alpha body text"))},
		zipTestEntry{name: "books/beta.fb2", data: []byte(fb2Book("Beta Content", "Beta body text"))},
		zipTestEntry{name: "books/embed.epub", data: epubArchiveBytes(t, "Embedded EPUB Content", "EPUB Author", "Embedded body text")},
		zipTestEntry{name: "dup.fb2", data: []byte(fb2Book("Duplicate One", "dup one"))},
		zipTestEntry{name: "dup.fb2", data: []byte(fb2Book("Duplicate Two", "dup two"))},
	)
	writeLibraryFile(t, root, "secret.fb2", fb2Book("Linked Target Content", "secret body"))
	if err := os.Symlink(filepath.Join(root, "secret.fb2"), filepath.Join(root, "linked.fb2")); err != nil {
		t.Fatal(err)
	}
	writeLibraryFile(t, root, "real-dir/inside.fb2", fb2Book("Linked Dir Content", "dir body"))
	if err := os.Symlink(filepath.Join(root, "real-dir"), filepath.Join(root, "linked-dir")); err != nil {
		t.Fatal(err)
	}

	schema := []byte("TITLE;AUTHOR;FOLDER;FILE;EXT;LIBID")
	writeCatalog := func(alphaLIBID, betaLIBID string) {
		t.Helper()
		rows := tableText(
			inpxRow("Catalog Alpha Label", "Catalog Author A", "shared.zip", "books/alpha", "fb2", alphaLIBID),
			inpxRow("Catalog Beta Label", "Catalog Author B", "shared.zip", "books/beta", "fb2", betaLIBID),
			inpxRow("Catalog EPUB Label", "Catalog Author E", "shared.zip", "books/embed", "epub", "2"),
			inpxRow("Catalog Decoy Alpha", "Catalog Author D", "shared.zip", "decoys/alpha", "fb2", "8"),
			inpxRow("Catalog Case Mismatch", "", "shared.zip", "books/ALPHA", "fb2", "9"),
			inpxRow("Catalog Missing Member", "", "shared.zip", "books/missing", "fb2", "3"),
			inpxRow("Catalog Duplicate Member", "", "shared.zip", "dup", "fb2", "4"),
			inpxRow("Catalog Missing Volume", "", "absent.zip", "missing", "fb2", "5"),
			inpxRow("Catalog Symlink File", "", "", "linked", "fb2", "6"),
			inpxRow("Catalog Symlink Dir", "", "linked-dir", "inside", "fb2", "7"),
		)
		writeZipMembers(t, filepath.Join(root, "catalog.inpx"),
			zipTestEntry{name: "structure.info", data: schema},
			zipTestEntry{name: "catalog.inp", data: rows},
		)
	}
	writeCatalog("1", "1")
	dir := newTestDirectory(t, root)
	ctx := context.Background()

	alpha := entryByTitle(t, dir, "Catalog Alpha Label", "Catalog Alpha Label")
	beta := entryByTitle(t, dir, "Catalog Beta Label", "Catalog Beta Label")
	embed := entryByTitle(t, dir, "Catalog EPUB Label", "Catalog EPUB Label")
	decoy := entryByTitle(t, dir, "Catalog Decoy Alpha", "Catalog Decoy Alpha")
	if alpha.ID.Key != "shared.zip\x00books/alpha.fb2" || beta.ID.Key != "shared.zip\x00books/beta.fb2" ||
		embed.ID.Key != "shared.zip\x00books/embed.epub" || decoy.ID.Key != "shared.zip\x00decoys/alpha.fb2" {
		t.Fatalf("member keys = %q, %q, %q, %q", alpha.ID.Key, beta.ID.Key, embed.ID.Key, decoy.ID.Key)
	}
	if alpha.ID == beta.ID || alpha.ID == decoy.ID || decoy.ID == beta.ID ||
		alpha.Filename() != "alpha.fb2" || decoy.Filename() != "alpha.fb2" ||
		beta.Filename() != "beta.fb2" || embed.Filename() != "embed.epub" {
		t.Fatalf("distinct member identity/filenames = %+v, %+v, %+v, %+v", alpha, beta, embed, decoy)
	}

	checkOpen := func(entry Entry, title, body string, member string) book.Location {
		t.Helper()
		opened, location, err := dir.OpenWithLocation(ctx, entry.ID)
		if err != nil || opened == nil || opened.Title != title || bookText(opened) != body {
			t.Fatalf("OpenWithLocation(%q) = %+v, %+v, %v, want title %q and exact content %q", entry.ID.Key, opened, location, err, title, body)
		}
		want := book.Location{Path: volume, Member: member}
		if location != want {
			t.Errorf("location = %+v, want %+v", location, want)
		}
		return location
	}

	beforeTree := listTree(t, root)
	alphaLocation := checkOpen(alpha, "Alpha Content", "Alpha body text", "books/alpha.fb2")
	decoyLocation := checkOpen(decoy, "Decoy Alpha Content", "Decoy alpha body text", "decoys/alpha.fb2")
	betaLocation := checkOpen(beta, "Beta Content", "Beta body text", "books/beta.fb2")
	embedLocation := checkOpen(embed, "Embedded EPUB Content", "Embedded body text", "books/embed.epub")
	if alphaLocation.Path != betaLocation.Path || alphaLocation.Path != embedLocation.Path || alphaLocation.Path != decoyLocation.Path ||
		alphaLocation.Member == betaLocation.Member || alphaLocation.Member == embedLocation.Member || alphaLocation.Member == decoyLocation.Member {
		t.Fatalf("same-volume locations = %+v, %+v, %+v, %+v, want distinct members", alphaLocation, decoyLocation, betaLocation, embedLocation)
	}
	if afterTree := listTree(t, root); !reflect.DeepEqual(afterTree, beforeTree) {
		t.Fatalf("opening archived books changed files: before %v, after %v", beforeTree, afterTree)
	}

	oldAlphaID, oldBetaID := alpha.ID, beta.ID
	writeCatalog("101", "202")
	if err := dir.Reindex(ctx); err != nil {
		t.Fatal(err)
	}
	alphaAfter := entryByTitle(t, dir, "Catalog Alpha Label", "Catalog Alpha Label")
	betaAfter := entryByTitle(t, dir, "Catalog Beta Label", "Catalog Beta Label")
	if alphaAfter.ID != oldAlphaID || betaAfter.ID != oldBetaID {
		t.Fatalf("IDs changed with LIBID: alpha %+v -> %+v, beta %+v -> %+v", oldAlphaID, alphaAfter.ID, oldBetaID, betaAfter.ID)
	}
	checkOpen(alphaAfter, "Alpha Content", "Alpha body text", "books/alpha.fb2")
	checkOpen(betaAfter, "Beta Content", "Beta body text", "books/beta.fb2")

	missingMember := entryByTitle(t, dir, "Catalog Missing Member", "Catalog Missing Member")
	if opened, location, err := dir.OpenWithLocation(ctx, missingMember.ID); opened != nil || location != (book.Location{}) ||
		!errors.Is(err, bookfile.ErrArchiveMemberNotFound) || !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing member OpenWithLocation = %+v, %+v, %v, want ErrArchiveMemberNotFound and os.ErrNotExist", opened, location, err)
	}
	caseMismatch := entryByTitle(t, dir, "Catalog Case Mismatch", "Catalog Case Mismatch")
	if caseMismatch.ID.Key != "shared.zip\x00books/ALPHA.fb2" {
		t.Fatalf("case-mismatch key = %q, want shared.zip\\x00books/ALPHA.fb2", caseMismatch.ID.Key)
	}
	if opened, location, err := dir.OpenWithLocation(ctx, caseMismatch.ID); opened != nil || location != (book.Location{}) ||
		!errors.Is(err, bookfile.ErrArchiveMemberNotFound) || !errors.Is(err, os.ErrNotExist) {
		t.Errorf("case-mismatch OpenWithLocation = %+v, %+v, %v, want ErrArchiveMemberNotFound and os.ErrNotExist", opened, location, err)
	}
	duplicate := entryByTitle(t, dir, "Catalog Duplicate Member", "Catalog Duplicate Member")
	if opened, location, err := dir.OpenWithLocation(ctx, duplicate.ID); opened != nil || location != (book.Location{}) ||
		!errors.Is(err, bookfile.ErrArchiveMemberAmbiguous) {
		t.Errorf("duplicate member OpenWithLocation = %+v, %+v, %v, want ErrArchiveMemberAmbiguous", opened, location, err)
	}
	missingVolume := entryByTitle(t, dir, "Catalog Missing Volume", "Catalog Missing Volume")
	if opened, location, err := dir.OpenWithLocation(ctx, missingVolume.ID); opened != nil || location != (book.Location{}) ||
		!errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing volume OpenWithLocation = %+v, %+v, %v, want os.ErrNotExist", opened, location, err)
	}
	for _, title := range []string{"Catalog Symlink File", "Catalog Symlink Dir"} {
		entry := entryByTitle(t, dir, title, title)
		opened, location, err := dir.OpenWithLocation(ctx, entry.ID)
		if opened != nil || location != (book.Location{}) || err == nil {
			t.Errorf("symlink entry %q OpenWithLocation = %+v, %+v, %v, want rejection", title, opened, location, err)
		}
	}

	t.Run("archive location validation", func(t *testing.T) {
		for _, tc := range []struct {
			member string
			want   bool
		}{
			{"book.fb2", true},
			{"dir/book.fb2", true},
			{"", false},
			{"../book.fb2", false},
			{"./book.fb2", false},
			{"dir//book.fb2", false},
			{"dir/", false},
			{`dir\book.fb2`, false},
			{"C:book.fb2", false},
			{"bad\x00.fb2", false},
			{"bad\n.fb2", false},
		} {
			if got := bookfile.ValidArchiveMember(tc.member); got != tc.want {
				t.Errorf("ValidArchiveMember(%q) = %t, want %t", tc.member, got, tc.want)
			}
		}
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if opened, err := bookfile.OpenLocation(canceled, book.Location{Path: volume, Member: "books/alpha.fb2"}); opened != nil || !errors.Is(err, context.Canceled) {
			t.Errorf("OpenLocation with canceled context = %+v, %v, want context.Canceled", opened, err)
		}
		for _, location := range []book.Location{
			{Path: filepath.Join(root, "secret.fb2"), Member: "inside.fb2"},
			{Path: volume, Member: "../books/alpha.fb2"},
			{Path: volume, Member: "books/alpha.txt"},
		} {
			if opened, err := bookfile.OpenLocation(ctx, location); opened != nil || !errors.Is(err, bookfile.ErrInvalidLocation) {
				t.Errorf("OpenLocation(%+v) = %+v, %v, want ErrInvalidLocation", location, opened, err)
			}
		}
	})
}

func TestTC11_INPXSchemaAndTableValidation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		entries []zipTestEntry
	}{
		{
			name: "duplicate schema files",
			entries: []zipTestEntry{
				{name: "structure.info", data: []byte("TITLE;FILE;EXT")},
				{name: "STRUCTURE.INFO", data: []byte("TITLE;FILE;EXT")},
				{name: "a.inp", data: tableText(inpxRow("Invalid Archive Book", "invalid", "fb2"))},
			},
		},
		{
			name: "invalid schema duplicate column",
			entries: []zipTestEntry{
				{name: "structure.info", data: []byte("TITLE;FILE;ext;EXT")},
				{name: "a.inp", data: tableText(inpxRow("Invalid Archive Book", "invalid", "fb2"))},
			},
		},
		{
			name: "invalid schema missing required column",
			entries: []zipTestEntry{
				{name: "structure.info", data: []byte("TITLE;FILE")},
				{name: "a.inp", data: tableText(inpxRow("Invalid Archive Book", "invalid"))},
			},
		},
		{
			name: "duplicate table name",
			entries: []zipTestEntry{
				{name: "structure.info", data: []byte("TITLE;FILE;EXT")},
				{name: "a.inp", data: tableText(inpxRow("Invalid Archive Book", "invalid", "fb2"))},
				{name: "a.inp", data: tableText(inpxRow("Invalid Archive Second", "invalid2", "fb2"))},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			invalidPath := filepath.Join(root, "invalid.inpx")
			writeZipMembers(t, invalidPath, tc.entries...)
			dir := newTestDirectory(t, root)
			ctx := context.Background()

			if err := dir.Reindex(ctx); !errors.Is(err, ErrInvalidINPX) || !strings.Contains(err.Error(), "invalid.inpx") {
				t.Fatalf("Reindex with only invalid catalog = %v, want ErrInvalidINPX naming invalid.inpx", err)
			}
			if got := dir.Status(); got != (IndexStatus{}) {
				t.Fatalf("status after invalid-only refresh = %+v, want zero", got)
			}

			writeZipMembers(t, filepath.Join(root, "valid.inpx"),
				zipTestEntry{name: "structure.info", data: []byte("AUTHOR;TITLE;FILE;EXT;FOLDER")},
				zipTestEntry{name: "valid.inp", data: tableText(inpxRow("Valid Author", "Valid Catalog Book", "valid", "fb2", ""))},
			)
			if err := dir.Reindex(ctx); err != nil {
				t.Fatal(err)
			}
			status := dir.Status()
			if !status.Indexed || !status.INPX || status.BookCount != 1 || status.SkippedINPXFiles != 1 || status.SkippedINPXRows != 0 {
				t.Fatalf("status with valid and invalid catalogs = %+v, want valid catalog plus one skipped file", status)
			}
			assertSearchKeys(t, dir, "Valid Catalog Book", "valid.fb2")
			for _, query := range []string{"Invalid Archive Book", "Invalid Archive Second"} {
				if results := searchCatalog(t, dir, query); len(results) != 0 {
					t.Errorf("invalid archive entry leaked for %q: %+v", query, results)
				}
			}

			if err := os.Remove(filepath.Join(root, "valid.inpx")); err != nil {
				t.Fatal(err)
			}
			if err := dir.Reindex(ctx); !errors.Is(err, ErrInvalidINPX) {
				t.Fatalf("refresh with only invalid catalog = %v, want ErrInvalidINPX", err)
			}
			if got := dir.Status(); got != status {
				t.Fatalf("status after failed refresh = %+v, want unchanged %+v", got, status)
			}
			assertSearchKeys(t, dir, "Valid Catalog Book", "valid.fb2")
		})
	}
}
