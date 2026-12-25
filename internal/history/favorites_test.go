package history

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ader/internal/book"
)

func TestFavoritesJournal(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("HOME", state)
	t.Setenv("LOCALAPPDATA", state)
	root := t.TempDir()
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(root, "story.fb2")
	check(os.WriteFile(file, []byte("story"), 0600))
	for _, path := range []string{"", "relative", file, filepath.Join(root, "missing"), root + "\x00", root + "\xff"} {
		if added, err := AddFavorite(path); added || err == nil {
			t.Fatalf("invalid path accepted %q", path)
		}
	}
	s, _, err := OpenBook(book.Location{Path: file}, "Ada", "Story")
	check(err)
	check(s.SavePosition(Position{Offset: 3}, 33))
	check(SaveTheme("darcula"))
	check(SaveFileView(true))
	for _, path := range []string{root + "/.", alias, other} {
		added, err := AddFavorite(path)
		check(err)
		if !added {
			t.Fatalf("missing addition %s", path)
		}
	}
	if added, err := AddFavorite(root); added || err != nil {
		t.Fatal("duplicate saved")
	}
	check(RemoveFavorite(other))
	journal, err := historyPath()
	check(err)
	appendRawHistory(t, journal, strings.Repeat("x", journalSizeLimit)+"\n")
	check(RemoveFavorite(alias))
	paths, err := Favorites()
	check(err)
	if !slices.Equal(paths, []string{root}) {
		t.Fatalf("after compaction %v", paths)
	}
	if info, err := os.Stat(journal); err != nil || info.Size() >= journalSizeLimit {
		t.Fatal("journal did not compact")
	}
	check(s.Close())
	s, pos, err := OpenBook(book.Location{Path: file}, "Ada", "Story")
	check(err)
	defer s.Close()
	startup, err := ReadStartup([]string{"darcula"})
	check(err)
	if startup.BookPath != file || startup.ThemeID != "darcula" || !startup.ShowFilename || pos.Offset != 3 {
		t.Fatal("lost prior history")
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != "story" {
		t.Fatal("changed original file")
	}
}
