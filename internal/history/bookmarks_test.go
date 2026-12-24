package history_test

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"ader/internal/book"
	"ader/internal/history"
)

func TestBookmarkJournal(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	t.Setenv("HOME", dir)
	t.Setenv("LOCALAPPDATA", dir)
	volume := filepath.Join(dir, "books.zip")
	journal := filepath.Join(dir, "ader", "history.jsonl")
	if runtime.GOOS == "darwin" {
		journal = filepath.Join(dir, "Library", "Application Support", "ader", "history.jsonl")
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	open := func(path, member string) *history.Session {
		t.Helper()
		s, _, err := history.OpenBook(book.Location{Path: path, Member: member}, "", "")
		check(err)
		t.Cleanup(func() { s.Close() })
		return s
	}
	expect := func(s *history.Session, want ...history.Bookmark) {
		t.Helper()
		got, err := s.Bookmarks()
		check(err)
		if !slices.Equal(got, want) {
			t.Fatalf("active marks = %v, want %v", got, want)
		}
	}
	extend := func(text string) {
		t.Helper()
		f, err := os.OpenFile(journal, os.O_APPEND|os.O_WRONLY, 0600)
		check(err)
		_, err = f.WriteString(text)
		check(err)
		check(f.Close())
	}
	force := func() { extend(strings.Repeat("?", 1000000)) }
	s := open(volume, "first.fb2")
	other := open(volume, "second.fb2")
	third := open(filepath.Join(dir, "other.fb2"), "")
	a := history.Bookmark{Start: 1, End: 6}
	b := history.Bookmark{Start: 8, End: 14}
	c := history.Bookmark{Start: 12, End: 16}
	d := history.Bookmark{Start: 4, End: 12}
	e := history.Bookmark{Start: 5, End: 7}
	check(other.AddBookmark(a))
	check(third.AddBookmark(b))
	for _, mark := range []history.Bookmark{b, a, a, c, b, c} {
		check(s.AddBookmark(mark))
	}
	expect(s, a, c)
	check(s.AddBookmark(b))
	expect(s, a, b)
	force()
	check(s.AddBookmark(d))
	check(s.AddBookmark(c))
	expect(s, d, c)
	check(s.AddBookmark(e))
	force()
	check(s.DeleteBookmark(e))
	expect(open(volume, "first.fb2"), c)
	check(s.AddBookmark(a))
	force()
	check(s.AddBookmark(d))
	check(s.DeleteBookmark(d))
	expect(open(volume, "first.fb2"), c)
	expect(other, a)
	expect(third, b)
	if err := s.AddBookmark(history.Bookmark{Start: -1, End: 1}); err == nil {
		t.Fatal("accepted negative range")
	}
	check(s.Close())
	if err := s.DeleteBookmark(c); err == nil {
		t.Fatal("closed session deleted a range")
	}
	expect(open(volume, "first.fb2"), c)

	path := filepath.Join(dir, "damaged.fb2")
	extend(fmt.Sprintf(`{"type":"book_opened","book_id":"known","path":%q}
{"type":"bookmark_added","book_id":"known","bookmark":{"end":9}}
{"type":"bookmark_added","book_id":"known","bookmark":{"start":-1,"end":10}}
{"type":"bookmark_added","book_id":"known","bookmark":{"start":1,"end":1}}
{"type":"bookmark_added","book_id":"known","bookmark":{"start":1,"end":4}}
{"type":"bookmark_deleted","book_id":"known","bookmark":{"start":1,`, path))
	damaged := open(path, "")
	check(damaged.AddBookmark(c))
	expect(open(path, ""), history.Bookmark{Start: 1, End: 4}, c)
}
