package library

import (
	"archive/zip"
	"context"
	"errors"
	"hash/crc32"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ader/internal/book"
	"ader/internal/bookfile"
	"ader/internal/history"
	"ader/internal/mobi/mobitest"
)

func TestMOBIArchiveSize(t *testing.T) {
	root := t.TempDir()
	const size = 128<<20 + 1
	volume := filepath.Join(root, "large.zip")
	f, err := os.Create(volume)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	if _, err := z.CreateRaw(&zip.FileHeader{Name: "large.mobi", Method: zip.Store, UncompressedSize64: size}); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	spec := nativeSingleMember7z([]byte{0}, nil, "large.mobi", []byte("short"), nil)
	spec.folders[0].unpackSizes[0] = size
	writeNative7z(t, filepath.Join(root, "large.7z"), spec)
	for _, name := range []string{"large.zip", "large.7z"} {
		location := book.Location{Path: filepath.Join(root, name), Member: "large.mobi"}
		b, err := bookfile.OpenLocation(context.Background(), location)
		if err == nil || b != nil || !strings.Contains(err.Error(), "128 MiB") || !strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), location.Member) {
			t.Fatalf("open %s = %+v, %v", name, b, err)
		}
	}
}

func TestMOBIINPX(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_STATE_HOME", root)
	t.Setenv("LOCALAPPDATA", root)
	makeBook := func(title string) mobitest.Book {
		return mobitest.Book{Title: title, Text: [][]byte{[]byte("<p>Independent text</p>")}}
	}
	makeBook("Plain").Write(t, root, "plain.MoBi")
	zipPath := filepath.Join(root, "vol.zip")
	writeZipMembers(t, zipPath,
		zipTestEntry{name: "a/one.mobi", data: makeBook("One").Bytes()},
		zipTestEntry{name: "b/one.mobi", data: makeBook("Second").Bytes()},
		zipTestEntry{name: "wrong.mobi", data: []byte("broken")})
	writeZipMembers(t, filepath.Join(root, "catalog.inpx"),
		zipTestEntry{name: "structure.info", data: []byte("TITLE;AUTHOR;FILE;EXT;FOLDER;SERIES;SERNO;LIBRATE")},
		zipTestEntry{name: "catalog.inp", data: tableText(
			inpxRow("Catalog Plain", "Writer", "plain", ".MoBi", "", "Series", "1", "5"),
			inpxRow("Catalog One", "Writer", "a/one", "mobi", "vol.zip"),
			inpxRow("Catalog Second", "Writer", "b/one", "mobi", "vol.zip"),
			inpxRow("Catalog Wrong", "Writer", "wrong", "mobi", "vol.zip"),
			inpxRow("Catalog Case", "Writer", "a/ONE", "mobi", "vol.zip"),
		)})
	writeZipMembers(t, filepath.Join(root, "inferred.inpx"),
		zipTestEntry{name: "structure.info", data: []byte("TITLE;FILE;EXT")},
		zipTestEntry{name: "seven.inp", data: tableText(inpxRow("Catalog Seven", "seven", "mobi"))})
	sevenPath := filepath.Join(root, "seven.7z")
	payload := makeBook("Seven").Bytes()
	crc := crc32.ChecksumIEEE(payload)
	writeNative7z(t, sevenPath, nativeSingleMember7z([]byte{0}, nil, "seven.mobi", payload, &crc))
	dir := newTestDirectory(t, root)
	ctx := context.Background()
	if got := searchCatalog(t, dir, "Catalog"); len(got) != 6 {
		t.Fatalf("catalog = %+v", got)
	}
	plain := entryByTitle(t, dir, "Catalog Plain", "Catalog Plain")
	if rating, ok := plain.LibraryRating(); !ok || rating != 5 || plain.Metadata.Series != "Series" {
		t.Fatalf("catalog metadata = %+v", plain)
	}
	for _, tc := range []struct{ title, path, member string }{
		{"Plain", filepath.Join(root, "plain.MoBi"), ""}, {"One", zipPath, "a/one.mobi"}, {"Second", zipPath, "b/one.mobi"}, {"Seven", sevenPath, "seven.mobi"},
	} {
		entry := entryByTitle(t, dir, "Catalog "+tc.title, "Catalog "+tc.title)
		b, loc, err := dir.OpenWithLocation(ctx, entry.ID)
		if err != nil || b.Title != tc.title || loc != (book.Location{Path: tc.path, Member: tc.member}) {
			t.Fatalf("open %s = %+v, %+v, %v", tc.title, b, loc, err)
		}
		if tc.member == "" {
			continue
		}
		session, pos, err := history.OpenBook(loc, "", b.Title)
		if err != nil || pos.Offset != 0 {
			t.Fatalf("new history = %+v, %v", pos, err)
		}
		if err := session.SavePosition(history.Position{Offset: len(tc.title)}, 10); err != nil {
			t.Fatal(err)
		}
		if err := session.AddBookmark(history.Bookmark{Start: 0, End: len(tc.title)}); err != nil {
			t.Fatal(err)
		}
		session.Close()
	}
	recents, err := history.Recents()
	if err != nil || len(recents) != 3 {
		t.Fatalf("recent entries = %+v, %v", recents, err)
	}
	for _, recent := range recents {
		loc := book.Location{Path: recent.Path, Member: recent.Member}
		b, err := bookfile.OpenLocation(ctx, loc)
		if err != nil || b.Title != recent.Title {
			t.Fatalf("reopened %v = %+v, %v", loc, b, err)
		}
		session, pos, err := history.OpenBook(loc, "", b.Title)
		if err != nil || pos.Offset != len(b.Title) {
			t.Fatalf("restored position = %+v, %v", pos, err)
		}
		marks, err := session.Bookmarks()
		if err != nil || !reflect.DeepEqual(marks, []history.Bookmark{{Start: 0, End: len(b.Title)}}) {
			t.Fatalf("bookmarks = %+v, %v", marks, err)
		}
		session.Close()
	}
	for _, name := range []string{"Case", "Wrong"} {
		entry := entryByTitle(t, dir, "Catalog "+name, "Catalog "+name)
		if _, _, err := dir.OpenWithLocation(ctx, entry.ID); err == nil || !strings.Contains(err.Error(), "vol.zip") || name == "Case" && !errors.Is(err, bookfile.ErrArchiveMemberNotFound) {
			t.Fatalf("%s error = %v", name, err)
		}
	}
	file, err := os.Open(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	loc := book.Location{Path: zipPath, Member: "a/one.mobi"}
	if _, err := bookfile.OpenLocationFile(ctx, file, loc); err != nil {
		t.Fatal(err)
	}
	if _, err := file.Stat(); err != nil {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := bookfile.OpenLocationFile(canceled, file, loc); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled open = %v", err)
	}
	loc.Member = "../one.mobi"
	if _, err := bookfile.OpenLocationFile(ctx, file, loc); !errors.Is(err, bookfile.ErrInvalidLocation) {
		t.Fatalf("unsafe member = %v", err)
	}
	crc++
	writeNative7z(t, sevenPath, nativeSingleMember7z([]byte{0}, nil, "seven.mobi", payload, &crc))
	if _, err := bookfile.OpenLocation(ctx, book.Location{Path: sevenPath, Member: "seven.mobi"}); err == nil || !strings.Contains(err.Error(), "seven.mobi") {
		t.Fatalf("checksum = %v", err)
	}
	if _, err := bookfile.Open(zipPath); err == nil || !strings.Contains(err.Error(), "no FB2") {
		t.Fatalf("MOBI-only ZIP = %v", err)
	}
	writeZipMembers(t, zipPath, zipTestEntry{name: "one.mobi", data: payload}, zipTestEntry{name: "only.fb2", data: []byte(fb2Book("FB2", "Text"))})
	if b, err := bookfile.Open(zipPath); err != nil || b.Title != "FB2" {
		t.Fatalf("mixed ZIP = %+v, %v", b, err)
	}
}
