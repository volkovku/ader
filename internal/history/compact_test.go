package history

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	bookpkg "ader/internal/book"
)

func TestJournalCompactsAboveLimit(t *testing.T) {
	dir := t.TempDir()
	journal := filepath.Join(dir, "history.jsonl")
	firstPath := filepath.Join(dir, "first.fb2")
	secondPath := filepath.Join(dir, "second.epub")
	open := func(path, author, title string) (*Session, Position) {
		t.Helper()
		session, position, err := openBook(journal, bookpkg.Location{Path: path}, author, title)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { session.Close() })
		return session, position
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	first, _ := open(firstPath, "Old author", "Old title")
	check(first.SavePosition(Position{Offset: 10}, 5))
	second, _ := open(secondPath, "Second author", "Second title")
	check(second.SavePosition(Position{Offset: 22}, 11))
	latestFirst, _ := open(firstPath, "First author", "First title")
	show, hide := true, false
	check(recordEvent(journal, event{Type: fileViewChanged, ShowFilename: &hide}))
	check(recordEvent(journal, event{Type: fileViewChanged, ShowFilename: &show}))
	check(recordEvent(journal, event{Type: themeChanged, ThemeID: "darcula"}))

	latestTheme := event{Type: themeChanged, ThemeID: "nightfox"}
	nextLine, err := json.Marshal(latestTheme)
	check(err)
	info, err := os.Stat(journal)
	check(err)
	remaining := journalSizeLimit - int(info.Size()) - len(nextLine) - 1
	oldPosition := `{"type":"page_changed","book_id":"` + first.bookID + `","position":10}` + "\n"
	appendRawHistory(t, journal, strings.Repeat(oldPosition, (remaining-1)/len(oldPosition))+
		strings.Repeat("?", (remaining-1)%len(oldPosition))+"\n")
	check(recordEvent(journal, latestTheme))
	info, err = os.Stat(journal)
	check(err)
	if info.Size() != journalSizeLimit {
		t.Fatalf("compacted at the limit or wrote an unexpected size: %d", info.Size())
	}

	check(first.SavePosition(Position{Offset: 52}, 26))
	info, err = os.Stat(journal)
	check(err)
	if info.Size() >= journalSizeLimit {
		t.Fatalf("journal still above the limit: %d", info.Size())
	}

	raw, err := os.ReadFile(journal)
	check(err)
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(lines) != 6 {
		t.Fatalf("expected exactly six JSON lines, got %d", len(lines))
	}
	var openPaths []string
	positions := make(map[string]int)
	for _, line := range lines {
		var entry event
		check(json.Unmarshal([]byte(line), &entry))
		switch entry.Type {
		case bookOpened:
			openPaths = append(openPaths, entry.Path)
		case pageChanged:
			positions[entry.BookID] = *entry.Position
		}
	}
	if !reflect.DeepEqual(openPaths, []string{secondPath, firstPath}) ||
		!reflect.DeepEqual(positions, map[string]int{latestFirst.bookID: 52, second.bookID: 22}) {
		t.Fatalf("incorrect compacted state, opens %v, positions %v", openPaths, positions)
	}
	state, err := readStartup(journal, []string{"darcula", "nightfox"})
	check(err)
	if want := (Startup{BookPath: firstPath, ThemeID: "nightfox", ShowFilename: true}); state != want {
		t.Fatalf("startup = %+v, want %+v", state, want)
	}
	books, err := recentBooks(journal)
	check(err)
	if len(books) != 2 || books[0].Author != "First author" || books[0].Title != "First title" ||
		books[0].ProgressPercent == nil || *books[0].ProgressPercent != 26 ||
		books[1].Path != secondPath || books[1].ProgressPercent == nil || *books[1].ProgressPercent != 11 {
		t.Fatalf("unexpected recents after compaction: %+v", books)
	}

	// Sessions opened before compaction can still write to the new journal.
	errs := make(chan error, 2)
	go func() { errs <- first.SavePosition(Position{Offset: 58}, 29) }()
	go func() { errs <- second.SavePosition(Position{Offset: 64}, 32) }()
	check(<-errs)
	check(<-errs)
	if _, position := open(firstPath, "First author", "First title"); position != (Position{Offset: 58}) {
		t.Fatalf("reopened first book position = %+v, want 58", position)
	}
	if _, position := open(secondPath, "Second author", "Second title"); position != (Position{Offset: 64}) {
		t.Fatalf("reopened book position = %+v, want 64", position)
	}
}

func TestCompactionRetainsPositionsBeforeLatestOpen(t *testing.T) {
	dir := t.TempDir()
	journal := filepath.Join(dir, "history.jsonl")
	book := filepath.Join(dir, "book.fb2")
	session, _, err := openBook(journal, bookpkg.Location{Path: book}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	wantPosition := Position{Offset: 42, Row: 2}
	if err := session.SavePosition(wantPosition, 15); err != nil {
		t.Fatal(err)
	}
	appendRawHistory(t, journal, strings.Repeat("?", journalSizeLimit))

	reopened, position, err := openBook(journal, bookpkg.Location{Path: book}, "Author", "Title")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if position != wantPosition || reopened.bookID != session.bookID {
		t.Fatalf("after reopening and compacting, got position %+v and ID %q", position, reopened.bookID)
	}
	entries := make([]event, 0, 2)
	if err := readHistory(journal, func(entry event) { entries = append(entries, entry) }); err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].Type != pageChanged || entries[1].Type != bookOpened ||
		entries[0].PositionRow != wantPosition.Row || entries[1].Author == nil || *entries[1].Author != "Author" {
		t.Fatalf("unexpected compacted events: %+v", entries)
	}
}
