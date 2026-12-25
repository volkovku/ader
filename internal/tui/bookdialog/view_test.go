package bookdialog

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ader/internal/book"
	"ader/internal/history"
	"ader/internal/mobi/mobitest"
	"ader/internal/tui/filepicker"
	"ader/internal/tui/ui"

	"github.com/mattn/go-runewidth"
)

func TestMOBIDirectoryEntries(t *testing.T) {
	root := t.TempDir()
	input := mobitest.Book{Title: "Novel", Authors: []string{"Ada", "Boris"}, Text: [][]byte{[]byte("body")}}
	input.Write(t, root, "z.MoBi")
	mobitest.Book{Text: input.Text}.Write(t, root, "a.mobi")
	if err := os.WriteFile(filepath.Join(root, "b.mobi"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	files, err := DirectoryEntries(root, false)
	if err != nil {
		t.Fatal(err)
	}
	d := BookFilesPresenter{}
	d.Files = files
	for i, want := range []string{"Ada, Boris · Novel", "a.mobi", "b.mobi"} {
		line := d.FileLine(i+2, 32)
		if !strings.HasPrefix(line, want) || !strings.HasSuffix(line, " MOBI") || runewidth.StringWidth(line) != 32 {
			t.Fatalf("row %d = %q", i, line)
		}
	}
	d.SetFileView(true)
	if got := d.FileLabel(d.Files[2]); got != "a.mobi" {
		t.Fatalf("first file = %q", got)
	}
}

func TestDirectoryEntries(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "Library"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"A.FB2", "B.zip", "C.txt", "D.EPUB"} {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, fixture := range []struct{ name, author, title string }{
		{"C.fb2", "Zed", "A title"},
		{"E.fb2", "ALICE", "zeta"},
		{"F.fb2", "alice", "Beta"},
	} {
		text := "<FictionBook><description><title-info><author><nickname>" + fixture.author + "</nickname></author>" +
			"<book-title>" + fixture.title + "</book-title></title-info>"
		if err := os.WriteFile(filepath.Join(root, fixture.name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := DirectoryEntries(root, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []FileEntry{
		{Name: ".", Path: root, Directory: true},
		{Name: "..", Path: filepath.Dir(root), Directory: true},
		{Name: "Library", Path: filepath.Join(root, "Library"), Directory: true},
		{Name: "F.fb2", Path: filepath.Join(root, "F.fb2"), Data: bookMetadata{Author: "alice", Title: "Beta", Format: "FB2"}},
		{Name: "E.fb2", Path: filepath.Join(root, "E.fb2"), Data: bookMetadata{Author: "ALICE", Title: "zeta", Format: "FB2"}},
		{Name: "C.fb2", Path: filepath.Join(root, "C.fb2"), Data: bookMetadata{Author: "Zed", Title: "A title", Format: "FB2"}},
		{Name: "A.FB2", Path: filepath.Join(root, "A.FB2"), Data: bookMetadata{Format: "FB2"}},
		{Name: "B.zip", Path: filepath.Join(root, "B.zip"), Data: bookMetadata{Format: "FB2"}},
		{Name: "D.EPUB", Path: filepath.Join(root, "D.EPUB"), Data: bookMetadata{Format: "EPUB"}},
	}
	if !slices.Equal(entries, want) {
		t.Fatalf("directory entries = %+v, want %+v", entries, want)
	}
	dialog := BookFilesPresenter{}
	dialog.Files = entries
	dialog.FilesList.Selected = 3
	line := dialog.FileLine(3, 24)
	if !strings.HasPrefix(line, "alice · Beta") || !strings.HasSuffix(line, " FB2") || runewidth.StringWidth(line) != 24 {
		t.Fatalf("file row = %q, want metadata on the left and format at the right edge", line)
	}
	dialog.SetFileView(true)
	byFilename, err := DirectoryEntries(root, true)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(dialog.Files, byFilename) || dialog.Files[0].Name != "." || dialog.Files[1].Name != ".." || dialog.Files[2].Name != "Library" ||
		dialog.Files[3].Name != "A.FB2" || dialog.Files[dialog.FilesList.Selected].Name != "F.fb2" {
		t.Fatalf("incorrect filename order or selection: %+v, selected %d", dialog.Files, dialog.FilesList.Selected)
	}
	line = dialog.FileLine(dialog.FilesList.Selected, 24)
	if !strings.HasPrefix(line, "F.fb2") || !strings.HasSuffix(line, " FB2") || runewidth.StringWidth(line) != 24 {
		t.Fatalf("file row = %q, want the filename on the left and format at the right edge", line)
	}
	dialog.SetFileView(false)
	if !slices.Equal(dialog.Files, want) || dialog.FilesList.Selected != 3 {
		t.Fatalf("incorrect metadata order or selection after restoring view: %+v, selected %d", dialog.Files, dialog.FilesList.Selected)
	}
}

func TestFileScrollKeepsFormatFixed(t *testing.T) {
	dialog := BookFilesPresenter{}
	dialog.Files = []FileEntry{
		{Name: "book.zip", Data: bookMetadata{Title: "A\u0301界АДБВГ", Format: "FB2"}},
		{Name: "other.epub", Data: bookMetadata{Title: "Another long title", Format: "EPUB"}},
	}
	const width = 8
	dialog.FileScroll = &ui.FileScroll{Text: dialog.FileLabel(dialog.Files[0]), Width: filepicker.FileLabelWidth(width, "FB2")}
	unfocused := dialog.FileLine(1, width)
	for _, want := range []string{"A\u0301界А FB2", "界АД FB2", "АДБВ FB2", "ДБВГ FB2", "A\u0301界А FB2"} {
		if got := dialog.FileLine(0, width); got != want || runewidth.StringWidth(got) != width {
			t.Fatalf("scrolling file row = %q, want %q", got, want)
		}
		if got := dialog.FileLine(1, width); got != unfocused {
			t.Fatalf("unfocused file row moved from %q to %q", unfocused, got)
		}
		dialog.FileScroll.Advance()
	}
}

func TestFileSystemSortIgnoresCase(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"alpha", "Bravo", "Zulu"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{".", "..", "alpha", "Bravo", "Zulu"}
	checkOrder := func(showFilename bool, want []string) {
		t.Helper()
		entries, err := DirectoryEntries(root, showFilename)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, entry := range entries {
			names = append(names, entry.Name)
		}
		if !slices.Equal(names, want) {
			t.Fatalf("filename view %t: order = %v, want %v", showFilename, names, want)
		}
	}
	checkOrder(false, want)

	for _, name := range []string{"aardvark.fb2", "B.fb2"} {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	want = append(want, "aardvark.fb2", "B.fb2")
	checkOrder(false, want)
	checkOrder(true, want)
}

func TestSortFilesBySeriesNumberInMetadataView(t *testing.T) {
	dialog := BookFilesPresenter{}
	dialog.Files = []FileEntry{
		{Name: "..", Directory: true},
		{Name: "a.fb2", Path: "a.fb2", Data: bookMetadata{Author: "Able", Title: "Standalone", Format: "FB2"}},
		{Name: "b.epub", Path: "b.epub", Data: bookMetadata{Author: "Baker", Title: "Later", Format: "EPUB", SeriesNumber: book.ParseSeriesNumber("10", true)}},
		{Name: "z.fb2", Path: "z.fb2", Data: bookMetadata{Author: "Zed", Title: "Earlier", Format: "FB2", SeriesNumber: book.ParseSeriesNumber("2", false)}},
	}
	dialog.FilesList.Selected = 3

	dialog.SetFileView(false)
	if dialog.Files[1].Name != "z.fb2" || dialog.Files[2].Name != "b.epub" || dialog.Files[3].Name != "a.fb2" ||
		dialog.FilesList.Selected != 1 || !strings.HasPrefix(dialog.FileLine(1, 30), "2 · Zed · Earlier") {
		t.Fatalf("unexpected metadata view or selection: %+v, selected %d", dialog.Files, dialog.FilesList.Selected)
	}
	dialog.SetFileView(true)
	if dialog.Files[1].Name != "a.fb2" || dialog.Files[2].Name != "b.epub" || dialog.Files[3].Name != "z.fb2" ||
		dialog.FilesList.Selected != 3 || !strings.HasPrefix(dialog.FileLine(3, 30), "z.fb2") {
		t.Fatalf("unexpected filename view or selection: %+v, selected %d", dialog.Files, dialog.FilesList.Selected)
	}
}

func TestRecentBookLineAlignsProgress(t *testing.T) {
	percent := 42.5
	recent := history.RecentBook{Author: "作者", Title: "Book Title", ProgressPercent: &percent}
	const width = 22
	title, dots, progress := RecentBookColumns(recent, width)
	got := title + dots + progress
	if !strings.HasPrefix(title, "作者 · ") || dots == "" || strings.Trim(dots, ".") != "" ||
		progress != " 42.5%" || runewidth.StringWidth(got) != width {
		t.Fatalf("recent book line = %q, want author on the left and progress on the right in %d cells", got, width)
	}
}
