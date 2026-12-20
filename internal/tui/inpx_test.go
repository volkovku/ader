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

func queuedLibrarySearchResult(t *testing.T, screen *libraryScreen) librarySearchResult {
	t.Helper()
	callbacks := make(chan func(), 1)
	screen.scheduleSearch(func(apply func()) { callbacks <- apply })
	if !screen.pending || screen.resultCount() != 0 || len(screen.results.books) != 0 ||
		len(screen.results.names) != 0 || screen.results.err != nil {
		t.Fatalf("queued search before completion: pending=%t results=%+v count=%d",
			screen.pending, screen.results, screen.resultCount())
	}
	apply := receiveLibraryScreenEvent(t, callbacks)
	if !screen.pending || len(screen.results.books) != 0 || len(screen.results.names) != 0 || screen.results.err != nil {
		t.Fatalf("search published before queued completion: pending=%t results=%+v", screen.pending, screen.results)
	}
	apply()
	if screen.pending {
		t.Fatal("queued search completion left screen pending")
	}
	return screen.results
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
	screen := &libraryScreen{source: dir, mode: librarySearchAll, order: libraryDefaultOrder, query: "книга"}
	t.Cleanup(screen.cancelSearch)
	result := queuedLibrarySearchResult(t, screen)
	gotTitle := libraryResultsTitle(screen, roomyTitleCells)
	if result.err != nil {
		t.Fatalf("search through screen source: %v", result.err)
	}
	if len(result.books) != 3 {
		t.Fatalf("search results = %+v, want three usable catalog entries", result.books)
	}
	for _, want := range []struct{ title, label string }{
		{"Книга Каталожная Первая", "Автор Один. Книга Каталожная Первая"},
		{"Книга Каталожная Вторая", "Автор Два. Книга Каталожная Вторая"},
	} {
		index := tuiEntryIndex(t, result.books, want.title)
		if got := libraryResultLabel(result.books[index]); got != want.label {
			t.Errorf("rendered Unicode metadata label = %q, want %q", got, want.label)
		}
	}
	status := dir.Status()
	if !status.Indexed || !status.INPX || status.BookCount != 3 || status.SkippedINPXFiles != 1 || status.SkippedINPXRows != 1 {
		t.Fatalf("directory status = %+v, want one broken companion file and one malformed row", status)
	}
	if result.status != status {
		t.Fatalf("search result status = %+v, want captured source status %+v", result.status, status)
	}
	if gotTitle != warningTitle {
		t.Fatalf("results title = %q, want %q", gotTitle, warningTitle)
	}
	if got := libraryResultsTitle(&libraryScreen{mode: librarySearchAll, results: librarySearchResult{books: result.books, total: result.total}}, roomyTitleCells); got != "[Books] 3" {
		t.Errorf("results title without warnings = %q, want [Books] 3", got)
	}
	t.Run("narrow results title omits full limit notice", func(t *testing.T) {
		atLimit := &libraryScreen{
			mode:    librarySearchAuthors,
			results: librarySearchResult{names: make([]string, library.SearchResultLimit)},
		}
		const narrowCells = len("[Authors] Limit: 500") - 1
		if got := libraryResultsTitle(atLimit, narrowCells); got != "[Authors]" {
			t.Fatalf("narrow results title = %q, want [Authors] with the full limit notice omitted", got)
		}
		atLimit.results.status = status
		got := libraryResultsTitle(atLimit, narrowCells)
		if strings.Contains(got, "Limit") || !strings.HasPrefix(got, "[!] [Authors]") {
			t.Errorf("narrow warned results title = %q, want warning prefix without a partial limit notice", got)
		}
	})
	if screen.resultCount() != len(result.books) || screen.results.err != nil {
		t.Fatalf("warning changed selectable result count: count=%d err=%v", screen.resultCount(), screen.results.err)
	}
	for index := range result.books {
		screen.selection.selected = index
		entry, ok := screen.selectedBook()
		if !ok || entry.ID != result.books[index].ID {
			t.Fatalf("selected book %d = %v (%t), want %v", index, entry.ID, ok, result.books[index].ID)
		}
	}

	emptyScreen := &libraryScreen{source: dir, mode: librarySearchAll, order: libraryDefaultOrder, query: "нет такого слова"}
	t.Cleanup(emptyScreen.cancelSearch)
	emptyResult := queuedLibrarySearchResult(t, emptyScreen)
	if emptyResult.err != nil || len(emptyResult.books) != 0 {
		t.Fatalf("no-match search = %+v, %v, want no books and nil error", emptyResult.books, emptyResult.err)
	}
	if emptyResult.status != status {
		t.Fatalf("no-match result status = %+v, want warnings %+v", emptyResult.status, status)
	}
	if got := libraryResultsTitle(emptyScreen, roomyTitleCells); got != emptyWarningTitle {
		t.Errorf("no-match results title = %q, want %q", got, emptyWarningTitle)
	}
	if emptyScreen.resultCount() != 0 {
		t.Errorf("no-match result count = %d, want 0", emptyScreen.resultCount())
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
		staleScreen := &libraryScreen{source: staleDir, mode: librarySearchAll, order: libraryDefaultOrder, query: "Книга"}
		t.Cleanup(staleScreen.cancelSearch)
		oldCallbacks := make(chan func(), 1)
		staleScreen.scheduleSearch(func(apply func()) { oldCallbacks <- apply })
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
		staleScreen.scheduleSearch(func(apply func()) { newCallbacks <- apply })
		newApply := receiveLibraryScreenEvent(t, newCallbacks)
		newApply()
		if got := libraryResultsTitle(staleScreen, roomyTitleCells); got != currentWarningTitle {
			t.Fatalf("current results title = %q, want %q", got, currentWarningTitle)
		}
		if staleScreen.results.status != currentStatus {
			t.Fatalf("current results status = %+v, want %+v", staleScreen.results.status, currentStatus)
		}

		oldApply()
		if got := libraryResultsTitle(staleScreen, roomyTitleCells); got != currentWarningTitle {
			t.Fatalf("stale queued completion overwrote title = %q, want %q", got, currentWarningTitle)
		}
		if staleScreen.results.status != currentStatus {
			t.Fatalf("stale queued completion overwrote status = %+v, want %+v", staleScreen.results.status, currentStatus)
		}
	})

	r := reader{opener: bookDialog{
		active: true, tab: librariesTab, tabs: []bookTab{filesTab, librariesTab},
		libraries: []library.RegistryEntry{{Name: "Lib", Path: root}},
	}}
	t.Cleanup(func() {
		if r.session != nil {
			r.session.Close()
		}
	})

	firstIndex := tuiEntryIndex(t, result.books, "Книга Каталожная Первая")
	screen = &libraryScreen{
		source: dir, entry: library.RegistryEntry{Name: "Lib", Path: root},
		mode: librarySearchAll, order: libraryDefaultOrder, query: "книга", results: result,
		selection: openList{selected: firstIndex},
	}
	r.libraryScreen = screen
	g := newLibraryScreenGUI(t)
	if err := r.openLibraryResult(g); err != nil {
		t.Fatal(err)
	}
	if r.libraryScreen != nil || r.opener.active || !r.loaded || r.bookPath != volume ||
		!strings.Contains(r.bookLabel, "Книга Первая") || r.session == nil {
		t.Fatalf("opening first result left screen=%+v dialog=%+v loaded=%t path=%q label=%q",
			r.libraryScreen, r.opener, r.loaded, r.bookPath, r.bookLabel)
	}
	firstPosition := history.Position{Offset: 11, Row: 1}
	if err := r.session.SavePosition(firstPosition, 25); err != nil {
		t.Fatal(err)
	}

	secondIndex := tuiEntryIndex(t, result.books, "Книга Каталожная Вторая")
	screen = &libraryScreen{
		source: dir, entry: library.RegistryEntry{Name: "Lib", Path: root},
		mode: librarySearchAll, order: libraryDefaultOrder, query: "книга", results: result,
		selection: openList{selected: secondIndex},
	}
	r.libraryScreen = screen
	r.opener.active = true
	r.opener.tab = librariesTab
	g = newLibraryScreenGUI(t)
	if err := r.openLibraryResult(g); err != nil {
		t.Fatal(err)
	}
	if r.bookPath != volume || !strings.Contains(r.bookLabel, "Книга Вторая") || r.session == nil {
		t.Fatalf("opening second result left loaded=%t path=%q label=%q", r.loaded, r.bookPath, r.bookLabel)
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
	resumed := reader{}
	if err := resumed.loadBook(book.Location{Path: startup.BookPath, Member: startup.BookMember}); err != nil {
		t.Fatal(err)
	}
	if resumed.session != nil {
		t.Cleanup(func() { resumed.session.Close() })
	}
	if resumed.bookPath != volume || !strings.Contains(resumed.bookLabel, "Книга Вторая") || resumed.position != secondPosition {
		t.Fatalf("startup resume = path %q label %q position %+v, want second member position %+v",
			resumed.bookPath, resumed.bookLabel, resumed.position, secondPosition)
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
	r.opener = bookDialog{
		active: true, tab: recentsTab, tabs: []bookTab{recentsTab, filesTab},
		recents: recents, recentsList: openList{selected: firstRecentIndex},
	}
	g = newLibraryScreenGUI(t)
	if err := r.selectBook(g); err != nil {
		t.Fatal(err)
	}
	if r.bookPath != volume || !strings.Contains(r.bookLabel, "Книга Первая") || r.position != firstPosition {
		t.Fatalf("reopening first member from Recents = path %q label %q position %+v, want first member position %+v",
			r.bookPath, r.bookLabel, r.position, firstPosition)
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

	missingIndex := tuiEntryIndex(t, result.books, "Книга Пропавшая")
	missingScreen := &libraryScreen{
		source: dir, entry: library.RegistryEntry{Name: "Lib", Path: root},
		mode: librarySearchAll, order: libraryDefaultOrder, query: "книга", results: result,
		selection: openList{selected: missingIndex},
	}
	r.libraryScreen = missingScreen
	r.opener.active = true
	r.opener.tab = librariesTab
	sessionBefore := r.session
	pathBefore, labelBefore := r.bookPath, r.bookLabel
	g = newLibraryScreenGUI(t)
	if err := r.openLibraryResult(g); err != nil {
		t.Fatal(err)
	}
	if r.libraryScreen != missingScreen || missingScreen.openErr == nil ||
		!errors.Is(missingScreen.openErr, bookfile.ErrArchiveMemberNotFound) ||
		!errors.Is(missingScreen.openErr, os.ErrNotExist) {
		t.Fatalf("missing member open left screen=%+v error=%v, want screen with ErrArchiveMemberNotFound", r.libraryScreen, missingScreen.openErr)
	}
	if missingScreen.selection.selected != missingIndex || len(missingScreen.results.books) != len(result.books) {
		t.Errorf("missing member open changed selection=%+v results=%+v", missingScreen.selection, missingScreen.results)
	}
	if entry, ok := missingScreen.selectedBook(); !ok || entry.Metadata.Title != "Книга Пропавшая" {
		t.Errorf("missing member selection = %+v (%t), want Книга Пропавшая", entry, ok)
	}
	if r.bookPath != pathBefore || r.bookLabel != labelBefore || r.session != sessionBefore || !r.loaded {
		t.Errorf("missing member open changed current book: path %q->%q label %q->%q session %p->%p loaded %t",
			pathBefore, r.bookPath, labelBefore, r.bookLabel, sessionBefore, r.session, r.loaded)
	}
	if got := libraryResultsTitle(missingScreen, roomyTitleCells); got != warningTitle {
		t.Errorf("missing member results title = %q, want preserved warning %q", got, warningTitle)
	}

	t.Run("group lookup carries and restores warning", func(t *testing.T) {
		authorResult := searchLibrary(ctx, dir, librarySearchAuthors, "Автор", library.BookOrderAuthor)
		if authorResult.err != nil || len(authorResult.names) != 3 {
			t.Fatalf("author search = %+v, %v, want three matching names", authorResult.names, authorResult.err)
		}
		if authorResult.status != status {
			t.Fatalf("author result status = %+v, want %+v", authorResult.status, status)
		}
		authorIndex := -1
		for index, name := range authorResult.names {
			if name == "Автор Один" {
				authorIndex = index
				break
			}
		}
		if authorIndex < 0 {
			t.Fatalf("author search missing Автор Один: %v", authorResult.names)
		}
		groupScreen := &libraryScreen{
			source: dir, mode: librarySearchAuthors, order: libraryDefaultOrder, query: "Автор",
			results: authorResult, selection: openList{selected: authorIndex},
		}
		if got := libraryResultsTitle(groupScreen, roomyTitleCells); got != "[!] [Authors] INPX: 1 files, 1 rows skipped" {
			t.Fatalf("author results title = %q", got)
		}
		callbacks := make(chan func(), 1)
		groupScreen.openGroup(func(apply func()) { callbacks <- apply })
		receiveLibraryScreenEvent(t, callbacks)()
		if groupScreen.group == nil || groupScreen.results.err != nil || groupScreen.results.status != status {
			t.Fatalf("group result = %+v group=%+v, want group with warning status", groupScreen.results, groupScreen.group)
		}
		if got := libraryResultsTitle(groupScreen, roomyTitleCells); got != "[!] [Books: Автор Один] 1 INPX: 1 files, 1 rows skipped" {
			t.Errorf("group results title = %q", got)
		}
		if !groupScreen.closeGroup() {
			t.Fatal("closeGroup returned false")
		}
		if groupScreen.group != nil || groupScreen.results.status != authorResult.status ||
			!slicesEqualStrings(groupScreen.results.names, authorResult.names) {
			t.Fatalf("closing group left group=%+v results=%+v, want restored author result and warning", groupScreen.group, groupScreen.results)
		}
		if got := libraryResultsTitle(groupScreen, roomyTitleCells); got != "[!] [Authors] INPX: 1 files, 1 rows skipped" {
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
