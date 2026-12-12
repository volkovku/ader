package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ader/internal/history"
	"github.com/mattn/go-runewidth"
)

func TestBookDialogTabs(t *testing.T) {
	for _, tc := range []struct {
		hasBook, hasRecents bool
		want                []bookTab
	}{
		{false, false, []bookTab{filesTab}},
		{false, true, []bookTab{recentsTab, filesTab}},
		{true, false, []bookTab{chaptersTab, filesTab}},
		{true, true, []bookTab{chaptersTab, recentsTab, filesTab}},
	} {
		tabs := availableBookTabs(tc.hasBook, tc.hasRecents)
		if !slices.Equal(tabs, tc.want) {
			t.Fatalf("tabs with book=%t, recents=%t: got %v, want %v", tc.hasBook, tc.hasRecents, tabs, tc.want)
		}
		dialog := bookDialog{tabs: tabs, tab: tabs[0]}
		dialog.switchTab(-1)
		if dialog.tab != filesTab {
			t.Fatalf("moving left from %v selected %v, want files", tabs[0], dialog.tab)
		}
		dialog.switchTab(1)
		if dialog.tab != tabs[0] {
			t.Fatalf("moving right from files selected %v, want %v", dialog.tab, tabs[0])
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
	entries, err := directoryEntries(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []fileEntry{
		{name: "..", path: filepath.Dir(root), directory: true},
		{name: "Library", path: filepath.Join(root, "Library"), directory: true},
		{name: "A.FB2", path: filepath.Join(root, "A.FB2")},
		{name: "B.zip", path: filepath.Join(root, "B.zip")},
		{name: "D.EPUB", path: filepath.Join(root, "D.EPUB")},
	}
	if !slices.Equal(entries, want) {
		t.Fatalf("directory entries = %+v, want %+v", entries, want)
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
