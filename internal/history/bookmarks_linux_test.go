package history_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"ader/internal/book"
	"ader/internal/history"

	"golang.org/x/sys/unix"
)

func TestBookmarkShortAppend(t *testing.T) {
	const child = "ADER_TEST_SHORT_BOOKMARK_APPEND"
	if os.Getenv(child) != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestBookmarkShortAppend$")
		cmd.Env = append(os.Environ(), child+"=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("short write child: %v\n%s", err, out)
		}
		return
	}

	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	location := book.Location{Path: filepath.Join(dir, "book.fb2")}
	session, _, err := history.OpenBook(location, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	size := func() int64 {
		t.Helper()
		info, err := os.Stat(filepath.Join(dir, "ader", "history.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		return info.Size()
	}
	before := size()
	old := history.Bookmark{Start: 1, End: 5}
	if err := session.AddBookmark(old); err != nil {
		t.Fatal(err)
	}

	// Both ranges have single-digit endpoints. Permit the next JSON object
	// to fit, but fail the write of the final newline in this child only.
	saved := size()
	var limit unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_FSIZE, &limit); err != nil {
		t.Fatal(err)
	}
	limit.Cur = uint64(saved + (saved - before) - 1)
	if err := unix.Setrlimit(unix.RLIMIT_FSIZE, &limit); err != nil {
		t.Fatal(err)
	}
	if err := session.AddBookmark(history.Bookmark{Start: 2, End: 6}); err == nil {
		t.Fatal("expected a short write")
	}
	marks, err := session.Bookmarks()
	if err != nil || !slices.Equal(marks, []history.Bookmark{old}) || size() != saved {
		t.Fatalf("after failed append: marks = %v, error = %v, size = %d, want %d", marks, err, size(), saved)
	}
}
