package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ader/internal/book"
	"ader/internal/history"
	"github.com/mattn/go-runewidth"
)

func TestBookDialogTabs(t *testing.T) {
	for _, tc := range []struct {
		hasBook, hasRecents, hasLibraries bool
		want                              []bookTab
	}{
		{false, false, false, []bookTab{filesTab}},
		{false, true, false, []bookTab{recentsTab, filesTab}},
		{true, false, false, []bookTab{chaptersTab, filesTab}},
		{true, true, false, []bookTab{chaptersTab, recentsTab, filesTab}},
		{false, false, true, []bookTab{filesTab, librariesTab}},
		{false, true, true, []bookTab{recentsTab, filesTab, librariesTab}},
		{true, false, true, []bookTab{chaptersTab, filesTab, librariesTab}},
		{true, true, true, []bookTab{chaptersTab, recentsTab, filesTab, librariesTab}},
	} {
		tabs := availableBookTabs(tc.hasBook, tc.hasRecents, tc.hasLibraries)
		if !slices.Equal(tabs, tc.want) {
			t.Fatalf("tabs with book=%t, recents=%t, libraries=%t: got %v, want %v", tc.hasBook, tc.hasRecents, tc.hasLibraries, tabs, tc.want)
		}
		dialog := bookDialog{tabs: tabs, tab: tabs[0]}
		dialog.switchTab(-1)
		if last := tabs[len(tabs)-1]; dialog.tab != last {
			t.Fatalf("moving left from %v selected %v, want %v", tabs[0], dialog.tab, last)
		}
		dialog.switchTab(1)
		if dialog.tab != tabs[0] {
			t.Fatalf("moving right from last tab selected %v, want %v", dialog.tab, tabs[0])
		}
	}
}

func TestInitialBrowseDir(t *testing.T) {
	working := t.TempDir()
	library := filepath.Join(working, "library")
	r := reader{workingDir: working}
	if got := r.initialBrowseDir(); got != working {
		t.Fatalf("empty reader opens %q, want %q", got, working)
	}
	r.bookPath = filepath.Join(library, "book.fb2")
	if got := r.initialBrowseDir(); got != library {
		t.Fatalf("reader with a book opens %q, want %q", got, library)
	}
	r.startDir = filepath.Join(working, "configured")
	if got := r.initialBrowseDir(); got != r.startDir {
		t.Fatalf("configured reader opens %q, want %q", got, r.startDir)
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
	entries, err := directoryEntries(root, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []fileEntry{
		{name: "..", path: filepath.Dir(root), directory: true},
		{name: "Library", path: filepath.Join(root, "Library"), directory: true},
		{name: "F.fb2", path: filepath.Join(root, "F.fb2"), author: "alice", title: "Beta", format: "FB2"},
		{name: "E.fb2", path: filepath.Join(root, "E.fb2"), author: "ALICE", title: "zeta", format: "FB2"},
		{name: "C.fb2", path: filepath.Join(root, "C.fb2"), author: "Zed", title: "A title", format: "FB2"},
		{name: "A.FB2", path: filepath.Join(root, "A.FB2"), format: "FB2"},
		{name: "B.zip", path: filepath.Join(root, "B.zip"), format: "FB2"},
		{name: "D.EPUB", path: filepath.Join(root, "D.EPUB"), format: "EPUB"},
	}
	if !slices.Equal(entries, want) {
		t.Fatalf("directory entries = %+v, want %+v", entries, want)
	}
	dialog := bookDialog{files: entries, filesList: openList{selected: 2}}
	line := dialog.fileLine(2, 24)
	if !strings.HasPrefix(line, "alice · Beta") || !strings.HasSuffix(line, " FB2") || runewidth.StringWidth(line) != 24 {
		t.Fatalf("file row = %q, want metadata on the left and format at the right edge", line)
	}
	dialog.setFileView(true)
	byFilename, err := directoryEntries(root, true)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(dialog.files, byFilename) || dialog.files[0].name != ".." || dialog.files[1].name != "Library" ||
		dialog.files[2].name != "A.FB2" || dialog.files[dialog.filesList.selected].name != "F.fb2" {
		t.Fatalf("incorrect filename order or selection: %+v, selected %d", dialog.files, dialog.filesList.selected)
	}
	line = dialog.fileLine(dialog.filesList.selected, 24)
	if !strings.HasPrefix(line, "F.fb2") || !strings.HasSuffix(line, " FB2") || runewidth.StringWidth(line) != 24 {
		t.Fatalf("file row = %q, want the filename on the left and format at the right edge", line)
	}
	dialog.setFileView(false)
	if !slices.Equal(dialog.files, want) || dialog.filesList.selected != 2 {
		t.Fatalf("incorrect metadata order or selection after restoring view: %+v, selected %d", dialog.files, dialog.filesList.selected)
	}
}

func TestFileScrollKeepsFormatFixed(t *testing.T) {
	dialog := bookDialog{files: []fileEntry{
		{name: "book.zip", title: "A\u0301界АДБВГ", format: "FB2"},
		{name: "other.epub", title: "Another long title", format: "EPUB"},
	}}
	const width = 8
	dialog.fileScroll = &fileScroll{text: dialog.fileLabel(dialog.files[0]), width: fileLabelWidth(width, "FB2")}
	unfocused := dialog.fileLine(1, width)
	for _, want := range []string{"A\u0301界А FB2", "界АД FB2", "АДБВ FB2", "ДБВГ FB2", "A\u0301界А FB2"} {
		if got := dialog.fileLine(0, width); got != want || runewidth.StringWidth(got) != width {
			t.Fatalf("scrolling file row = %q, want %q", got, want)
		}
		if got := dialog.fileLine(1, width); got != unfocused {
			t.Fatalf("unfocused file row moved from %q to %q", unfocused, got)
		}
		dialog.fileScroll.advance()
	}
}

func TestFileSystemSortIgnoresCase(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"alpha", "Bravo", "Zulu"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"..", "alpha", "Bravo", "Zulu"}
	checkOrder := func(showFilename bool, want []string) {
		t.Helper()
		entries, err := directoryEntries(root, showFilename)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, entry := range entries {
			names = append(names, entry.name)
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
	dialog := bookDialog{files: []fileEntry{
		{name: "..", directory: true},
		{name: "a.fb2", path: "a.fb2", author: "Able", title: "Standalone", format: "FB2"},
		{name: "b.epub", path: "b.epub", author: "Baker", title: "Later", format: "EPUB", seriesNumber: book.ParseSeriesNumber("10", true)},
		{name: "z.fb2", path: "z.fb2", author: "Zed", title: "Earlier", format: "FB2", seriesNumber: book.ParseSeriesNumber("2", false)},
	}, filesList: openList{selected: 3}}

	dialog.setFileView(false)
	if dialog.files[1].name != "z.fb2" || dialog.files[2].name != "b.epub" || dialog.files[3].name != "a.fb2" ||
		dialog.filesList.selected != 1 || !strings.HasPrefix(dialog.fileLine(1, 30), "2 · Zed · Earlier") {
		t.Fatalf("unexpected metadata view or selection: %+v, selected %d", dialog.files, dialog.filesList.selected)
	}
	dialog.setFileView(true)
	if dialog.files[1].name != "a.fb2" || dialog.files[2].name != "b.epub" || dialog.files[3].name != "z.fb2" ||
		dialog.filesList.selected != 3 || !strings.HasPrefix(dialog.fileLine(3, 30), "z.fb2") {
		t.Fatalf("unexpected filename view or selection: %+v, selected %d", dialog.files, dialog.filesList.selected)
	}
}

func TestRecentBookLineAlignsProgress(t *testing.T) {
	percent := 42.5
	recent := history.RecentBook{Author: "作者", Title: "Book Title", ProgressPercent: &percent}
	const width = 22
	title, dots, progress := recentBookColumns(recent, width)
	got := title + dots + progress
	if !strings.HasPrefix(title, "作者 · ") || dots == "" || strings.Trim(dots, ".") != "" ||
		progress != " 42.5%" || runewidth.StringWidth(got) != width {
		t.Fatalf("recent book line = %q, want author on the left and progress on the right in %d cells", got, width)
	}
}
