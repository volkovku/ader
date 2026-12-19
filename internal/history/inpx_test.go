package history

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ader/internal/book"
)

func journalBookID(value string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(value)))
}

func TestTC09_HistorySeparatesArchiveMembersAndLegacyEvents(t *testing.T) {
	dir := t.TempDir()
	journal := filepath.Join(dir, "history.jsonl")
	volume := filepath.Join(dir, "volume.zip")
	legacy := filepath.Join(dir, "legacy.fb2")
	firstLocation := book.Location{Path: volume, Member: "first.fb2"}
	secondLocation := book.Location{Path: volume, Member: "second.fb2"}

	legacyPath, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	legacyEvents := `{"type":"book_opened","book_id":"legacy-id","path":` + string(legacyPath) +
		`,"author":"Legacy Author","title":"Legacy Title"}` + "\n" +
		`{"type":"page_changed","book_id":"legacy-id","position":33,"position_row":1,"progress_percent":33.3}` + "\n"
	if err := os.WriteFile(journal, []byte(legacyEvents), 0600); err != nil {
		t.Fatal(err)
	}

	firstSession, position, err := openBook(journal, firstLocation, "First Author", "First Title")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { firstSession.Close() })
	firstID := journalBookID(volume + "\x00first.fb2")
	if position != (Position{}) || firstSession.bookID != firstID {
		t.Fatalf("new first member = position %+v, ID %q, want zero position and %q", position, firstSession.bookID, firstID)
	}
	if err := firstSession.SavePosition(Position{Offset: 100, Row: 2}, 10.5); err != nil {
		t.Fatal(err)
	}

	secondSession, position, err := openBook(journal, secondLocation, "Second Author", "Second Title")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { secondSession.Close() })
	secondID := journalBookID(volume + "\x00second.fb2")
	if position != (Position{}) || secondSession.bookID != secondID || secondSession.bookID == firstSession.bookID {
		t.Fatalf("new second member = position %+v, ID %q, want zero position and %q distinct from %q",
			position, secondSession.bookID, secondID, firstSession.bookID)
	}
	if err := secondSession.SavePosition(Position{Offset: 200, Row: 3}, 20.25); err != nil {
		t.Fatal(err)
	}

	reopenedFirst, position, err := openBook(journal, firstLocation, "First Author", "First Title")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reopenedFirst.Close() })
	if position != (Position{Offset: 100, Row: 2}) || reopenedFirst.bookID != firstID {
		t.Fatalf("reopened first member = position %+v, ID %q, want offset 100 row 2 and %q", position, reopenedFirst.bookID, firstID)
	}

	appendRawHistory(t, journal, strings.Repeat("?", journalSizeLimit))
	reopenedSecond, position, err := openBook(journal, secondLocation, "Second Author", "Second Title")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { reopenedSecond.Close() })
	if position != (Position{Offset: 200, Row: 3}) || reopenedSecond.bookID != secondID {
		t.Fatalf("reopened second member = position %+v, ID %q, want offset 200 row 3 and %q", position, reopenedSecond.bookID, secondID)
	}
	info, err := os.Stat(journal)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() >= journalSizeLimit {
		t.Fatalf("journal was not compacted: size %d", info.Size())
	}

	legacySession, position, err := openBook(journal, book.Location{Path: legacy}, "Legacy Author", "Legacy Title")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { legacySession.Close() })
	if legacySession.bookID != "legacy-id" || position != (Position{Offset: 33, Row: 1}) {
		t.Fatalf("legacy standalone reopen = ID %q, position %+v, want legacy-id and offset 33 row 1", legacySession.bookID, position)
	}
	firstAfter, position, err := openBook(journal, firstLocation, "First Author", "First Title")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { firstAfter.Close() })
	if firstAfter.bookID != firstID || position != (Position{Offset: 100, Row: 2}) {
		t.Fatalf("first member after compaction = ID %q, position %+v, want %q and offset 100 row 2", firstAfter.bookID, position, firstID)
	}
	secondAfter, position, err := openBook(journal, secondLocation, "Second Author", "Second Title")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { secondAfter.Close() })
	if secondAfter.bookID != secondID || position != (Position{Offset: 200, Row: 3}) {
		t.Fatalf("second member after compaction = ID %q, position %+v, want %q and offset 200 row 3", secondAfter.bookID, position, secondID)
	}

	recents, err := recentBooks(journal)
	if err != nil {
		t.Fatal(err)
	}
	if len(recents) != 3 {
		t.Fatalf("recents = %+v, want three distinct openings", recents)
	}
	want := []struct {
		path, member, author, title string
		progress                    float64
	}{
		{volume, "second.fb2", "Second Author", "Second Title", 20.25},
		{volume, "first.fb2", "First Author", "First Title", 10.5},
		{legacy, "", "Legacy Author", "Legacy Title", 33.3},
	}
	for i, item := range want {
		recent := recents[i]
		if recent.Path != item.path || recent.Member != item.member || recent.Author != item.author ||
			recent.Title != item.title || recent.ProgressPercent == nil || *recent.ProgressPercent != item.progress {
			t.Errorf("recent[%d] = %+v, want path %q member %q author %q title %q progress %v",
				i, recent, item.path, item.member, item.author, item.title, item.progress)
		}
		if recent.Path != "" && !filepath.IsAbs(recent.Path) {
			t.Errorf("recent[%d] path = %q, want absolute", i, recent.Path)
		}
	}
	startup, err := readStartup(journal, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := (Startup{BookPath: volume, BookMember: "second.fb2"}); startup != want {
		t.Fatalf("startup = %+v, want %+v", startup, want)
	}
}
