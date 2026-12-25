package tui_test

import (
	"archive/zip"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ader/internal/bookfile"
	"ader/internal/history"
	"ader/internal/library"
	"ader/internal/mobi/mobitest"
	"ader/internal/piper"
	"ader/internal/tts"
	"ader/internal/tui"
	"ader/internal/tui/chapters"
	"ader/internal/tui/favorites"
	"ader/internal/tui/navigationmenu"
	"ader/internal/tui/reader"
)

func presenterHome(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	t.Setenv("LOCALAPPDATA", root)
	t.Setenv("XDG_STATE_HOME", root)
	t.Setenv("XDG_CONFIG_HOME", root)
	return root
}

func TestPresenterRestoresAndTurnsPagesAcrossResize(t *testing.T) {
	root := presenterHome(t)
	path := filepath.Join(root, "reading.fb2")
	var content strings.Builder
	content.WriteString("<FictionBook><body><section>")
	for i := 1; i <= 160; i++ {
		fmt.Fprintf(&content, "<p>Reading paragraph %d with enough words to reflow at multiple widths.</p>", i)
	}
	content.WriteString("</section></body></FictionBook>")
	if err := os.WriteFile(path, []byte(content.String()), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := tui.NewAppPresenter(tui.StartupOptions{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	p.Resize(80, 20)
	if state := p.Reading(); !state.Loaded || state.CurrentPage != 1 || state.Visible != 2 || state.TotalPages < 4 {
		t.Fatalf("initial reading state = %+v", state)
	}
	if err := p.TurnPage(1); err != nil {
		t.Fatal(err)
	}
	saved := p.Reading()
	if saved.CurrentPage != 3 || saved.Position.Offset <= 0 {
		t.Fatalf("spread turn = %+v", saved)
	}
	p.Close()

	p, err = tui.NewAppPresenter(tui.StartupOptions{Resume: true})
	if err != nil {
		t.Fatal(err)
	}
	p.Resize(80, 20)
	if restored := p.Reading(); restored != saved {
		t.Fatalf("restored state = %+v, want %+v", restored, saved)
	}
	p.Resize(11, 12)
	reflowed := p.Reading()
	if reflowed.Position != saved.Position || reflowed.Visible != 1 || reflowed.TotalPages <= saved.TotalPages {
		t.Fatalf("reflowed state = %+v, saved state = %+v", reflowed, saved)
	}

	p.Close()
	if err := p.TurnPage(1); err == nil {
		t.Fatal("expected a closed history session to reject the page turn")
	}
	if state := p.Reading(); state != reflowed {
		t.Fatalf("failed turn changed state to %+v", state)
	}
}

func TestNavigationMenuPresenterGuardsReaderActions(t *testing.T) {
	root := presenterHome(t)
	path := filepath.Join(root, "navigation.fb2")
	content := "<FictionBook><body><section>" + strings.Repeat("<p>A paragraph for the reader.</p>", 80) + "</section></body></FictionBook>"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		act     func(*tui.AppPresenter) error
		changed func(*tui.AppPresenter) bool
	}{
		{"layout", func(p *tui.AppPresenter) error {
			p.ToggleSpread()
			return nil
		}, func(p *tui.AppPresenter) bool { return p.Reading().Visible == 1 }},
		{"books", func(p *tui.AppPresenter) error { return p.BookDialog(tui.ShowRecentBooks) }, func(p *tui.AppPresenter) bool { return p.Books().Open }},
		{"selection", func(p *tui.AppPresenter) error {
			p.SelectionInput(tui.StartSelection, false)
			return nil
		}, func(p *tui.AppPresenter) bool { return p.Selection().Active }},
		{"themes", func(p *tui.AppPresenter) error {
			p.ThemePicker(tui.ShowThemes)
			return nil
		}, func(p *tui.AppPresenter) bool { return p.Themes().Open }},
		{"help", func(p *tui.AppPresenter) error {
			p.HelpInput(tui.ToggleHelp)
			return nil
		}, func(p *tui.AppPresenter) bool { return p.Help() != "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := tui.NewAppPresenter(tui.StartupOptions{Path: path, WorkingDir: root})
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			p.Resize(80, 24)
			p.OpenNavigation(80, 24)
			if err := tc.act(p); err != nil {
				t.Fatal(err)
			}
			if tc.changed(p) {
				t.Fatal("reader action changed state while Navigation was active")
			}
			p.NavigationInput(navigationmenu.Dismiss, 80, 24)
			if err := tc.act(p); err != nil {
				t.Fatal(err)
			}
			if !tc.changed(p) {
				t.Fatal("reader action did not work after closing Navigation")
			}
		})
	}
}

func TestMOBIChapters(t *testing.T) {
	root := presenterHome(t)
	const prefix = `<html><head><guide><reference type="toc" href="#contents"/></guide></head><body><p>Здесь &amp; there</p><p><a href="#later">ordinary</a></p>`
	const passage = `<p>First passage</p><p><a name="later"></a>Second passage</p>`
	contents := fmt.Sprintf(`<div id="contents"><ol><li><a filepos="%d">First <b>label</b></a><ol><li><a href="#later">Second label</a></li></ol></li><li><a href="#absent">Broken</a></li></ol></div>`, len(prefix))
	input := mobitest.Book{Text: [][]byte{[]byte(prefix + passage + contents + "</body></html>")}}
	path := input.Write(t, root, "book.mobi")
	b, err := bookfile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	source := reader.ReadingLines(b)
	entries := chapters.TocChapters(source, b.TOC)
	if len(entries) != 2 || entries[0].Title != "First label" || entries[1].Title != "Second label" || len(b.TOC) != 1 || len(b.TOC[0].Children) != 1 {
		t.Fatalf("TOC = %+v, chapters = %+v", b.TOC, entries)
	}
	if source[entries[0].Source].Text != "First passage" || source[entries[1].Source].Text != "Second passage" || entries[1].Offset != len("Здесь & there\nordinary\nFirst passage\n") {
		t.Fatalf("source = %+v, entries = %+v", source, entries)
	}
	p, err := tui.NewAppPresenter(tui.StartupOptions{Path: path, WorkingDir: root})
	if err != nil {
		t.Fatal(err)
	}
	p.Resize(80, 24)
	for _, action := range []tui.ChapterAction{tui.ShowChapters, tui.NextChapter} {
		if err := p.Chapter(action, 0); err != nil {
			t.Fatal(err)
		}
	}
	if state := p.Chapters(); state.Selected != "Second label" {
		t.Fatalf("chapter state = %+v", state)
	}
	p.Resize(42, 15)
	if err := p.Chapter(tui.SelectChapter, 0); err != nil {
		t.Fatal(err)
	}
	if state := p.Reading(); state.Position.Offset != entries[1].Offset {
		t.Fatalf("reading = %+v", state)
	}
	p.Close()
	p, err = tui.NewAppPresenter(tui.StartupOptions{Resume: true, WorkingDir: root})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Resize(80, 24)
	if state := p.Reading(); state.Position.Offset != entries[1].Offset {
		t.Fatalf("resume = %+v", state)
	}
}

func TestPresenterBookDialogAndChapters(t *testing.T) {
	root := presenterHome(t)
	path := filepath.Join(root, "chapters.fb2")
	const content = `<FictionBook><body>
<section><title><p>First Chapter</p></title><p>First passage.</p></section>
<section><title><p>Second Chapter</p></title><p>Second passage.</p></section>
</body></FictionBook>`
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := tui.NewAppPresenter(tui.StartupOptions{Path: path, WorkingDir: root})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Resize(80, 20)
	if err := p.Chapter(tui.ShowChapters, 0); err != nil {
		t.Fatal(err)
	}
	if state := p.Chapters(); !state.Open || state.Selected != "First Chapter" {
		t.Fatalf("initial chapter state = %+v", state)
	}
	for _, ch := range "/second" {
		if err := p.Chapter(tui.EditChapterQuery, ch); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		if err := p.Chapter(tui.SelectChapter, 0); err != nil {
			t.Fatal(err)
		}
	}
	if p.Chapters().Open || p.Reading().Position.Offset <= 0 {
		t.Fatalf("chapter did not navigate and close: %+v, %+v", p.Chapters(), p.Reading())
	}
	if err := p.BookDialog(tui.ShowRecentBooks); err != nil {
		t.Fatal(err)
	}
	if state := p.Books(); !state.Open || state.Title != "Recent books" {
		t.Fatalf("book dialog state = %+v", state)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := p.BookDialog(tui.SelectBook); err != nil {
		t.Fatal(err)
	}
	if state := p.Books(); !state.Open || state.Message == "" {
		t.Fatalf("opening a missing recent = %+v", state)
	}
	if err := p.BookDialog(tui.DismissBookDialog); err != nil {
		t.Fatal(err)
	}
	if p.Books().Open {
		t.Fatal("book dialog remained open")
	}
}

func TestPresenterLibraryRegistrationSearchAndGroupReturn(t *testing.T) {
	root := presenterHome(t)
	bookDir := filepath.Join(root, "books")
	if err := os.Mkdir(bookDir, 0700); err != nil {
		t.Fatal(err)
	}
	// INPX indexing reports stage percentages. Filesystem indexing is indeterminate.
	catalog, err := os.Create(filepath.Join(bookDir, "catalog.inpx"))
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	archive := zip.NewWriter(catalog)
	for name, content := range map[string]string{
		"structure.info": "AUTHOR;TITLE;FILE;EXT;FOLDER",
		"catalog.inp":    "Ada\x04Alpha\x04alpha\x04fb2\x04books.zip\nAda\x04Beta\x04beta\x04fb2\x04books.zip\n",
	} {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := catalog.Close(); err != nil {
		t.Fatal(err)
	}
	p, err := tui.NewAppPresenter(tui.StartupOptions{Resume: true, StartDir: bookDir})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Resize(80, 24)
	bookInput := func(action tui.BookDialogAction) {
		t.Helper()
		if err := p.BookDialog(action); err != nil {
			t.Fatal(err)
		}
	}
	input := func(action tui.LibraryAction, character rune) {
		t.Helper()
		if err := p.LibraryInput(action, character); err != nil {
			t.Fatal(err)
		}
	}
	wait := func(ready func(tui.LibraryState) bool) {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			p.ApplyPending()
			if state := p.Library(); ready(state) {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("library did not reach expected state: %+v", p.Library())
	}

	bookInput(tui.ShowFileSystem)
	input(tui.RegisterLibrary, 0)
	if !p.Library().Registering {
		t.Fatal("registration did not open")
	}
	bookInput(tui.DismissBookDialog)
	bookInput(tui.ShowLibrary)
	if state := p.Books(); !state.Open || state.Title != "File System" || !p.Library().Registering {
		t.Fatalf("book dialog acted behind the registration form: %+v", state)
	}
	for _, ch := range "Reading room" {
		input(tui.EditLibraryText, ch)
	}
	input(tui.ConfirmLibraryRegistration, 0)
	bookInput(tui.DismissBookDialog)
	bookInput(tui.ShowLibrary)
	if state := p.Books(); state.Title != "Library" || state.Selected != "Reading room" {
		t.Fatalf("registered library = %+v", state)
	}
	bookInput(tui.SelectBook)
	if !p.Library().Indexing {
		t.Fatal("opening the library did not start indexing")
	}
	input(tui.EditLibraryText, 'Z')
	bookInput(tui.SelectBook)
	if state := p.Library(); !state.Indexing || state.Query != "Z" {
		t.Fatalf("repeated book selection replaced the pending library: %+v", state)
	}
	bookInput(tui.DismissBookDialog)
	bookInput(tui.ShowFileSystem)
	bookInput(tui.ShowRecentBooks)
	if state := p.Books(); !state.Open || state.Title != "Library" || state.Selected != "Reading room" {
		t.Fatalf("book dialog acted behind the library screen: %+v", state)
	}
	input(tui.DismissLibrary, 0)
	p.ApplyPending()
	if p.Library().Open {
		t.Fatal("dismissed library was restored by a worker")
	}
	if state := p.Books(); !state.Open || state.Title != "Library" || state.Selected != "Reading room" {
		t.Fatalf("closing the library did not restore its parent selection: %+v", state)
	}
	bookInput(tui.SelectBook)
	// Observe the worker's progress before accepting its completion event.
	deadline := time.Now().Add(4 * time.Second)
	for p.Library().IndexProgress.Percent != 100 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if state := p.Library(); !state.Indexing || state.IndexProgress != (library.IndexProgress{Stage: library.IndexBuilding, Percent: 100}) {
		t.Fatalf("completed index progress awaiting publication = %+v", state)
	}
	wait(func(s tui.LibraryState) bool { return s.Open && !s.Indexing })
	input(tui.NextLibraryTab, 0)
	input(tui.EditLibraryText, 'Z')
	input(tui.DeleteLibraryCharacter, 0)
	for _, ch := range "Ada" {
		input(tui.EditLibraryText, ch)
	}
	wait(func(s tui.LibraryState) bool {
		return !s.Searching && len(s.Results) == 1 && s.Results[0] == "Ada"
	})
	input(tui.SelectLibraryResult, 0)
	wait(func(s tui.LibraryState) bool { return s.Group == "Ada" && len(s.Results) == 2 })
	input(tui.NextLibraryResult, 0)
	input(tui.LibrarySortShortcut, 0)
	if state := p.Library(); !state.SortOpen || state.SelectedSortOrder != "Author" {
		t.Fatalf("initial sort choice = %+v", state)
	}
	input(tui.NextLibraryResult, 0)
	if state := p.Library(); state.SelectedSortOrder != "Series" || state.SortOrder != "Author" {
		t.Fatalf("highlighted sort choice = %+v", state)
	}
	input(tui.SelectLibraryResult, 0)
	wait(func(s tui.LibraryState) bool { return !s.Searching && s.SortOrder == "Series" })
	input(tui.SelectLibraryResult, 0)
	if state := p.Library(); len(state.BookActions) != 3 || state.SelectedBookAction != "Open book" {
		t.Fatalf("book actions = %+v", state)
	}
	input(tui.NextLibraryResult, 0)
	input(tui.NextLibraryResult, 0)
	if state := p.Library(); state.SelectedBookAction != "Go to Ada" {
		t.Fatalf("highlighted book action = %+v", state)
	}
	input(tui.DismissLibrary, 0)
	input(tui.DismissLibrary, 0)
	if state := p.Library(); state.Group != "" || state.Query != "Ada" || state.Selected != "Ada" {
		t.Fatalf("restored parent list = %+v", state)
	}
}

func TestPresenterThemeHelpAndVisibleSelection(t *testing.T) {
	root := presenterHome(t)
	path := filepath.Join(root, "selection.fb2")
	const content = `<FictionBook><body><section><p>é界z and the rest of the passage.</p></section></body></FictionBook>`
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := tui.NewAppPresenter(tui.StartupOptions{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Resize(80, 20)

	p.ThemePicker(tui.ShowThemes)
	confirmed := p.Themes().Confirmed
	p.ThemePicker(tui.NextTheme)
	preview := p.Themes()
	if !preview.Open || preview.Active == confirmed || preview.Confirmed != confirmed {
		t.Fatalf("theme preview = %+v", preview)
	}
	p.HelpInput(tui.ToggleHelp)
	p.ThemePicker(tui.ConfirmTheme)
	if p.Help() == "" || p.Themes() != preview {
		t.Fatalf("help did not block theme confirmation: help=%q theme=%+v", p.Help(), p.Themes())
	}
	p.HelpInput(tui.DismissHelp)
	p.ThemePicker(tui.ConfirmTheme)
	if state := p.Themes(); state.Open || state.Confirmed != preview.Active {
		t.Fatalf("confirmed theme = %+v", state)
	}
	resumed, err := tui.NewAppPresenter(tui.StartupOptions{Resume: true})
	if err != nil {
		t.Fatal(err)
	}
	defer resumed.Close()
	if state := resumed.Themes(); state.Confirmed != preview.Active {
		t.Fatalf("restored theme = %+v", state)
	}

	p.SelectionInput(tui.StartSelection, false)
	before := p.Selection()
	p.SelectionInput(tui.SelectionRight, true)
	if after := p.Selection(); !after.Active || after.Text != "é" || after.Column != before.Column+2 {
		t.Fatalf("selection over a grapheme: before=%+v after=%+v", before, after)
	}
	p.SelectionInput(tui.SelectionRight, true)
	if state := p.Selection(); state.Text != "é界" || state.Column != before.Column+4 {
		t.Fatalf("selection over a wide grapheme = %+v", state)
	}
	selected := p.Selection()
	p.HelpInput(tui.ToggleHelp)
	p.SelectionInput(tui.SelectionRight, true)
	if p.Help() != "Selection" || p.Selection() != selected {
		t.Fatalf("selection help = %q, selection = %+v", p.Help(), p.Selection())
	}
	p.HelpInput(tui.DismissHelp)
	if p.Help() != "" || p.Selection() != selected {
		t.Fatalf("after dismissing help = %q, selection = %+v", p.Help(), p.Selection())
	}
	p.Resize(70, 19)
	if p.Selection().Active {
		t.Fatal("selection remained after reflow")
	}
}

func TestPresenterNarrationConfirmationProgressAndCancellation(t *testing.T) {
	root := presenterHome(t)
	path := filepath.Join(root, "narration.fb2")
	content := "<FictionBook><body><section>" +
		strings.Repeat("<p>A sentence to read aloud.</p>", 80) + "</section></body></FictionBook>"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	stopped := make(chan struct{})
	beginPlayback := make(chan struct{})
	play := func(ctx context.Context, playback *piper.Playback, language string, offset int,
		next func() (tts.Sentence, bool), ready func(), highlight func(tts.Source), download piper.DownloadUI) error {
		defer close(stopped)
		const size = 8 << 20
		if !download.Confirm(ctx, size) {
			return ctx.Err()
		}
		download.Progress(piper.DownloadProgress{Received: size / 2, Total: size})
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-beginPlayback:
		}
		download.Completed()
		ready()
		if sentence, ok := next(); ok {
			highlight(sentence.Source)
		}
		<-ctx.Done()
		return ctx.Err()
	}
	p, err := tui.NewAppPresenter(tui.StartupOptions{Path: path, PlayNarration: play})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Resize(80, 20)
	if err := p.NarrationInput(tui.ToggleNarration); err != nil {
		t.Fatal(err)
	}
	wait := func(ready func(tui.NarrationState) bool) {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			p.ApplyPending()
			if state := p.Narration(); ready(state) {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("narration did not reach expected state: %+v", p.Narration())
	}
	if !p.Narration().Active {
		t.Fatal("narration did not start")
	}
	wait(func(s tui.NarrationState) bool {
		return s.AwaitingDownload && s.DownloadPrompt == "Download 8.0 MiB for TTS?"
	})
	if err := p.NarrationInput(tui.AllowNarrationDownload); err != nil {
		t.Fatal(err)
	}
	wait(func(s tui.NarrationState) bool { return !s.AwaitingDownload && s.Download.Received == 4<<20 })
	close(beginPlayback)
	wait(func(s tui.NarrationState) bool { return s.Playing && s.Highlight.End > s.Highlight.Start })
	if err := p.NarrationInput(tui.ToggleNarrationPause); err != nil {
		t.Fatal(err)
	}
	if !p.Narration().Paused {
		t.Fatal("playback did not pause")
	}
	if err := p.NarrationInput(tui.CancelNarration); err != nil {
		t.Fatal(err)
	}
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("narration worker did not observe cancellation")
	}
	p.ApplyPending()
	if state := p.Narration(); state.Active || state.Playing || state.AwaitingDownload {
		t.Fatalf("narration after cancellation = %+v", state)
	}
}

func TestPresenterNarrationRetainsFinalSpreadProgressInTinyViewport(t *testing.T) {
	root := presenterHome(t)
	path := filepath.Join(root, "narration-spread.fb2")
	content := "<FictionBook><body><section>" +
		strings.Repeat("<p>A sentence to read aloud.</p>", 34) + "</section></body></FictionBook>"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	speakAfterResize := make(chan struct{})
	play := func(ctx context.Context, _ *piper.Playback, _ string, _ int,
		next func() (tts.Sentence, bool), ready func(), highlight func(tts.Source), _ piper.DownloadUI) error {
		ready()
		if sentence, ok := next(); ok {
			highlight(sentence.Source)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-speakAfterResize:
		}
		if sentence, ok := next(); ok {
			highlight(sentence.Source)
		}
		<-ctx.Done()
		return ctx.Err()
	}

	p, err := tui.NewAppPresenter(tui.StartupOptions{Path: path, PlayNarration: play})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Resize(80, 24)
	if err := p.TurnPage(1); err != nil {
		t.Fatal(err)
	}
	before := p.Reading()
	if before.CurrentPage != 3 || before.TotalPages != 4 || before.Visible != 2 {
		t.Fatalf("fixture should be on the final two-page spread: %+v", before)
	}
	journalProgress := func() float64 {
		t.Helper()
		recents, err := history.Recents()
		if err != nil || len(recents) != 1 || recents[0].ProgressPercent == nil {
			t.Fatalf("reading journal = %+v, %v", recents, err)
		}
		return *recents[0].ProgressPercent
	}
	if got := journalProgress(); got != 100 {
		t.Fatalf("progress on the final spread = %g, want 100", got)
	}
	if err := p.NarrationInput(tui.ToggleNarration); err != nil {
		t.Fatal(err)
	}
	waitForPhrase := func(after int) tts.Span {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			p.ApplyPending()
			if state := p.Narration(); state.Playing && state.Highlight.End > state.Highlight.Start && state.Highlight.Start > after {
				return state.Highlight
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("no playback highlight after offset %d: %+v", after, p.Narration())
		return tts.Span{}
	}
	first := waitForPhrase(-1)
	p.Resize(4, 3)
	close(speakAfterResize)
	waitForPhrase(first.Start)

	if reading, progress := p.Reading(), journalProgress(); reading.Position != before.Position || progress != 100 {
		t.Fatalf("a same-page phrase changed the persisted position or final-spread progress: before=%+v after=%+v progress=%g", before, reading, progress)
	}
}

func TestPresenterReadingRows(t *testing.T) {
	root := presenterHome(t)
	path := filepath.Join(root, "reading-rows.fb2")
	content := "<FictionBook><body><section><p>A passage.</p></section></body></FictionBook>"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := tui.NewAppPresenter(tui.StartupOptions{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Resize(80, 24)
	rows := p.ReadingRows(1, 36)
	if len(rows) != 1 || rows[0] != "  A passage." {
		t.Fatalf("ordinary reading rows = %q", rows)
	}
	if got := p.ReadingRows(2, 36); len(got) != 0 {
		t.Fatalf("rows after the last page = %q", got)
	}
}

func TestPresenterDeclinesNarrationDownload(t *testing.T) {
	root := presenterHome(t)
	path := filepath.Join(root, "decline-download.fb2")
	content := "<FictionBook><body><section><p>A passage.</p></section></body></FictionBook>"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	play := func(ctx context.Context, _ *piper.Playback, _ string, _ int,
		_ func() (tts.Sentence, bool), _ func(), _ func(tts.Source), download piper.DownloadUI) error {
		if download.Confirm(ctx, 1<<20) {
			return fmt.Errorf("download unexpectedly approved")
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return piper.ErrDownloadDeclined
	}
	p, err := tui.NewAppPresenter(tui.StartupOptions{Path: path, PlayNarration: play})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Resize(80, 24)
	if err := p.NarrationInput(tui.ToggleNarration); err != nil {
		t.Fatal(err)
	}
	wait := func(ready func(tui.NarrationState) bool) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			p.ApplyPending()
			if state := p.Narration(); ready(state) {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("narration did not reach expected state: %+v", p.Narration())
	}
	wait(func(s tui.NarrationState) bool { return s.AwaitingDownload })
	if err := p.NarrationInput(tui.DeclineNarrationDownload); err != nil {
		t.Fatal(err)
	}
	wait(func(s tui.NarrationState) bool {
		return !s.Active && s.Status == "TTS: Piper download declined"
	})
}

func TestPresenterNarrationResumesDeferredSeekAfterTinyResize(t *testing.T) {
	root := presenterHome(t)
	path := filepath.Join(root, "preview-resize.fb2")
	content := "<FictionBook><body><section><p>A sentence. Another sentence.</p></section></body></FictionBook>"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	started := make(chan int, 2)
	play := func(ctx context.Context, _ *piper.Playback, _ string, offset int,
		_ func() (tts.Sentence, bool), ready func(), _ func(tts.Source), _ piper.DownloadUI) error {
		started <- offset
		ready()
		<-ctx.Done()
		return ctx.Err()
	}
	p, err := tui.NewAppPresenter(tui.StartupOptions{Path: path, PlayNarration: play})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Resize(80, 24)
	if err := p.NarrationInput(tui.ToggleNarration); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("initial narration did not start")
	}
	if err := p.NarrationInput(tui.NextNarrationPhrase); err != nil {
		t.Fatal(err)
	}
	preview := p.Narration()
	if !preview.Active || preview.Highlight.Start <= 0 {
		t.Fatalf("seek did not create a preview: %+v", preview)
	}
	p.ThemePicker(tui.ShowThemes)
	if !p.Themes().Open {
		t.Fatal("theme picker did not open")
	}

	// Let the preview's selection and fade finish while Themes blocks playback.
	time.Sleep(1300 * time.Millisecond)
	p.ApplyPending()
	select {
	case <-started:
		t.Fatal("preview resumed with Themes open")
	default:
	}
	reading := p.Reading()
	p.Resize(4, 3)
	if p.Themes().Open || p.Reading() != reading {
		t.Fatalf("resize did not close Themes and retain pagination: %+v, %+v", p.Themes(), p.Reading())
	}

	// Resizing must schedule the deferred fade. Applying events sooner could
	// independently schedule it and hide a missed transition during resize.
	time.Sleep(500 * time.Millisecond)
	p.ApplyPending()
	select {
	case offset := <-started:
		if offset != preview.Highlight.Start {
			t.Fatalf("resumed narration at %d, want %d", offset, preview.Highlight.Start)
		}
	case <-time.After(time.Second):
		t.Fatal("deferred narration preview did not resume after Themes closed on resize")
	}
}

func TestMOBIFileSystemRetry(t *testing.T) {
	root := presenterHome(t)
	dir := filepath.Join(root, "books")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	good := mobitest.Book{Title: "Good", Text: [][]byte{[]byte("<p>Text</p>")}}
	path := good.Write(t, dir, "good.mobi")
	broken := mobitest.Book{Title: "Broken", Text: good.Text, Length: 100}
	broken.Write(t, dir, "broken.mobi")
	p, err := tui.NewAppPresenter(tui.StartupOptions{Path: path, WorkingDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Resize(80, 24)
	before := p.Reading()
	for _, action := range []tui.BookDialogAction{tui.ShowFileSystem, tui.NextBook, tui.SelectBook} {
		if err := p.BookDialog(action); err != nil {
			t.Fatal(err)
		}
	}
	if state := p.Books(); !state.Open || state.Message == "" || !strings.Contains(state.Selected, "Broken") || p.Reading().Position != before.Position {
		t.Fatalf("failed open = %+v, reading = %+v", state, p.Reading())
	}
	if recents, err := history.Recents(); err != nil || len(recents) != 1 || recents[0].Path != path {
		t.Fatalf("history = %+v, %v", recents, err)
	}
	broken.Length = 0
	broken.Write(t, dir, "broken.mobi")
	if err := p.BookDialog(tui.SelectBook); err != nil {
		t.Fatal(err)
	}
	if state := p.Books(); state.Open {
		t.Fatalf("retry = %+v", state)
	}
	if recents, err := history.Recents(); err != nil || len(recents) != 2 || recents[0].Title != "Broken" {
		t.Fatalf("history = %+v, %v", recents, err)
	}
}

func TestIndependentFileSystemPreservesContextOnOpenError(t *testing.T) {
	root := presenterHome(t)
	dir := filepath.Join(root, "books")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	good := filepath.Join(dir, "good.fb2")
	broken := filepath.Join(dir, "broken.fb2")
	for path, content := range map[string]string{
		good:   "<FictionBook><body><section><p>A good book</p></section></body></FictionBook>",
		broken: "<FictionBook>",
	} {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	p, err := tui.NewAppPresenter(tui.StartupOptions{Path: good, WorkingDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Resize(80, 20)
	act := func(action tui.BookDialogAction) {
		t.Helper()
		if err := p.BookDialog(action); err != nil {
			t.Fatal(err)
		}
	}
	act(tui.ShowFileSystem)
	act(tui.NextBook)
	act(tui.SelectBook)
	files := p.Books()
	if files.Title != "File System" || files.Message == "" || !strings.Contains(files.Selected, "broken") {
		t.Fatalf("opening the malformed file produced %+v", files)
	}
	act(tui.ShowRecentBooks)
	if active := p.Books(); active != files {
		t.Fatalf("direct Recent books action displaced File System: %+v, want %+v", active, files)
	}
	act(tui.DismissBookDialog)
	if p.Books().Open {
		t.Fatal("dismissing File System should return to the reader")
	}
}

func libraryTabFixture(t *testing.T) (*tui.AppPresenter, func(tui.LibraryAction, rune), func(func(tui.LibraryState) bool)) {
	t.Helper()
	root := presenterHome(t)
	dir := filepath.Join(root, "books")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for i, title := range []string{"Common Alpha", "Common Beta"} {
		path := filepath.Join(dir, fmt.Sprintf("book%d.fb2", i))
		content := fmt.Sprintf("<FictionBook><description><title-info><book-title>%s</book-title><author><first-name>Writer</first-name></author></title-info></description><body><p>Text</p></body></FictionBook>", title)
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	registry, err := library.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Add(context.Background(), dir, "Catalog"); err != nil {
		t.Fatal(err)
	}
	p, err := tui.NewAppPresenter(tui.StartupOptions{Resume: true, WorkingDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	p.Resize(80, 20)
	for _, action := range []tui.BookDialogAction{tui.ShowLibrary, tui.SelectBook} {
		if err := p.BookDialog(action); err != nil {
			t.Fatal(err)
		}
	}
	await := func(ready func(tui.LibraryState) bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			p.ApplyPending()
			if ready(p.Library()) {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("library operation timed out: %+v", p.Library())
	}
	input := func(action tui.LibraryAction, ch rune) {
		t.Helper()
		if err := p.LibraryInput(action, ch); err != nil {
			t.Fatal(err)
		}
	}
	await(func(state tui.LibraryState) bool { return state.Open && !state.Indexing })
	for _, ch := range "Common" {
		input(tui.EditLibraryText, ch)
	}
	await(func(state tui.LibraryState) bool { return !state.Searching && len(state.Results) == 2 })
	input(tui.NextLibraryResult, 0)
	input(tui.NextLibraryResult, 0)
	return p, input, await
}

func TestLibraryTabsRestoreQueryResultsAndSelection(t *testing.T) {
	p, input, await := libraryTabFixture(t)
	all := p.Library()
	if !strings.HasSuffix(all.Selected, "Common Beta") {
		t.Fatalf("selection before switching = %+v, want Common Beta", all)
	}
	input(tui.NextLibraryTab, 0)
	for range "Common" {
		input(tui.DeleteLibraryCharacter, 0)
	}
	for _, ch := range "Writer" {
		input(tui.EditLibraryText, ch)
	}
	await(func(state tui.LibraryState) bool { return !state.Searching && len(state.Results) == 1 })
	input(tui.PreviousLibraryTab, 0)
	if restored := p.Library(); restored.Query != all.Query || restored.Tab != all.Tab || restored.Searching ||
		restored.Selected != all.Selected || len(restored.Results) != len(all.Results) {
		t.Fatalf("returning to All yielded %+v, want %+v", restored, all)
	}
	input(tui.PreviousLibraryResult, 0)
	if state := p.Library(); !strings.HasSuffix(state.Selected, "Common Alpha") {
		t.Fatalf("result focus was not restored: %+v", state)
	}
}

func TestPendingSortRetainsSelectionAcrossLibraryTabSwitch(t *testing.T) {
	p, input, await := libraryTabFixture(t)
	selected := p.Library().Selected
	input(tui.LibrarySortShortcut, 0)
	input(tui.NextLibraryResult, 0)
	input(tui.NextLibraryResult, 0)
	input(tui.SelectLibraryResult, 0)
	if state := p.Library(); !state.Searching || state.SortOrder != "Title" {
		t.Fatalf("sort was not pending before switching: %+v", state)
	}
	input(tui.NextLibraryTab, 0)
	if state := p.Library(); state.Tab != "Authors" {
		t.Fatalf("switched to %+v, want Authors", state)
	}
	input(tui.PreviousLibraryTab, 0)
	await(func(state tui.LibraryState) bool { return !state.Searching && len(state.Results) == 2 })
	if state := p.Library(); state.Selected != selected || state.SortOrder != "Title" {
		t.Fatalf("sort after returning selected %+v, want %q by Title", state, selected)
	}
}

func TestBookmarkBookSwitch(t *testing.T) {
	dir := filepath.Join(presenterHome(t), "books")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(dir, "first.fb2")
	for path, body := range map[string]string{
		first:                            "<FictionBook><body><p>same text</p></body></FictionBook>",
		filepath.Join(dir, "broken.fb2"): "<FictionBook>",
		filepath.Join(dir, "second.fb2"): "<FictionBook><body><p>same text</p></body></FictionBook>",
	} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	r, err := tui.NewAppPresenter(tui.StartupOptions{Path: first, WorkingDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	r.Resize(80, 24)
	r.SelectionInput(tui.StartSelection, false)
	r.SelectionInput(tui.SelectionLineEnd, true)
	if !r.BookmarkSelection() {
		t.Fatal("save first mark")
	}
	if !r.Selection().Active || r.Selection().Text != "" {
		t.Fatal("bookmark did not leave the reader ready to select again")
	}
	r.SelectionInput(tui.EndSelection, false)
	input := func(actions ...tui.BookDialogAction) {
		t.Helper()
		for _, action := range actions {
			if err := r.BookDialog(action); err != nil {
				t.Fatal(err)
			}
		}
	}
	input(tui.ShowFileSystem, tui.NextBook, tui.SelectBook)
	if !r.Books().Open || r.Books().Message == "" || len(r.BookmarkPassages()) != 1 {
		t.Fatal("failed open lost bookmark")
	}
	input(tui.NextBook, tui.NextBook, tui.SelectBook)
	if r.Books().Open || len(r.BookmarkPassages()) != 0 {
		t.Fatal("second book inherited first bookmark")
	}
	input(tui.ShowRecentBooks, tui.NextBook, tui.SelectBook)
	if got := r.BookmarkPassages(); len(got) != 1 || got[0].Text != "same text" {
		t.Fatalf("restored bookmarks = %v", got)
	}
}

func TestFileSystemChildRoundTrip(t *testing.T) {
	presenterHome(t)
	root := t.TempDir()
	child := filepath.Join(root, "child")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"notes.txt", "story.fb2"} {
		if err := os.WriteFile(filepath.Join(child, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	p, err := tui.NewAppPresenter(tui.StartupOptions{Resume: true, StartDir: root})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Resize(80, 24)
	check := func(action tui.BookDialogAction, selected string) {
		t.Helper()
		if err := p.BookDialog(action); err != nil {
			t.Fatal(err)
		}
		if got := p.Books(); !got.Open || got.Title != "File System" || got.Selected != selected || got.Message != "" {
			t.Fatalf("after %v got %+v, want %q selected", action, got, selected)
		}
	}
	check(tui.ShowFileSystem, "../")
	check(tui.PreviousBook, "./")
	check(tui.SelectBook, "./")
	check(tui.ToggleFileNames, "./")
	check(tui.NextBook, "../")
	check(tui.NextBook, "child/")
	check(tui.SelectBook, "../")
	check(tui.NextBook, "story.fb2")
	check(tui.BrowseParentDirectory, "../")
	check(tui.NextBook, "child/")
}

func TestFileSystemPreferenceFailurePreservesSelection(t *testing.T) {
	state := presenterHome(t)
	dir := t.TempDir()
	for name, title := range map[string]string{"a.fb2": "Zulu", "z.fb2": "Alpha"} {
		body := "<FictionBook><description><title-info><book-title>" + title + "</book-title></title-info></description><body><p>Reader text.</p></body></FictionBook>"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	p, err := tui.NewAppPresenter(tui.StartupOptions{Resume: true, StartDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Resize(80, 24)
	check := func(action tui.BookDialogAction, selected string, failed bool) {
		t.Helper()
		if err := p.BookDialog(action); err != nil {
			t.Fatal(err)
		}
		if got := p.Books(); !got.Open || got.Selected != selected || (got.Message != "") != failed {
			t.Fatalf("after %v got %+v, want %q, diagnostic %t", action, got, selected, failed)
		}
	}
	check(tui.ShowFileSystem, "../", false)
	check(tui.NextBook, "Alpha", false)
	blocked := filepath.Join(dir, "a.fb2")
	for _, key := range []string{"XDG_STATE_HOME", "LOCALAPPDATA", "HOME", "USERPROFILE"} {
		t.Setenv(key, blocked)
	}
	check(tui.ToggleFileNames, "Alpha", true)
	check(tui.NextBook, "Zulu", false)
	check(tui.PreviousBook, "Alpha", false)
	for _, key := range []string{"XDG_STATE_HOME", "LOCALAPPDATA", "HOME", "USERPROFILE"} {
		t.Setenv(key, state)
	}
	check(tui.ToggleFileNames, "z.fb2", false)
	check(tui.PreviousBook, "a.fb2", false)
	check(tui.NextBook, "z.fb2", false)
	if startup, err := history.ReadStartup(nil); err != nil || !startup.ShowFilename {
		t.Fatalf("saved filename preference = %+v, %v", startup, err)
	}
	if err := p.BookDialog(tui.SelectBook); err != nil {
		t.Fatal(err)
	}
	if p.Books().Open || !p.Reading().Loaded {
		t.Fatalf("opening selected book left %+v and reader %+v", p.Books(), p.Reading())
	}
	if recents, err := history.Recents(); err != nil || len(recents) != 1 || recents[0].Path != filepath.Join(dir, "z.fb2") {
		t.Fatalf("opened book history = %+v, %v", recents, err)
	}
}

func TestFileSystemFavorites(t *testing.T) {
	state := presenterHome(t)
	base := t.TempDir()
	root := filepath.Join(base, "Books")
	child := filepath.Join(root, "Novels")
	if err := os.MkdirAll(child, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "story.fb2"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	start := func() *tui.AppPresenter {
		p, err := tui.NewAppPresenter(tui.StartupOptions{Resume: true, StartDir: root})
		if err != nil {
			t.Fatal(err)
		}
		p.Resize(80, 24)
		return p
	}
	p := start()
	input := func(actions ...tui.BookDialogAction) {
		t.Helper()
		for _, action := range actions {
			if err := p.BookDialog(action); err != nil {
				t.Fatal(err)
			}
		}
	}
	input(tui.ShowFileSystem, tui.ShowFavorites)
	if got := p.Favorites(); !got.Active || len(got.Paths) != 0 {
		t.Fatalf("empty favorites = %+v", got)
	}
	p.FavoriteInput(favorites.Open, 0)
	if !p.Favorites().Active {
		t.Fatal("empty list accepted Enter")
	}
	p.FavoriteInput(favorites.Close, 0)
	input(tui.AddFavorite, tui.PreviousBook, tui.AddFavorite, tui.NextBook, tui.NextBook)
	t.Setenv("XDG_STATE_HOME", filepath.Join(root, "story.fb2"))
	input(tui.AddFavorite)
	if got := p.Books(); got.Selected != "Novels/" || got.Message == "" {
		t.Fatalf("failed add = %+v", got)
	}
	input(tui.ShowFavorites)
	if p.Favorites().Active || p.Books().Message == "" {
		t.Fatal("failed read displaced picker")
	}
	t.Setenv("XDG_STATE_HOME", state)
	input(tui.AddFavorite, tui.AddFavorite, tui.NextBook, tui.AddFavorite)
	if got, err := history.Favorites(); err != nil || !slices.Equal(got, []string{base, root, child}) {
		t.Fatalf("saved = %v, %v", got, err)
	}
	input(tui.ShowFavorites, tui.PreviousBook)
	if got := p.Favorites(); got.Selected != root || p.Books().Selected != "story.fb2" {
		t.Fatalf("overlaid picker = %+v, %+v", got, p.Books())
	}
	p.FavoriteInput(favorites.Close, 0)
	if p.Books().Selected != "story.fb2" {
		t.Fatal("return changed selection")
	}
	p.Close()
	p = start()
	defer p.Close()
	input(tui.ShowFileSystem, tui.ShowFavorites)
	if got := p.Favorites(); got.Selected != root || len(got.Paths) != 3 || p.Reading().Loaded {
		t.Fatalf("restart = %+v", got)
	}
	p.FavoriteInput(favorites.Next, 0)
	if err := os.Remove(child); err != nil {
		t.Fatal(err)
	}
	p.FavoriteInput(favorites.Open, 0)
	if got := p.Favorites(); got.Selected != child || got.Message == "" || p.Books().Selected != "../" {
		t.Fatalf("failed browse = %+v", got)
	}
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(child, "Nested"), 0700); err != nil {
		t.Fatal(err)
	}
	p.FavoriteInput(favorites.Open, 0)
	input(tui.NextBook)
	if p.Favorites().Active || p.Books().Selected != "Nested/" {
		t.Fatalf("retry = %+v", p.Books())
	}
}

func TestFavoritesRemoval(t *testing.T) {
	state := presenterHome(t)
	base := t.TempDir()
	paths := []string{filepath.Join(base, "a"), filepath.Join(base, "b"), filepath.Join(base, "c")}
	for _, path := range paths {
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		if _, err := history.AddFavorite(path); err != nil {
			t.Fatal(err)
		}
	}
	p, err := tui.NewAppPresenter(tui.StartupOptions{Resume: true, StartDir: base})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Resize(80, 24)
	for _, action := range []tui.BookDialogAction{tui.ShowFileSystem, tui.ShowFavorites} {
		if err := p.BookDialog(action); err != nil {
			t.Fatal(err)
		}
	}
	input := func(actions ...favorites.Action) {
		for _, action := range actions {
			p.FavoriteInput(action, 0)
		}
	}
	input(favorites.Remove)
	if got := p.Favorites(); got.Confirming != paths[0] {
		t.Fatalf("question = %+v", got)
	}
	input(favorites.Next, favorites.CancelRemove, favorites.ConfirmRemove)
	if got := p.Favorites(); got.Selected != paths[0] || len(got.Paths) != 3 || got.Confirming != "" {
		t.Fatalf("cancel = %+v", got)
	}
	t.Setenv("XDG_STATE_HOME", filepath.Join(base, "blocked"))
	if err := os.WriteFile(filepath.Join(base, "blocked"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	input(favorites.Remove, favorites.ConfirmRemove)
	if got := p.Favorites(); got.Selected != paths[0] || len(got.Paths) != 3 || got.Message == "" {
		t.Fatalf("write failure = %+v", got)
	}
	t.Setenv("XDG_STATE_HOME", state)
	input(favorites.Remove, favorites.ConfirmRemove)
	if got := p.Favorites(); got.Selected != paths[1] || len(got.Paths) != 2 {
		t.Fatalf("first = %+v", got)
	}
	if err := os.Remove(paths[2]); err != nil {
		t.Fatal(err)
	}
	input(favorites.Next, favorites.Open, favorites.Remove, favorites.ConfirmRemove)
	if got := p.Favorites(); got.Selected != paths[1] || len(got.Paths) != 1 {
		t.Fatalf("last = %+v", got)
	}
	input(favorites.Remove, favorites.ConfirmRemove, favorites.Remove, favorites.Open)
	if got := p.Favorites(); !got.Active || len(got.Paths) != 0 || got.Confirming != "" {
		t.Fatalf("empty = %+v", got)
	}
	if got, err := history.Favorites(); err != nil || len(got) != 0 {
		t.Fatalf("remaining = %v, %v", got, err)
	}
	for _, path := range paths[:2] {
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
	}
}
