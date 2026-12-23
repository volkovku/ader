package tui

import (
	"encoding/base64"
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

// Real 7z fixture bytes with two synthetic FB2 members.
const fixture7zTUIPair = "N3q8ryccAAQz3rb6CwEAAAAAAAAhAAAAAAAAAB6ZqH7gAZcAlF0AHhGJJjPZvDvmec7rTBC/hUZX5HwU5d1ovSCzhtsidD5+RhO83LligZUes2MdUSqGsD1bcHAtX41agOrzKOyNGmlP1x1fY5ziwtfGL9o6RlClDhHToTZ9kMyQs6NCvXj/GbQV2W34sWu05ipp/brS/o31WcNKlool/9LqY2SxkfBQNuDdWaYdmHvITo4prvzDnZ41AAAAAIEzB64P1TBGSBZsKR9IHZq1t2KralrnrOnjq4iBhPiYUuZNI+WF50FAhnHI07WCmLLM7D1p7yYNUQIkxcxrELPMVNjSqTrhV0CcMUDHj6jxmcxivKTedsjGTaMQkv19WxLXzA2Sd8w3MEUAAAAXBoCcAQlvAAcLAQABIwMBAQVdABAAAAx+CgEyT6moAAA="

const fixture7zBrokenEPUB = "N3q8ryccAASVvu9p+QIAAAAAAAA8AAAAAAAAAER6UoFQSwMEFAAAAAAA2ZGTXW9hqywUAAAAFAAAAAgAAABtaW1ldHlwZWFw" +
	"cGxpY2F0aW9uL2VwdWIremlwUEsDBBQAAAAIANmRk12WWHmsngAAACcBAAAWAAAATUVUQS1JTkYvY29udGFpbmVyLnhtbK2P" +
	"UQ7CMAxDrzL1F4X+V9uuABInCF3GKtqkajPYbo9AMDgA/vKHbT23XlgxMJVmSZFrZ+bCTrCG6hgTVafeSSYexM+JWN0r5raa" +
	"6dsiomOIVL+2GecYIaNOnTkcT/bwF9mM/ooXgg8M3INOgHCjskIUvkBgpcIY4Qm/lzyaJtEQEHTN1BnMOQaPGoSt0DlXeE/u" +
	"lhSN7Vv7c8ZuJ/sHUEsDBBQAAAAIANmRk11Xy+CLFQAAABMAAAB+AAAAT1BTL09PT09PT09PT09PT09PT09PT09PT09PT09P" +
	"T09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT08vcGFja2FnZS1kb2N1bWVudC13aXRoLWEtdmVy" +
	"eS1sb25nLWludGVybmFsLW5hbWUub3BmsylITM5OTE+1s8lNLUlMSSxJtAMAUEsBAhQDFAAAAAAA2ZGTXW9hqywUAAAAFAAA" +
	"AAgAAAAAAAAAAAAAAIABAAAAAG1pbWV0eXBlUEsBAhQDFAAAAAgA2ZGTXZZYeayeAAAAJwEAABYAAAAAAAAAAAAAAIABOgAA" +
	"AE1FVEEtSU5GL2NvbnRhaW5lci54bWxQSwECFAMUAAAACADZkZNdV8vgixUAAAATAAAAfgAAAAAAAAAAAAAAgAEMAQAAT1BT" +
	"L09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT08v" +
	"cGFja2FnZS1kb2N1bWVudC13aXRoLWEtdmVyeS1sb25nLWludGVybmFsLW5hbWUub3BmUEsFBgAAAAADAAMAJgEAAL0BAAAA" +
	"AAEEBgABCYL5AAcLAQABAQAMgvkACAoBFdhXqgAABQERGQBiAHIAbwBrAGUAbgAuAGUAcAB1AGIAAAAAAA=="

func writeTUI7zFixture(t *testing.T, path, encoded string) {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("decode 7z fixture: %v", err)
	}
	if len(data) < 6 || string(data[:6]) != "7z\xbc\xaf\x27\x1c" {
		t.Fatalf("fixture is not a 7z archive: %x", data[:min(6, len(data))])
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func tuiLoadedText(r *AppPresenter) string {
	parts := make([]string, 0, len(r.SourceLines))
	for _, row := range r.SourceLines {
		parts = append(parts, row.Text)
	}
	return strings.Join(parts, " ")
}

func TestTC06_SevenZipRecentsActualLocationAndNarrowDiagnostics(t *testing.T) {
	isolateLibraryScreenHistory(t)
	root := t.TempDir()
	const deepRel = "collection/with/a/deliberately/long/directory/name/for/truncation"
	volume := filepath.Join(root, filepath.FromSlash(deepRel+"/catalog.7z"))
	writeTUI7zFixture(t, volume, fixture7zTUIPair)
	writeTUIZipFile(t, filepath.Join(root, "catalog.inpx"),
		tuiZipEntry{name: "structure.info", data: []byte("AUTHOR;TITLE;FILE;EXT;DEL")},
		tuiZipEntry{name: deepRel + "/catalog.inp", data: []byte(strings.Join([]string{
			tuiINPXRow("Автор Один", "Каталожная Первая", "first", "fb2", "0"),
			tuiINPXRow("Автор Два", "Каталожная Вторая", "second", "fb2", "0"),
			tuiINPXRow("Автор Три", "Каталожная Пропавшая", "missing", "fb2", "0"),
		}, "\n"))},
	)
	dir, err := library.NewDirectory(root)
	if err != nil {
		t.Fatal(err)
	}
	browserEntries, err := DirectoryEntries(filepath.Dir(volume), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range browserEntries {
		if !entry.Directory {
			t.Errorf("file browser listed standalone 7z as a book: %+v", entry)
		}
	}
	screen := &LibrarySearchPresenter{Source: dir, Mode: LibrarySearchAll, Order: LibraryDefaultOrder, Query: "Каталожная"}
	t.Cleanup(screen.CancelSearch)
	result := queuedLibrarySearchResult(t, screen)
	if result.Err != nil || len(result.Books) != 3 {
		t.Fatalf("search result = %+v, %v, want three INPX entries", result.Books, result.Err)
	}
	firstIndex := tuiEntryIndex(t, result.Books, "Каталожная Первая")
	secondIndex := tuiEntryIndex(t, result.Books, "Каталожная Вторая")
	missingIndex := tuiEntryIndex(t, result.Books, "Каталожная Пропавшая")
	for index, suffix := range map[int]string{firstIndex: "first.fb2", secondIndex: "second.fb2", missingIndex: "missing.fb2"} {
		wantKey := deepRel + "/catalog.zip\x00" + suffix
		if got := result.Books[index].ID.Key; got != wantKey {
			t.Fatalf("entry key = %q, want inferred nominal %q", got, wantKey)
		}
	}

	r := AppPresenter{opener: bookDialog{BookLibrariesPresenter: LibrariesPresenter{Libraries: []library.RegistryEntry{{Name: "Lib", Path: root}}},
		Active: true, Tab: LibrariesTab, Tabs: []BookTab{FilesTab, LibrariesTab},
	}}
	t.Cleanup(func() {
		if r.session != nil {
			r.session.Close()
		}
	})
	openEntry := func(index int) {
		t.Helper()
		s := &LibrarySearchPresenter{
			Source: dir, Entry: library.RegistryEntry{Name: "Lib", Path: root},
			Mode: LibrarySearchAll, Order: LibraryDefaultOrder, Query: "Каталожная", Results: result,
			Selection: OpenList{Selected: index},
		}
		r.libraryScreen = s
		r.opener.Active = true
		r.opener.Tab = LibrariesTab
		g := newLibraryScreenGUI(t)
		activateLibraryBookFromMenu(t, &r, g)
		if r.libraryScreen != nil {
			t.Fatalf("opening result left library screen active: %+v", r.libraryScreen)
		}
	}

	const firstBody = "Содержимое первого 7z"
	const secondBody = "Содержимое второго 7z"
	openEntry(firstIndex)
	if !r.Loaded || r.bookPath != volume || !strings.Contains(r.bookLabel, "Том Первый 7z") || r.session == nil {
		t.Fatalf("opening first 7z member left loaded=%t path=%q label=%q session=%p", r.Loaded, r.bookPath, r.bookLabel, r.session)
	}
	if text := tuiLoadedText(&r); !strings.Contains(text, firstBody) || strings.Contains(text, secondBody) {
		t.Fatalf("loaded first text = %q, want exact first member contents", text)
	}
	firstPosition := history.Position{Offset: 11, Row: 1}
	if err := r.session.SavePosition(firstPosition, 25); err != nil {
		t.Fatal(err)
	}

	openEntry(secondIndex)
	if !r.Loaded || r.bookPath != volume || !strings.Contains(r.bookLabel, "Том Второй 7z") || r.session == nil {
		t.Fatalf("opening second 7z member left loaded=%t path=%q label=%q session=%p", r.Loaded, r.bookPath, r.bookLabel, r.session)
	}
	if text := tuiLoadedText(&r); !strings.Contains(text, secondBody) || strings.Contains(text, firstBody) {
		t.Fatalf("loaded second text = %q, want exact second member contents", text)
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
		t.Fatalf("recents = %+v, want two distinct 7z member entries", recents)
	}
	wantRecents := []struct {
		member, title string
		progress      float64
	}{
		{"second.fb2", "Том Второй 7z", 62.5},
		{"first.fb2", "Том Первый 7z", 25},
	}
	for i, want := range wantRecents {
		recent := recents[i]
		if recent.Path != volume || recent.Member != want.member || recent.Title != want.title ||
			recent.ProgressPercent == nil || *recent.ProgressPercent != want.progress {
			t.Errorf("recent[%d] = %+v, want path %q member %q title %q progress %v",
				i, recent, volume, want.member, want.title, want.progress)
		}
	}

	persisted, err := history.ReadStartup(nil)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.BookPath != volume || persisted.BookMember != "second.fb2" {
		t.Fatalf("persisted startup book = %+v, want actual 7z path %q member second.fb2", persisted, volume)
	}
	// This reopens the persisted member location directly in a reader. Production
	// Run startup (including missing archive/member) is exercised by the PTY smoke.
	resumed := AppPresenter{}
	if err := resumed.loadBook(book.Location{Path: persisted.BookPath, Member: persisted.BookMember}); err != nil {
		t.Fatal(err)
	}
	if resumed.session != nil {
		t.Cleanup(func() { resumed.session.Close() })
	}
	if resumed.bookPath != volume || !strings.Contains(resumed.bookLabel, "Том Второй 7z") || resumed.Position != secondPosition {
		t.Fatalf("persisted member reopen = path %q label %q position %+v, want second 7z member %+v",
			resumed.bookPath, resumed.bookLabel, resumed.Position, secondPosition)
	}
	if text := tuiLoadedText(&resumed); !strings.Contains(text, secondBody) || strings.Contains(text, firstBody) {
		t.Fatalf("persisted member text = %q, want second member contents", text)
	}

	reopenRecent := func(member string) {
		t.Helper()
		index := -1
		for i, recent := range recents {
			if recent.Member == member {
				index = i
				break
			}
		}
		if index < 0 {
			t.Fatalf("member %q missing from recents: %+v", member, recents)
		}
		r.opener = bookDialog{BookRecentsPresenter: RecentsPresenter{Recents: recents, RecentsList: OpenList{Selected: index}},
			Active: true, Tab: RecentsTab, Tabs: []BookTab{RecentsTab, FilesTab},
		}
		if err := terminalForTest(&r).selectBook(newLibraryScreenGUI(t)); err != nil {
			t.Fatal(err)
		}
	}
	reopenRecent("first.fb2")
	if r.bookPath != volume || !strings.Contains(r.bookLabel, "Том Первый 7z") || r.Position != firstPosition {
		t.Fatalf("reopening first recent = path %q label %q position %+v, want first member %+v",
			r.bookPath, r.bookLabel, r.Position, firstPosition)
	}
	if text := tuiLoadedText(&r); !strings.Contains(text, firstBody) || strings.Contains(text, secondBody) {
		t.Fatalf("reopened first text = %q, want exact first member contents", text)
	}
	reopenRecent("second.fb2")
	if r.bookPath != volume || !strings.Contains(r.bookLabel, "Том Второй 7z") || r.Position != secondPosition {
		t.Fatalf("reopening second recent = path %q label %q position %+v, want second member %+v",
			r.bookPath, r.bookLabel, r.Position, secondPosition)
	}
	if text := tuiLoadedText(&r); !strings.Contains(text, secondBody) || strings.Contains(text, firstBody) {
		t.Fatalf("reopened second text = %q, want exact second member contents", text)
	}

	missingScreen := &LibrarySearchPresenter{
		Source: dir, Entry: library.RegistryEntry{Name: "Lib", Path: root},
		Mode: LibrarySearchAll, Order: LibraryDefaultOrder, Query: "Каталожная", Results: result,
		Selection: OpenList{Selected: missingIndex},
	}
	r.libraryScreen = missingScreen
	r.opener.Active = true
	r.opener.Tab = LibrariesTab
	sessionBefore, pathBefore, labelBefore, loadedBefore := r.session, r.bookPath, r.bookLabel, r.Loaded
	g := newLibraryScreenGUI(t)
	activateLibraryBookFromMenu(t, &r, g)
	if r.libraryScreen != missingScreen || missingScreen.OpenErr == nil ||
		!errors.Is(missingScreen.OpenErr, bookfile.ErrArchiveMemberNotFound) ||
		!errors.Is(missingScreen.OpenErr, os.ErrNotExist) {
		t.Fatalf("missing 7z member left screen=%+v error=%v, want ErrArchiveMemberNotFound and os.ErrNotExist", r.libraryScreen, missingScreen.OpenErr)
	}
	if r.bookPath != pathBefore || r.bookLabel != labelBefore || r.session != sessionBefore || r.Loaded != loadedBefore {
		t.Fatalf("missing 7z member changed reader: path %q->%q label %q->%q session %p->%p loaded %t->%t",
			pathBefore, r.bookPath, labelBefore, r.bookLabel, sessionBefore, r.session, loadedBefore, r.Loaded)
	}
	if text := tuiLoadedText(&r); !strings.Contains(text, secondBody) {
		t.Fatalf("missing 7z member changed loaded contents to %q", text)
	}
	message := missingScreen.OpenErr.Error()
	if !strings.HasPrefix(message, bookfile.ErrArchiveMemberNotFound.Error()) {
		t.Errorf("missing 7z member error = %q, want sentinel message first", message)
	}
	if strings.Contains(message, "\x00") || strings.HasPrefix(message, "open library entry") {
		t.Errorf("missing 7z member error exposes opaque context: %q", message)
	}

	theme := r.activeTheme()
	const narrowWidth = 44
	if err := DrawLibraryResultsPane(g, theme, missingScreen, 2, 4, narrowWidth, 6); err != nil {
		t.Fatal(err)
	}
	resultsView, err := g.View(LibraryResultsView)
	if err != nil {
		t.Fatal(err)
	}
	rendered := resultsView.BufferLines()
	foundSentinel := false
	for _, row := range rendered {
		trimmed := strings.TrimSpace(row)
		if !strings.HasPrefix(trimmed, bookfile.ErrArchiveMemberNotFound.Error()) {
			continue
		}
		foundSentinel = true
		if strings.Contains(row, "\x00") || strings.HasPrefix(trimmed, "open library entry") {
			t.Errorf("narrow results row exposes opaque context: %q", row)
		}
		break
	}
	if !foundSentinel {
		t.Fatalf("narrow results rows = %q, want visible row prefixed with %q", rendered, bookfile.ErrArchiveMemberNotFound.Error())
	}

	if err := r.LibraryInput(DismissLibrary, 0); err != nil {
		t.Fatal(err)
	}
	if r.libraryScreen != missingScreen || missingScreen.BookMenu != nil {
		t.Fatalf("first Escape should close the failed book menu and restore the library: %+v", r.libraryScreen)
	}
	if err := r.LibraryInput(DismissLibrary, 0); err != nil {
		t.Fatal(err)
	}
	missingPath := filepath.Join(root, "absent-volume.7z")
	_, rawErr := os.Open(missingPath)
	var pathErr *os.PathError
	if !errors.As(rawErr, &pathErr) {
		t.Fatalf("missing path baseline error = %v, want *os.PathError", rawErr)
	}
	r.opener = bookDialog{BookRecentsPresenter: RecentsPresenter{Recents: []history.RecentBook{{Path: missingPath, Member: "gone.fb2", Title: "Missing Recent"}}},
		Active: true, Tab: RecentsTab, Tabs: []BookTab{RecentsTab, FilesTab},
	}
	sessionBefore, pathBefore, labelBefore = r.session, r.bookPath, r.bookLabel
	if err := terminalForTest(&r).selectBook(newLibraryScreenGUI(t)); err != nil {
		t.Fatal(err)
	}
	if r.opener.Message() == "" {
		t.Fatal("opening missing recent left no error message")
	}
	if r.session != sessionBefore || r.bookPath != pathBefore || r.bookLabel != labelBefore || !r.Loaded {
		t.Fatalf("missing recent changed reader: path %q->%q label %q->%q session %p->%p loaded %t",
			pathBefore, r.bookPath, labelBefore, r.bookLabel, sessionBefore, r.session, r.Loaded)
	}
	if text := tuiLoadedText(&r); !strings.Contains(text, secondBody) {
		t.Fatalf("missing recent changed loaded contents to %q", text)
	}
	if !strings.HasPrefix(r.opener.Message(), pathErr.Err.Error()) {
		t.Errorf("missing recent message = %q, want filesystem reason %q first", r.opener.Message(), pathErr.Err.Error())
	}
	if strings.Contains(r.opener.Message(), "\x00") {
		t.Errorf("missing recent message exposes opaque key: %q", r.opener.Message())
	}

	r.opener = bookDialog{BookRecentsPresenter: RecentsPresenter{Recents: []history.RecentBook{{Path: volume, Member: "absent.fb2", Title: "Missing Member Recent"}}},
		Active: true, Tab: RecentsTab, Tabs: []BookTab{RecentsTab, FilesTab},
	}
	sessionBefore, pathBefore, labelBefore = r.session, r.bookPath, r.bookLabel
	if err := terminalForTest(&r).selectBook(newLibraryScreenGUI(t)); err != nil {
		t.Fatal(err)
	}
	if r.opener.Message() == "" {
		t.Fatal("opening missing member recent left no error message")
	}
	if r.session != sessionBefore || r.bookPath != pathBefore || r.bookLabel != labelBefore || !r.Loaded {
		t.Fatalf("missing member recent changed reader: path %q->%q label %q->%q session %p->%p loaded %t",
			pathBefore, r.bookPath, labelBefore, r.bookLabel, sessionBefore, r.session, r.Loaded)
	}
	if text := tuiLoadedText(&r); !strings.Contains(text, secondBody) {
		t.Fatalf("missing member recent changed loaded contents to %q", text)
	}
	if !strings.HasPrefix(r.opener.Message(), bookfile.ErrArchiveMemberNotFound.Error()) {
		t.Errorf("missing member recent message = %q, want sentinel message %q first", r.opener.Message(), bookfile.ErrArchiveMemberNotFound.Error())
	}
	if strings.Contains(r.opener.Message(), "\x00") {
		t.Errorf("missing member recent message exposes opaque key: %q", r.opener.Message())
	}

	t.Run("wrapped EPUB error cause is visible in narrow results row", func(t *testing.T) {
		brokenRoot := t.TempDir()
		brokenVolume := filepath.Join(brokenRoot, filepath.FromSlash(deepRel+"/catalog.7z"))
		writeTUI7zFixture(t, brokenVolume, fixture7zBrokenEPUB)
		writeTUIZipFile(t, filepath.Join(brokenRoot, "catalog.inpx"),
			tuiZipEntry{name: "structure.info", data: []byte("AUTHOR;TITLE;FILE;EXT;DEL")},
			tuiZipEntry{name: deepRel + "/catalog.inp", data: []byte(
				tuiINPXRow("Автор Ошибки", "Вложенная Ошибка EPUB", "broken", "epub", "0"),
			)},
		)
		brokenDir, err := library.NewDirectory(brokenRoot)
		if err != nil {
			t.Fatal(err)
		}
		brokenScreen := &LibrarySearchPresenter{Source: brokenDir, Mode: LibrarySearchAll, Order: LibraryDefaultOrder, Query: "Вложенная"}
		t.Cleanup(brokenScreen.CancelSearch)
		brokenResult := queuedLibrarySearchResult(t, brokenScreen)
		if brokenResult.Err != nil || len(brokenResult.Books) != 1 {
			t.Fatalf("broken EPUB search = %+v, %v, want one entry", brokenResult.Books, brokenResult.Err)
		}
		brokenScreen.Results = brokenResult
		brokenScreen.Selection = OpenList{Selected: 0}
		brokenReader := AppPresenter{opener: bookDialog{BookLibrariesPresenter: LibrariesPresenter{Libraries: []library.RegistryEntry{{Name: "Lib", Path: brokenRoot}}},
			Active: true, Tab: LibrariesTab, Tabs: []BookTab{FilesTab, LibrariesTab},
		}}
		brokenReader.libraryScreen = brokenScreen
		g := newLibraryScreenGUI(t)
		activateLibraryBookFromMenu(t, &brokenReader, g)
		if brokenReader.libraryScreen != brokenScreen || brokenScreen.OpenErr == nil {
			t.Fatalf("wrapped EPUB open left screen=%+v error=%v, want diagnostic screen", brokenReader.libraryScreen, brokenScreen.OpenErr)
		}
		message := brokenScreen.OpenErr.Error()
		if !strings.HasPrefix(message, "XML syntax error") {
			t.Errorf("wrapped EPUB error = %q, want decoder cause first", message)
		}
		if !strings.Contains(message, "package-document-with-a-very-long-internal-name.opf") {
			t.Errorf("wrapped EPUB error %q lost internal entry name", message)
		}
		theme := brokenReader.activeTheme()
		if err := DrawLibraryResultsPane(g, theme, brokenScreen, 2, 4, narrowWidth, 6); err != nil {
			t.Fatal(err)
		}
		resultsView, err := g.View(LibraryResultsView)
		if err != nil {
			t.Fatal(err)
		}
		foundCause := false
		for _, row := range resultsView.BufferLines() {
			trimmed := strings.TrimSpace(row)
			if !strings.HasPrefix(trimmed, "XML syntax error") {
				continue
			}
			foundCause = true
			if strings.Contains(row, "\x00") || strings.HasPrefix(trimmed, "read EPUB entry") {
				t.Errorf("narrow results row exposes wrapper or opaque context: %q", row)
			}
			break
		}
		if !foundCause {
			t.Fatalf("narrow results rows = %q, want visible row prefixed with decoder cause", resultsView.BufferLines())
		}
	})
}
