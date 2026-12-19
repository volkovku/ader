package history

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	bookpkg "ader/internal/book"
)

func TestBookHistory(t *testing.T) {
	dir := t.TempDir()
	journal := filepath.Join(dir, "ader", "history.jsonl")
	book := filepath.Join(dir, "Книга.fb2")
	otherBook := filepath.Join(dir, "other.fb2")
	const author, title = "Автор", "Название"

	first, position, err := openBook(journal, bookpkg.Location{Path: book}, author, title)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { first.Close() })
	if position != (Position{Offset: 0}) {
		t.Fatalf("new book position = %+v, want 0", position)
	}
	if err := first.SavePosition(Position{Offset: 123}, 12.34); err != nil {
		t.Fatal(err)
	}
	other, position, err := openBook(journal, bookpkg.Location{Path: otherBook}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Close() })
	if position != (Position{Offset: 0}) || other.bookID == first.bookID {
		t.Fatalf("second book has position %+v and ID %q", position, other.bookID)
	}
	if err := other.SavePosition(Position{Offset: 456}, 45.6); err != nil {
		t.Fatal(err)
	}
	reopened, position, err := openBook(journal, bookpkg.Location{Path: book}, author, title)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reopened.Close() })
	if position != (Position{Offset: 123}) || reopened.bookID != first.bookID {
		t.Fatalf("reopened book has position %+v and ID %q, want 123 and %q", position, reopened.bookID, first.bookID)
	}
	if err := reopened.SavePosition(Position{Offset: 0}, 0); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(journal)
	if err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(strings.NewReader(string(data)))
	var entries []event
	for lines.Scan() {
		var entry event
		if err := json.Unmarshal(lines.Bytes(), &entry); err != nil {
			t.Fatal(err)
		}
		entries = append(entries, entry)
	}
	if len(entries) != 6 {
		t.Fatalf("unexpected events: %+v", entries)
	}
	opened := entries[0]
	if opened.Type != bookOpened || opened.Path != book || opened.Author == nil || *opened.Author != author ||
		opened.Title == nil || *opened.Title != title {
		t.Fatalf("unexpected open event: %+v", opened)
	}
	for _, tc := range []struct {
		entry    event
		position int
		progress float64
	}{{entries[1], 123, 12.34}, {entries[5], 0, 0}} {
		if tc.entry.Type != pageChanged || tc.entry.Position == nil || *tc.entry.Position != tc.position ||
			tc.entry.ProgressPercent == nil || *tc.entry.ProgressPercent != tc.progress {
			t.Fatalf("unexpected navigation event: %+v", tc.entry)
		}
	}
	recents, err := recentBooks(journal)
	if err != nil {
		t.Fatal(err)
	}
	if len(recents) != 2 || recents[0].Path != book || recents[1].Path != otherBook {
		t.Fatalf("recent books are out of order or duplicated: %+v", recents)
	}
	if recents[0].Author != author || recents[0].Title != title || recents[0].ProgressPercent == nil ||
		*recents[0].ProgressPercent != 0 || recents[1].ProgressPercent == nil || *recents[1].ProgressPercent != 45.6 {
		t.Fatalf("recent books have incorrect metadata or progress: %+v", recents)
	}
	if err := reopened.SavePosition(Position{Offset: 0}, 100); err != nil {
		t.Fatal(err)
	}
	recents, err = recentBooks(journal)
	if err != nil {
		t.Fatal(err)
	}
	if progress := recents[0].ProgressPercent; progress == nil || *progress != 100 {
		t.Fatalf("lost completion at zero offset: %+v", recents[0])
	}
}

func TestBookHistoryRecoversAfterInterruptedWrite(t *testing.T) {
	dir := t.TempDir()
	journal := filepath.Join(dir, "history.jsonl")
	book := filepath.Join(dir, "book.fb2")
	session, _, err := openBook(journal, bookpkg.Location{Path: book}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	appendRawHistory(t, journal, `{"type":"page_changed","position":`)
	if err := session.SavePosition(Position{Offset: 42}, 10); err != nil {
		t.Fatal(err)
	}
	reopened, position, err := openBook(journal, bookpkg.Location{Path: book}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reopened.Close() })
	if position != (Position{Offset: 42}) {
		t.Fatalf("position after interrupted write = %+v, want offset 42", position)
	}
}

func TestReplayHistoryWithoutMetadataOrProgress(t *testing.T) {
	dir := t.TempDir()
	journal := filepath.Join(dir, "history.jsonl")
	book := filepath.Join(dir, "book.fb2")
	path, err := json.Marshal(book)
	if err != nil {
		t.Fatal(err)
	}
	olderEvents := `{"type":"book_opened","book_id":"old","path":` + string(path) + "}\n" +
		`{"type":"page_changed","book_id":"old","position":42}` + "\n"
	if err := os.WriteFile(journal, []byte(olderEvents), 0600); err != nil {
		t.Fatal(err)
	}
	session, position, err := openBook(journal, bookpkg.Location{Path: book}, "Author", "Title")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	if session.bookID != "old" || position != (Position{Offset: 42}) {
		t.Fatalf("restored ID and position = %q, %+v, want old and offset 42", session.bookID, position)
	}
}

func TestReplaySkipsDamagedRecords(t *testing.T) {
	dir := t.TempDir()
	journal := filepath.Join(dir, "history.jsonl")
	book := filepath.Join(dir, "book.fb2")
	path, err := json.Marshal(book)
	if err != nil {
		t.Fatal(err)
	}
	data := strings.Join([]string{
		`{broken JSON}`,
		`{"type":"book_opened","book_id":"book","path":` + string(path) + "}",
		`{"type":"page_changed","book_id":"book","position":10}`,
		`{"type":"page_changed","book_id":"book","position":`,
		`{"type":"page_changed","book_id":"book","position":50,"progress_percent":25}`,
		`{"type":"page_changed","book_id":"book","position":-1}`,
		`{"type":"page_changed","book_id":"book"}`,
		`{"type":"page_changed","book_id":"book","position":"invalid"}`,
		`{"type":"page_changed","book_id":"book","position":90,"progress_percent":105}`,
		`{"type":"page_changed","book_id":"book","position":95,"progress_percent":-1}`,
		`{"type":"book_opened","book_id":"  ","path":` + string(path) + "}",
		`{"type":"page_changed","book_id":"book","position":99,"extra":"` + "\xff" + `"}`,
		`{"type":"page_changed","book_id":"book","position":100`,
	}, "\n")
	if err := os.WriteFile(journal, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	session, position, err := openBook(journal, bookpkg.Location{Path: book}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	if session.bookID != "book" || position != (Position{Offset: 50}) {
		t.Fatalf("restored ID and position = %q, %+v, want book and offset 50", session.bookID, position)
	}
}

func TestLastBookPath(t *testing.T) {
	dir := t.TempDir()
	journal := filepath.Join(dir, "history.jsonl")
	if state, err := readStartup(journal, nil); err != nil || state != (Startup{}) {
		t.Fatalf("missing journal returned %+v and error %v", state, err)
	}
	first, _, err := openBook(journal, bookpkg.Location{Path: filepath.Join(dir, "first.fb2")}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { first.Close() })
	want := filepath.Join(dir, "second.fb2")
	second, _, err := openBook(journal, bookpkg.Location{Path: want}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { second.Close() })

	// A page turn in another session does not change the last opened book.
	if err := first.SavePosition(Position{Offset: 10}, 5); err != nil {
		t.Fatal(err)
	}
	appendRawHistory(t, journal, `{"type":"book_opened","book_id":"damaged","path":"relative.fb2"}`+"\n"+
		`{"type":"book_opened","path":`)
	if state, err := readStartup(journal, nil); err != nil || state.BookPath != want {
		t.Fatalf("last book path = %q, error = %v, want %q", state.BookPath, err, want)
	}
}

func TestRestoreConfirmedTheme(t *testing.T) {
	dir := t.TempDir()
	journal := filepath.Join(dir, "ader", "history.jsonl")
	available := []string{"darcula", "kanagawa-wave"}
	if err := recordEvent(journal, event{Type: themeChanged, ThemeID: "darcula"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(journal)
	if err != nil {
		t.Fatal(err)
	}
	if want := "{\"type\":\"theme_changed\",\"theme_id\":\"darcula\"}\n"; string(data) != want {
		t.Fatalf("theme event = %q, want %q", data, want)
	}
	if state, err := readStartup(journal, available); err != nil || state != (Startup{ThemeID: "darcula"}) {
		t.Fatalf("startup with only theme history = %+v, error = %v", state, err)
	}

	book := filepath.Join(dir, "book.fb2")
	session, _, err := openBook(journal, bookpkg.Location{Path: book}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	if err := recordEvent(journal, event{Type: themeChanged, ThemeID: "kanagawa-wave"}); err != nil {
		t.Fatal(err)
	}
	if err := session.SavePosition(Position{Offset: 42}, 20); err != nil {
		t.Fatal(err)
	}
	appendRawHistory(t, journal, `{"type":"theme_changed","theme_id":"unsupported"}`+"\n"+
		`{"type":"theme_changed","theme_id":`)
	want := Startup{BookPath: book, ThemeID: "kanagawa-wave"}
	if state, err := readStartup(journal, available); err != nil || state != want {
		t.Fatalf("startup with mixed history = %+v, error = %v, want %+v", state, err, want)
	}
}

func appendRawHistory(t *testing.T, journal, contents string) {
	t.Helper()
	file, err := os.OpenFile(journal, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.WriteString(contents); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreFileView(t *testing.T) {
	journal := filepath.Join(t.TempDir(), "history.jsonl")
	if state, err := readStartup(journal, nil); err != nil || state.ShowFilename {
		t.Fatalf("empty history should default to the metadata view: %+v, %v", state, err)
	}
	for _, show := range []bool{true, false} {
		if err := recordEvent(journal, event{Type: fileViewChanged, ShowFilename: &show}); err != nil {
			t.Fatal(err)
		}
		if err := recordEvent(journal, event{Type: fileViewChanged}); err != nil {
			t.Fatal(err)
		}
		if state, err := readStartup(journal, nil); err != nil || state.ShowFilename != show {
			t.Fatalf("saved filename mode %t, restored %+v, error = %v", show, state, err)
		}
	}
}
