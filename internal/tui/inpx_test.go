package tui

import (
	"archive/zip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ader/internal/book"
	"ader/internal/bookfile"
	"ader/internal/history"
	"ader/internal/library"
)

type tuiZipEntry struct {
	name   string
	data   []byte
	stored bool
}

func writeTUIZipFile(t *testing.T, path string, entries ...tuiZipEntry) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	for _, entry := range entries {
		method := uint16(zip.Deflate)
		if entry.stored {
			method = zip.Store
		}
		writer, err := archive.CreateHeader(&zip.FileHeader{Name: entry.name, Method: method})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write(entry.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func tuiINPXRow(fields ...string) string {
	return strings.Join(fields, "\x04")
}

func tuiFB2(title, author, text string) []byte {
	return []byte(`<FictionBook><description><title-info><author><nickname>` + author + `</nickname></author>` +
		`<book-title>` + title + `</book-title></title-info></description>` +
		`<body><section><p>` + text + `</p></section></body></FictionBook>`)
}

func tuiEntryIndex(t *testing.T, entries []library.Entry, title string) int {
	t.Helper()
	for index, entry := range entries {
		if entry.Metadata.Title == title {
			return index
		}
	}
	t.Fatalf("entry with catalog title %q not found in %+v", title, entries)
	return -1
}

func queuedLibrarySearchResult(t *testing.T, screen *LibrarySearchPresenter) LibrarySearchResult {
	t.Helper()
	callbacks := make(chan func(), 1)
	screen.ScheduleSearch(func(apply func()) { callbacks <- apply })
	if !screen.Pending || screen.ResultCount() != 0 || len(screen.Results.Books) != 0 ||
		len(screen.Results.Names) != 0 || screen.Results.Err != nil {
		t.Fatalf("queued search before completion: pending=%t results=%+v count=%d",
			screen.Pending, screen.Results, screen.ResultCount())
	}
	apply := receiveLibraryScreenEvent(t, callbacks)
	if !screen.Pending || len(screen.Results.Books) != 0 || len(screen.Results.Names) != 0 || screen.Results.Err != nil {
		t.Fatalf("search published before queued completion: pending=%t results=%+v", screen.Pending, screen.Results)
	}
	apply()
	if screen.Pending {
		t.Fatal("queued search completion left screen pending")
	}
	return screen.Results
}

func TestTC10_LibraryScreenINPXWarningOpenRecentsAndResume(t *testing.T) {
	isolateLibraryScreenHistory(t)
	root := t.TempDir()
	volume := filepath.Join(root, "shared.zip")
	writeTUIZipFile(t, volume,
		tuiZipEntry{name: "first.fb2", data: tuiFB2("Книга Первая", "Автор Один", "Текст первой книги")},
		tuiZipEntry{name: "second.fb2", data: tuiFB2("Книга Вторая", "Автор Два", "Текст второй книги")},
	)
	writeTUIZipFile(t, filepath.Join(root, "catalog.inpx"),
		tuiZipEntry{name: "structure.info", data: []byte("AUTHOR;TITLE;FILE;EXT;FOLDER;DEL")},
		tuiZipEntry{name: "catalog.inp", data: []byte(strings.Join([]string{
			tuiINPXRow("Автор Один", "Книга Каталожная Первая", "first", "fb2", "shared.zip", "0"),
			tuiINPXRow("Автор Два", "Книга Каталожная Вторая", "second", "fb2", "shared.zip", "0"),
			tuiINPXRow("Автор Три", "Книга Пропавшая", "missing", "fb2", "shared.zip", "0"),
			tuiINPXRow("Плохой Автор", "Испорченная строка", "bad", "fb2", "shared.zip", "-1"),
		}, "\n"))},
	)
	if err := os.WriteFile(filepath.Join(root, "broken.inpx"), []byte("not a zip file"), 0600); err != nil {
		t.Fatal(err)
	}

	dir, err := library.NewDirectory(root)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	const warningTitle = "[!] [Books] 3 INPX: 1 files, 1 rows skipped"
	const emptyWarningTitle = "[!] [Books] INPX: 1 files, 1 rows skipped"
	const roomyTitleCells = 80
	screen := &LibrarySearchPresenter{Source: dir, Mode: LibrarySearchAll, Order: LibraryDefaultOrder, Query: "книга"}
	t.Cleanup(screen.CancelSearch)
	result := queuedLibrarySearchResult(t, screen)
	gotTitle := LibraryResultsTitle(screen, roomyTitleCells)
	if result.Err != nil {
		t.Fatalf("search through screen source: %v", result.Err)
	}
	if len(result.Books) != 3 {
		t.Fatalf("search results = %+v, want three usable catalog entries", result.Books)
	}
	for _, want := range []struct{ title, label string }{
		{"Книга Каталожная Первая", "Автор Один. Книга Каталожная Первая"},
		{"Книга Каталожная Вторая", "Автор Два. Книга Каталожная Вторая"},
	} {
		index := tuiEntryIndex(t, result.Books, want.title)
		if got := LibraryResultLabel(result.Books[index]); got != want.label {
			t.Errorf("rendered Unicode metadata label = %q, want %q", got, want.label)
		}
	}
	status := dir.Status()
	if !status.Indexed || !status.INPX || status.BookCount != 3 || status.SkippedINPXFiles != 1 || status.SkippedINPXRows != 1 {
		t.Fatalf("directory status = %+v, want one broken companion file and one malformed row", status)
	}
	if result.Status != status {
		t.Fatalf("search result status = %+v, want captured source status %+v", result.Status, status)
	}
	if gotTitle != warningTitle {
		t.Fatalf("results title = %q, want %q", gotTitle, warningTitle)
	}
	if got := LibraryResultsTitle(&LibrarySearchPresenter{Mode: LibrarySearchAll, Results: LibrarySearchResult{Books: result.Books, Total: result.Total}}, roomyTitleCells); got != "[Books] 3" {
		t.Errorf("results title without warnings = %q, want [Books] 3", got)
	}
	t.Run("narrow results title omits full limit notice", func(t *testing.T) {
		atLimit := &LibrarySearchPresenter{
			Mode:    LibrarySearchAuthors,
			Results: LibrarySearchResult{Names: make([]string, library.SearchResultLimit)},
		}
		const narrowCells = len("[Authors] Limit: 500") - 1
		if got := LibraryResultsTitle(atLimit, narrowCells); got != "[Authors]" {
			t.Fatalf("narrow results title = %q, want [Authors] with the full limit notice omitted", got)
		}
		atLimit.Results.Status = status
		got := LibraryResultsTitle(atLimit, narrowCells)
		if strings.Contains(got, "Limit") || !strings.HasPrefix(got, "[!] [Authors]") {
			t.Errorf("narrow warned results title = %q, want warning prefix without a partial limit notice", got)
		}
	})
	if screen.ResultCount() != len(result.Books) || screen.Results.Err != nil {
		t.Fatalf("warning changed selectable result count: count=%d err=%v", screen.ResultCount(), screen.Results.Err)
	}
	for index := range result.Books {
		screen.Selection.Selected = index
		entry, ok := screen.SelectedBook()
		if !ok || entry.ID != result.Books[index].ID {
			t.Fatalf("selected book %d = %v (%t), want %v", index, entry.ID, ok, result.Books[index].ID)
		}
	}

	emptyScreen := &LibrarySearchPresenter{Source: dir, Mode: LibrarySearchAll, Order: LibraryDefaultOrder, Query: "нет такого слова"}
	t.Cleanup(emptyScreen.CancelSearch)
	emptyResult := queuedLibrarySearchResult(t, emptyScreen)
	if emptyResult.Err != nil || len(emptyResult.Books) != 0 {
		t.Fatalf("no-match search = %+v, %v, want no books and nil error", emptyResult.Books, emptyResult.Err)
	}
	if emptyResult.Status != status {
		t.Fatalf("no-match result status = %+v, want warnings %+v", emptyResult.Status, status)
	}
	if got := LibraryResultsTitle(emptyScreen, roomyTitleCells); got != emptyWarningTitle {
		t.Errorf("no-match results title = %q, want %q", got, emptyWarningTitle)
	}
	if emptyScreen.ResultCount() != 0 {
		t.Errorf("no-match result count = %d, want 0", emptyScreen.ResultCount())
	}

	t.Run("stale queued completion cannot overwrite newer warning", func(t *testing.T) {
		staleRoot := t.TempDir()
		writeTUIZipFile(t, filepath.Join(staleRoot, "catalog.inpx"),
			tuiZipEntry{name: "structure.info", data: []byte("AUTHOR;TITLE;FILE;EXT;FOLDER")},
			tuiZipEntry{name: "catalog.inp", data: []byte(strings.Join([]string{
				tuiINPXRow("Автор", "Книга Один", "one", "fb2", "vol.zip"),
				tuiINPXRow("Malformed row", "missing locator"),
			}, "\n"))},
		)
		if err := os.WriteFile(filepath.Join(staleRoot, "broken-a.inpx"), []byte("not a zip"), 0600); err != nil {
			t.Fatal(err)
		}
		staleDir, err := library.NewDirectory(staleRoot)
		if err != nil {
			t.Fatal(err)
		}
		staleScreen := &LibrarySearchPresenter{Source: staleDir, Mode: LibrarySearchAll, Order: LibraryDefaultOrder, Query: "Книга"}
		t.Cleanup(staleScreen.CancelSearch)
		oldCallbacks := make(chan func(), 1)
		staleScreen.ScheduleSearch(func(apply func()) { oldCallbacks <- apply })
		oldApply := receiveLibraryScreenEvent(t, oldCallbacks)

		if err := os.WriteFile(filepath.Join(staleRoot, "broken-b.inpx"), []byte("also not a zip"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := staleDir.Reindex(ctx); err != nil {
			t.Fatal(err)
		}
		currentStatus := staleDir.Status()
		if currentStatus.SkippedINPXFiles != 2 || currentStatus.SkippedINPXRows != 1 {
			t.Fatalf("current directory status = %+v, want two skipped files and one skipped row", currentStatus)
		}
		const currentWarningTitle = "[!] [Books] 1 INPX: 2 files, 1 rows skipped"
		newCallbacks := make(chan func(), 1)
		staleScreen.ScheduleSearch(func(apply func()) { newCallbacks <- apply })
		newApply := receiveLibraryScreenEvent(t, newCallbacks)
		newApply()
		if got := LibraryResultsTitle(staleScreen, roomyTitleCells); got != currentWarningTitle {
			t.Fatalf("current results title = %q, want %q", got, currentWarningTitle)
		}
		if staleScreen.Results.Status != currentStatus {
			t.Fatalf("current results status = %+v, want %+v", staleScreen.Results.Status, currentStatus)
		}

		oldApply()
		if got := LibraryResultsTitle(staleScreen, roomyTitleCells); got != currentWarningTitle {
			t.Fatalf("stale queued completion overwrote title = %q, want %q", got, currentWarningTitle)
		}
		if staleScreen.Results.Status != currentStatus {
			t.Fatalf("stale queued completion overwrote status = %+v, want %+v", staleScreen.Results.Status, currentStatus)
		}
	})

	r := AppPresenter{opener: bookDialog{BookLibrariesPresenter: LibrariesPresenter{Libraries: []library.RegistryEntry{{Name: "Lib", Path: root}}},
		Active: true, Tab: LibrariesTab, Tabs: []BookTab{FilesTab, LibrariesTab},
	}}
	t.Cleanup(func() {
		if r.session != nil {
			r.session.Close()
		}
	})

	firstIndex := tuiEntryIndex(t, result.Books, "Книга Каталожная Первая")
	screen = &LibrarySearchPresenter{
		Source: dir, Entry: library.RegistryEntry{Name: "Lib", Path: root},
		Mode: LibrarySearchAll, Order: LibraryDefaultOrder, Query: "книга", Results: result,
		Selection: OpenList{Selected: firstIndex},
	}
	r.libraryScreen = screen
	g := newLibraryScreenGUI(t)
	activateLibraryBookFromMenu(t, &r, g)
	if r.libraryScreen != nil || r.opener.Active || !r.Loaded || r.bookPath != volume ||
		!strings.Contains(r.bookLabel, "Книга Первая") || r.session == nil {
		t.Fatalf("opening first result left screen=%+v dialog=%+v loaded=%t path=%q label=%q",
			r.libraryScreen, r.opener, r.Loaded, r.bookPath, r.bookLabel)
	}
	firstPosition := history.Position{Offset: 11, Row: 1}
	if err := r.session.SavePosition(firstPosition, 25); err != nil {
		t.Fatal(err)
	}

	secondIndex := tuiEntryIndex(t, result.Books, "Книга Каталожная Вторая")
	screen = &LibrarySearchPresenter{
		Source: dir, Entry: library.RegistryEntry{Name: "Lib", Path: root},
		Mode: LibrarySearchAll, Order: LibraryDefaultOrder, Query: "книга", Results: result,
		Selection: OpenList{Selected: secondIndex},
	}
	r.libraryScreen = screen
	r.opener.Active = true
	r.opener.Tab = LibrariesTab
	g = newLibraryScreenGUI(t)
	activateLibraryBookFromMenu(t, &r, g)
	if r.bookPath != volume || !strings.Contains(r.bookLabel, "Книга Вторая") || r.session == nil {
		t.Fatalf("opening second result left loaded=%t path=%q label=%q", r.Loaded, r.bookPath, r.bookLabel)
	}
	secondPosition := history.Position{Offset: 22, Row: 2}
	if err := r.session.SavePosition(secondPosition, 62.5); err != nil {
		t.Fatal(err)
	}

	recents, err := history.Recents()
	if err != nil {
		t.Fatal(err)
	}
	if len(recents) != 2 {
		t.Fatalf("recents = %+v, want two member openings", recents)
	}
	wantRecents := []struct {
		member, title, author string
		progress              float64
	}{
		{"second.fb2", "Книга Вторая", "Автор Два", 62.5},
		{"first.fb2", "Книга Первая", "Автор Один", 25},
	}
	for i, want := range wantRecents {
		recent := recents[i]
		if recent.Path != volume || recent.Member != want.member || recent.Title != want.title ||
			recent.Author != want.author || recent.ProgressPercent == nil || *recent.ProgressPercent != want.progress {
			t.Errorf("recent[%d] = %+v, want path %q member %q title %q author %q progress %v",
				i, recent, volume, want.member, want.title, want.author, want.progress)
		}
	}

	startup, err := history.ReadStartup(nil)
	if err != nil {
		t.Fatal(err)
	}
	if startup.BookPath != volume || startup.BookMember != "second.fb2" {
		t.Fatalf("startup = %+v, want volume %q member second.fb2", startup, volume)
	}
	resumed := AppPresenter{}
	if err := resumed.loadBook(book.Location{Path: startup.BookPath, Member: startup.BookMember}); err != nil {
		t.Fatal(err)
	}
	if resumed.session != nil {
		t.Cleanup(func() { resumed.session.Close() })
	}
	if resumed.bookPath != volume || !strings.Contains(resumed.bookLabel, "Книга Вторая") || resumed.Position != secondPosition {
		t.Fatalf("startup resume = path %q label %q position %+v, want second member position %+v",
			resumed.bookPath, resumed.bookLabel, resumed.Position, secondPosition)
	}

	firstRecentIndex := -1
	for index, recent := range recents {
		if recent.Member == "first.fb2" {
			firstRecentIndex = index
			break
		}
	}
	if firstRecentIndex < 0 {
		t.Fatalf("first member missing from recents: %+v", recents)
	}
	r.opener = bookDialog{BookRecentsPresenter: RecentsPresenter{Recents: recents, RecentsList: OpenList{Selected: firstRecentIndex}},
		Active: true, Tab: RecentsTab, Tabs: []BookTab{RecentsTab, FilesTab},
	}
	g = newLibraryScreenGUI(t)
	if err := terminalForTest(&r).selectBook(g); err != nil {
		t.Fatal(err)
	}
	if r.bookPath != volume || !strings.Contains(r.bookLabel, "Книга Первая") || r.Position != firstPosition {
		t.Fatalf("reopening first member from Recents = path %q label %q position %+v, want first member position %+v",
			r.bookPath, r.bookLabel, r.Position, firstPosition)
	}
	afterRecents, err := history.Recents()
	if err != nil {
		t.Fatal(err)
	}
	if len(afterRecents) != 2 {
		t.Fatalf("recents after reopening first = %+v, want two entries", afterRecents)
	}
	for _, recent := range afterRecents {
		switch recent.Member {
		case "first.fb2":
			if recent.ProgressPercent == nil || *recent.ProgressPercent != 25 {
				t.Errorf("first member progress after reopen = %+v, want 25", recent.ProgressPercent)
			}
		case "second.fb2":
			if recent.ProgressPercent == nil || *recent.ProgressPercent != 62.5 {
				t.Errorf("second member progress after reopen = %+v, want 62.5", recent.ProgressPercent)
			}
		default:
			t.Errorf("unexpected recent after reopen: %+v", recent)
		}
	}

	missingIndex := tuiEntryIndex(t, result.Books, "Книга Пропавшая")
	missingScreen := &LibrarySearchPresenter{
		Source: dir, Entry: library.RegistryEntry{Name: "Lib", Path: root},
		Mode: LibrarySearchAll, Order: LibraryDefaultOrder, Query: "книга", Results: result,
		Selection: OpenList{Selected: missingIndex},
	}
	r.libraryScreen = missingScreen
	r.opener.Active = true
	r.opener.Tab = LibrariesTab
	sessionBefore := r.session
	pathBefore, labelBefore := r.bookPath, r.bookLabel
	g = newLibraryScreenGUI(t)
	activateLibraryBookFromMenu(t, &r, g)
	if r.libraryScreen != missingScreen || missingScreen.OpenErr == nil ||
		!errors.Is(missingScreen.OpenErr, bookfile.ErrArchiveMemberNotFound) ||
		!errors.Is(missingScreen.OpenErr, os.ErrNotExist) {
		t.Fatalf("missing member open left screen=%+v error=%v, want screen with ErrArchiveMemberNotFound", r.libraryScreen, missingScreen.OpenErr)
	}
	if missingScreen.Selection.Selected != missingIndex || len(missingScreen.Results.Books) != len(result.Books) {
		t.Errorf("missing member open changed selection=%+v results=%+v", missingScreen.Selection, missingScreen.Results)
	}
	if entry, ok := missingScreen.SelectedBook(); !ok || entry.Metadata.Title != "Книга Пропавшая" {
		t.Errorf("missing member selection = %+v (%t), want Книга Пропавшая", entry, ok)
	}
	if r.bookPath != pathBefore || r.bookLabel != labelBefore || r.session != sessionBefore || !r.Loaded {
		t.Errorf("missing member open changed current book: path %q->%q label %q->%q session %p->%p loaded %t",
			pathBefore, r.bookPath, labelBefore, r.bookLabel, sessionBefore, r.session, r.Loaded)
	}
	if got := LibraryResultsTitle(missingScreen, roomyTitleCells); got != warningTitle {
		t.Errorf("missing member results title = %q, want preserved warning %q", got, warningTitle)
	}

	t.Run("group lookup carries and restores warning", func(t *testing.T) {
		authorResult := SearchLibrary(ctx, dir, LibrarySearchAuthors, "Автор", library.BookOrderAuthor)
		if authorResult.Err != nil || len(authorResult.Names) != 3 {
			t.Fatalf("author search = %+v, %v, want three matching names", authorResult.Names, authorResult.Err)
		}
		if authorResult.Status != status {
			t.Fatalf("author result status = %+v, want %+v", authorResult.Status, status)
		}
		authorIndex := -1
		for index, name := range authorResult.Names {
			if name == "Автор Один" {
				authorIndex = index
				break
			}
		}
		if authorIndex < 0 {
			t.Fatalf("author search missing Автор Один: %v", authorResult.Names)
		}
		groupScreen := &LibrarySearchPresenter{
			Source: dir, Mode: LibrarySearchAuthors, Order: LibraryDefaultOrder, Query: "Автор",
			Results: authorResult, Selection: OpenList{Selected: authorIndex},
		}
		if got := LibraryResultsTitle(groupScreen, roomyTitleCells); got != "[!] [Authors] INPX: 1 files, 1 rows skipped" {
			t.Fatalf("author results title = %q", got)
		}
		callbacks := make(chan func(), 1)
		groupScreen.OpenGroup(func(apply func()) { callbacks <- apply })
		receiveLibraryScreenEvent(t, callbacks)()
		if groupScreen.Group == nil || groupScreen.Results.Err != nil || groupScreen.Results.Status != status {
			t.Fatalf("group result = %+v group=%+v, want group with warning status", groupScreen.Results, groupScreen.Group)
		}
		if got := LibraryResultsTitle(groupScreen, roomyTitleCells); got != "[!] [Books: Автор Один] 1 INPX: 1 files, 1 rows skipped" {
			t.Errorf("group results title = %q", got)
		}
		if !groupScreen.CloseGroup() {
			t.Fatal("closeGroup returned false")
		}
		if groupScreen.Group != nil || groupScreen.Results.Status != authorResult.Status ||
			!slicesEqualStrings(groupScreen.Results.Names, authorResult.Names) {
			t.Fatalf("closing group left group=%+v results=%+v, want restored author result and warning", groupScreen.Group, groupScreen.Results)
		}
		if got := LibraryResultsTitle(groupScreen, roomyTitleCells); got != "[!] [Authors] INPX: 1 files, 1 rows skipped" {
			t.Errorf("restored author title = %q", got)
		}
	})
}

func slicesEqualStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}
