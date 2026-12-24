//go:build linux

package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ader/internal/book"
	"ader/internal/history"
	"ader/internal/library"
	"ader/internal/tui/libraryui"

	"github.com/jroimartin/gocui"
	"github.com/nsf/termbox-go"
)

func queueResizeAndKey(t *testing.T, gui *chapterModalGUI, height int, key string) {
	t.Helper()
	// Hold dispatch while the PTY poller queues the resize and the following key.
	paused, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	gui.g.Update(func(*gocui.Gui) error {
		close(paused)
		<-release
		return nil
	})
	select {
	case <-paused:
	case <-time.After(5 * time.Second):
		t.Fatal("event dispatcher did not pause")
	}
	setRealGUITerminalSize(t, 80, height)
	time.Sleep(20 * time.Millisecond)
	writeRealGUIInput(t, gui.master, key, "queue input behind resize")
	time.Sleep(20 * time.Millisecond)
}

func TestRecentBooksPagingRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestRecentBooksPagingRealGUI", func(t *testing.T) {
		t.Setenv("XDG_STATE_HOME", t.TempDir())
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		p, err := NewAppPresenter(StartupOptions{Resume: true})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		gui := startChapterModalGUI(t, p)
		waitRealGUI(t, gui.g, gui.loop, "reader", func() bool { return chapterCurrentViewName(gui.g) == readerRoute })
		dir := t.TempDir()
		add := func(first, last int) {
			for i := first; i >= last; i-- {
				title := fmt.Sprintf("Book %02d", i)
				session, _, err := history.OpenBook(book.Location{Path: filepath.Join(dir, title+".fb2")}, "", title)
				if err != nil {
					t.Fatal(err)
				}
				if err := session.Close(); err != nil {
					t.Fatal(err)
				}
			}
		}
		check := func(keys, selected, first, last, bar, arrows string) {
			t.Helper()
			gui.send(t, keys, "Recent books "+selected)
			realGUIUpdate(t, gui.g, gui.loop, "inspect Recent books", func() bool {
				state := p.Books()
				text := realGUIFrameText(gui.g, OpenView)
				frame := realGUIFrameText(gui.g, OpenView+"-frame")
				if state.Selected != selected || !strings.HasPrefix(strings.TrimSpace(text), first) || !strings.Contains(text, last) ||
					libraryScrollbarColumn(frame) != bar || !strings.HasSuffix(frame, arrows+"╯") ||
					(arrows == "" && strings.ContainsAny(frame, "↑↓")) {
					t.Errorf("keys %q: state %+v, rows %q, frame %q", keys, state, text, frame)
				}
				return true
			})
		}
		check("r"+chapterModalPgDn+chapterModalPgUp, "", "No recent books", "", "", "")
		gui.send(t, chapterModalEsc, "return to reader")
		add(35, 22)
		check("r", "Book 22", "Book 22", "Book 35", "", "")
		gui.send(t, chapterModalEsc, "return to reader")
		add(21, 1)
		check("r"+chapterModalDown+chapterModalDown, "Book 03", "Book 01", "Book 14", "╮│▓▓▓▓▓░░░░░░░░░│╯", "↓")
		check(chapterModalPgDn, "Book 17", "Book 15", "Book 28", "╮│░░░░░░▓▓▓▓▓░░░│╯", "↑↓")
		check(chapterModalPgDn, "Book 31", "Book 22", "Book 35", "╮│░░░░░░░░░▓▓▓▓▓│╯", "↑")
		check(chapterModalPgDn+chapterModalPgDn, "Book 35", "Book 22", "Book 35", "╮│░░░░░░░░░▓▓▓▓▓│╯", "↑")
		check(chapterModalEnter, "Book 35", "Book 23", "Book 35.fb2", "╮│░░░░░░░░░▓▓▓▓││╯", "↑")
		check(chapterModalPgUp, "Book 22", "Book 10", "Book 23", "╮│░░░▓▓▓▓▓░░░░░░│╯", "↑↓")
		resizeChapterModalTerminal(t, gui, 80, 7, "shrink Recent books", OpenView)
		check(chapterModalPgUp+chapterModalPgUp, "Book 16", "Book 14", "Book 16", "╮│▓░░│╯", "↑↓")
		check(strings.Repeat(chapterModalPgUp, 7), "Book 01", "Book 01", "Book 03", "╮│▓░░│╯", "↓")
		resizeChapterModalTerminal(t, gui, 80, 24, "restore a fourteen-row list", OpenView)
		queueResizeAndKey(t, gui, 7, chapterModalPgDn)
		check("", "Book 04", "Book 04", "Book 06", "╮│▓░░│╯", "↑↓")
		queueResizeAndKey(t, gui, 6, "?")
		waitRealGUI(t, gui.g, gui.loop, "reader Help after dismissal", func() bool {
			return chapterCurrentViewName(gui.g) == HelpPane && !p.Books().Open &&
				strings.Contains(realGUIFrameText(gui.g, HelpPane+"-frame"), "Reader")
		})
		gui.send(t, chapterModalEsc, "return to reader")
		waitRealGUI(t, gui.g, gui.loop, "reader owns focus after the queued resize", func() bool {
			return chapterCurrentViewName(gui.g) == readerRoute && !p.Books().Open
		})
	})
}

func TestRecentBooksDestinationRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestRecentBooksDestinationRealGUI", func(t *testing.T) {
		t.Setenv("XDG_STATE_HOME", t.TempDir())
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		p, err := NewAppPresenter(StartupOptions{Resume: true})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		gui := startChapterModalGUI(t, p)
		waitRealGUI(t, gui.g, gui.loop, "unloaded reader", func() bool { return chapterCurrentViewName(gui.g) == readerRoute })
		gui.send(t, "o"+chapterModalEnter, "open the empty Recent books destination")
		waitRealGUI(t, gui.g, gui.loop, "Recent books with its empty state", func() bool {
			return chapterCurrentViewName(gui.g) == OpenView && strings.Contains(realGUIFrameText(gui.g, OpenView+"-frame"), "[Recent books]") &&
				strings.Contains(realGUIFrameText(gui.g, OpenView), "No recent books")
		})
		gui.send(t, chapterModalTab+chapterModalLeft+chapterModalRight+"c"+chapterModalEnter, "ignore dialog switching and selection in an empty list")
		if state := realGUIUpdate(t, gui.g, gui.loop, "inspect Recent books", p.Books); !state.Open || state.Title != "Recent books" {
			t.Fatalf("empty Recent books changed after unrelated input: %+v", state)
		}
		gui.send(t, chapterModalEsc, "close Recent books")
		waitRealGUI(t, gui.g, gui.loop, "reader after closing Recent books", func() bool { return chapterCurrentViewName(gui.g) == readerRoute })

		dir := t.TempDir()
		good := filepath.Join(dir, "good.fb2")
		if err := os.WriteFile(good, []byte("<FictionBook><description><title-info><book-title>Available journal book</book-title></title-info></description><body><p>Reader body.</p></body></FictionBook>"), 0600); err != nil {
			t.Fatal(err)
		}
		for _, entry := range []struct{ file, title string }{{good, "Available journal book"}, {filepath.Join(dir, "missing.fb2"), "Missing journal book"}} {
			session, _, err := history.OpenBook(book.Location{Path: entry.file}, "Writer", entry.title)
			if err != nil {
				t.Fatal(err)
			}
			if err := session.SavePosition(history.Position{Offset: 3}, 42.5); err != nil {
				t.Fatal(err)
			}
			if err := session.Close(); err != nil {
				t.Fatal(err)
			}
		}
		gui.send(t, "o"+chapterModalEnter, "open populated Recent books")
		waitRealGUI(t, gui.g, gui.loop, "saved titles and progress", func() bool {
			text := realGUIFrameText(gui.g, OpenView)
			return p.Books().Selected == "Writer · Missing journal book" && strings.Contains(text, "Available journal book") && strings.Count(text, "42.5%") == 2
		})
		gui.send(t, chapterModalEnter, "try to open the missing book")
		waitRealGUI(t, gui.g, gui.loop, "book read diagnostic in Recent books", func() bool {
			return chapterCurrentViewName(gui.g) == OpenView && strings.Contains(p.Books().Message, "missing.fb2")
		})
		gui.send(t, chapterModalDown+chapterModalEnter, "open the available book")
		waitRealGUI(t, gui.g, gui.loop, "reader owns focus after opening a recent book", func() bool {
			return p.Reading().Loaded && chapterCurrentViewName(gui.g) == readerRoute && !chapterViewPresent(gui.g, OpenView)
		})
	})
}

func TestFileSystemPagingRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestFileSystemPagingRealGUI", func(t *testing.T) {
		t.Setenv("XDG_STATE_HOME", t.TempDir())
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		root := t.TempDir()
		for _, folder := range []string{"a", "b", "c"} {
			if err := os.Mkdir(filepath.Join(root, folder), 0700); err != nil {
				t.Fatal(err)
			}
		}
		long := "z" + strings.Repeat("x", 50) + ".fb2"
		for _, file := range []string{"broken.fb2", "d.fb2", "e.fb2", long} {
			if err := os.WriteFile(filepath.Join(root, file), []byte("invalid"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		p, err := NewAppPresenter(StartupOptions{Resume: true, StartDir: root})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		gui := startChapterModalGUI(t, p)
		resizeChapterModalTerminal(t, gui, 42, 10, "four visible rows", readerRoute)
		gui.send(t, "fm"+chapterModalPgDn+chapterModalEnter, "page to a broken book")
		waitRealGUI(t, gui.g, gui.loop, "diagnostic below three list rows", func() bool {
			return p.Books().Selected == "broken.fb2" && p.Books().Message != "" &&
				libraryScrollbarColumn(realGUIFrameText(gui.g, OpenView+"-frame")) == "╮│░▓░││╯" &&
				strings.HasSuffix(realGUIFrameText(gui.g, OpenView+"-frame"), "↑↓╯")
		})
		gui.send(t, chapterModalPgDn+"a"+chapterModalPgUp, "page to the long filename and start registration")
		waitRealGUI(t, gui.g, gui.loop, "registration owns input", func() bool {
			return chapterCurrentViewName(gui.g) == libraryAddView && p.Books().Selected == long && p.Books().Message == ""
		})
		gui.send(t, chapterModalEsc, "return to File System")
		waitRealGUI(t, gui.g, gui.loop, "long filename scrolls with a fixed format column", func() bool {
			return chapterCurrentViewName(gui.g) == OpenView && strings.Contains(realGUIFrameText(gui.g, OpenView), " "+strings.Repeat("x", 34)+" FB2") &&
				libraryScrollbarColumn(realGUIFrameText(gui.g, OpenView+"-frame")) == "╮│░░▓▓│╯"
		})
		gui.send(t, "?"+chapterModalPgUp, "open Help and isolate paging")
		waitRealGUI(t, gui.g, gui.loop, "paging help", func() bool {
			return chapterCurrentViewName(gui.g) == HelpPane && p.Books().Selected == long && strings.Contains(realGUIFrameText(gui.g, HelpPane), "PgUp / PgDn")
		})
		gui.send(t, chapterModalEsc+chapterModalPgUp+chapterModalEnter, "return and enter the directory")
		waitRealGUI(t, gui.g, gui.loop, "child directory resets its viewport", func() bool {
			return chapterCurrentViewName(gui.g) == OpenView && p.Books().Selected == "../" &&
				!strings.Contains(realGUIFrameText(gui.g, OpenView), "broken") && libraryScrollbarColumn(realGUIFrameText(gui.g, OpenView+"-frame")) == ""
		})
	})
}

func TestFileSystemDestinationRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestFileSystemDestinationRealGUI", func(t *testing.T) {
		t.Setenv("XDG_STATE_HOME", t.TempDir())
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		home, launch, start := t.TempDir(), t.TempDir(), t.TempDir()
		t.Setenv("HOME", home)
		for _, folder := range []string{filepath.Join(home, "home-marker"), filepath.Join(launch, "launch-marker"), filepath.Join(start, "nested", "child-marker")} {
			if err := os.MkdirAll(folder, 0700); err != nil {
				t.Fatal(err)
			}
		}
		good := filepath.Join(launch, "reading.fb2")
		if err := os.WriteFile(good, []byte("<FictionBook><description><title-info><book-title>Book label</book-title></title-info></description><body><p>Reader body.</p></body></FictionBook>"), 0600); err != nil {
			t.Fatal(err)
		}
		p, err := NewAppPresenter(StartupOptions{Resume: true, StartDir: start, WorkingDir: launch})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		gui := startChapterModalGUI(t, p)
		waitRealGUI(t, gui.g, gui.loop, "reader focus", func() bool { return chapterCurrentViewName(gui.g) == readerRoute })
		startKeys := "o" + chapterModalDown + chapterModalEnter
		waitForFileList := func(label, text string) {
			t.Helper()
			waitRealGUI(t, gui.g, gui.loop, label, func() bool {
				return chapterCurrentViewName(gui.g) == OpenView && strings.Contains(realGUIFrameText(gui.g, OpenView+"-frame"), "[File System]") && strings.Contains(realGUIFrameText(gui.g, OpenView), text)
			})
		}
		gui.send(t, startKeys, "open File System from Navigation with a configured directory")
		waitForFileList("starts in the configured directory", "nested/")
		gui.send(t, chapterModalTab+chapterModalLeft+chapterModalRight+chapterModalDown+chapterModalEnter, "ignore tab switching and enter a folder")
		waitForFileList("child directory reached", "child-marker/")
		gui.send(t, chapterModalBackspace2, "return to parent directory")
		waitForFileList("parent directory reached", "nested/")
		gui.send(t, "h", "move to the home directory")
		waitForFileList("home directory reached", "home-marker/")
		gui.send(t, "cm", "move to launch directory and toggle to filenames")
		waitForFileList("launch directory and filename view", "reading.fb2")
		resizeChapterModalTerminal(t, gui, 8, 7, "minimum File System size", OpenView)
		gui.send(t, chapterModalDown+chapterModalDown, "move to the third row of the list")
		waitRealGUI(t, gui.g, gui.loop, "three painted rows at minimum geometry", func() bool {
			rows, ok := chapterPaneCellRows(gui.g, OpenView)
			return ok && len(rows) == 5 && strings.TrimSpace(rows[0]) == "" && strings.TrimSpace(rows[4]) == "" &&
				strings.TrimSpace(rows[1]) != "" && strings.TrimSpace(rows[2]) != "" && strings.TrimSpace(rows[3]) != "" && p.Books().Selected == "reading.fb2"
		})
		resizeChapterModalTerminal(t, gui, 7, 7, "File System closes below its minimum width", readerRoute)
		resizeChapterModalTerminal(t, gui, 80, 24, "reader after resize", readerRoute)
		gui.send(t, startKeys+"c", "reopen File System and send launch shortcut in the same batch")
		waitForFileList("filename preference after reopening", "reading.fb2")
		gui.send(t, chapterModalDown+chapterModalDown+chapterModalEnter, "open a book from File System")
		waitRealGUI(t, gui.g, gui.loop, "reader owns focus after opening a file", func() bool {
			return p.Reading().Loaded && chapterCurrentViewName(gui.g) == readerRoute && !chapterViewPresent(gui.g, OpenView)
		})
	})
}

func TestFileSystemTitleKeepsPaintedFrameRealGUI(t *testing.T) {
	t.Setenv("RUNEWIDTH_EASTASIAN", "0")
	runChapterModalCases(t, "TestFileSystemTitleKeepsPaintedFrameRealGUI", func(t *testing.T) {
		t.Setenv("XDG_STATE_HOME", t.TempDir())
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		var pathPrefix, titlePrefix string
		var remaining int
		switch os.Getenv(chapterModalCaseEnv) {
		case "composable":
			pathPrefix, titlePrefix, remaining = "Cafe\u0301界", "Café界", 55
		case "overlay":
			pathPrefix, titlePrefix, remaining = "Cafe\u0301\u0338界", "Café<U+0338>界", 47
		case "format":
			pathPrefix, titlePrefix, remaining = "Cafe\u0301\u2067界", "Café<U+2067>界", 47
		default:
			t.Fatal("missing File System title test case")
		}
		start := filepath.Join(t.TempDir(), pathPrefix+strings.Repeat("x", 80))
		if err := os.Mkdir(start, 0700); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(start, "original-directory.fb2")
		if err := os.WriteFile(file, []byte("<FictionBook><body><p>Decomposed path fixture.</p></body></FictionBook>"), 0600); err != nil {
			t.Fatal(err)
		}
		p, err := NewAppPresenter(StartupOptions{Resume: true, StartDir: start})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		gui := startChapterModalGUI(t, p)
		waitRealGUI(t, gui.g, gui.loop, "reader focus", func() bool { return chapterCurrentViewName(gui.g) == readerRoute })
		gui.send(t, "o"+chapterModalDown+chapterModalEnter, "open File System in the decomposed directory")
		waitRealGUI(t, gui.g, gui.loop, "book found in the original directory", func() bool {
			return chapterCurrentViewName(gui.g) == OpenView && strings.Contains(realGUIFrameText(gui.g, OpenView), "original-directory.fb2")
		})
		painted := realGUIUpdate(t, gui.g, gui.loop, "sample the painted top of the File System frame", func() realGUIRowSample {
			return sampleRealGUIRow(gui.g, OpenView+"-frame", 0)
		})
		if !painted.ok || len(painted.cells) != 80 {
			t.Fatalf("painted frame has %d cells, want 80", len(painted.cells))
		}
		want := "╭[File System] …/" + titlePrefix + strings.Repeat("x", remaining) + "…╮"
		if got := realGUICellsText(painted.cells); got != want {
			t.Fatalf("painted File System title = %q, want %q", got, want)
		}
		gui.send(t, chapterModalDown+chapterModalEnter, "open the book from the unchanged decomposed path")
		waitRealGUI(t, gui.g, gui.loop, "reader displays the book from the original directory", func() bool {
			return chapterCurrentViewName(gui.g) == readerRoute && p.Reading().Loaded && strings.Contains(realGUIFrameText(gui.g, "left"), "Decomposed path fixture.")
		})
	}, "composable", "overlay", "format")
}

func TestLibraryDestinationRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestLibraryDestinationRealGUI", func(t *testing.T) {
		t.Setenv("XDG_STATE_HOME", t.TempDir())
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		root := t.TempDir()
		file := filepath.Join(root, "read.fb2")
		if err := os.WriteFile(file, []byte("<FictionBook><description><title-info><book-title>Catalog fixture</book-title></title-info></description><body><p>Reader body.</p></body></FictionBook>"), 0600); err != nil {
			t.Fatal(err)
		}
		p, err := NewAppPresenter(StartupOptions{Resume: true, StartDir: root, WorkingDir: root})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		gui := startChapterModalGUI(t, p)
		waitRealGUI(t, gui.g, gui.loop, "unloaded reader", func() bool { return chapterCurrentViewName(gui.g) == readerRoute })
		libraryKeys := "o" + strings.Repeat(chapterModalDown, 2) + chapterModalEnter
		libraryVisible := func() bool {
			return chapterCurrentViewName(gui.g) == OpenView && strings.Contains(realGUIFrameText(gui.g, OpenView+"-frame"), "[Library]")
		}
		gui.send(t, libraryKeys, "open the empty Library destination")
		waitRealGUI(t, gui.g, gui.loop, "Library empty state", func() bool {
			return libraryVisible() && strings.Contains(realGUIFrameText(gui.g, OpenView), "No libraries")
		})
		gui.send(t, "ac"+chapterModalLeft+chapterModalRight+chapterModalTab+chapterModalEnter, "ignore browsing shortcuts in empty Library")
		if !realGUIUpdate(t, gui.g, gui.loop, "inspect empty Library after unrelated input", libraryVisible) {
			t.Fatal("an unrelated shortcut changed the Library route")
		}
		gui.send(t, chapterModalEsc, "return to reader from empty Library")
		waitRealGUI(t, gui.g, gui.loop, "reader after closing Library", func() bool { return chapterCurrentViewName(gui.g) == readerRoute })

		gui.send(t, "o"+chapterModalDown+chapterModalEnter+"a", "open File System and register its directory")
		waitRealGUI(t, gui.g, gui.loop, "registration owns focus", func() bool { return chapterCurrentViewName(gui.g) == libraryAddView })
		accent := termbox.Attribute(p.activeTheme().FocusColor)
		registration := paintedCells(t, gui)
		if registration[8*80].Fg != accent || registration[3*80].Fg == accent {
			t.Fatal("Add Library should retain the form accent and dim File System")
		}
		gui.send(t, "Reading room"+chapterModalEnter, "save the library and return to File System")
		waitRealGUI(t, gui.g, gui.loop, "File System focus restored after registration", func() bool {
			return chapterCurrentViewName(gui.g) == OpenView && strings.Contains(realGUIFrameText(gui.g, OpenView+"-frame"), "[File System]")
		})
		gui.send(t, chapterModalEsc, "return to the reader before selecting Library")
		waitRealGUI(t, gui.g, gui.loop, "reader before opening Library", func() bool { return chapterCurrentViewName(gui.g) == readerRoute })
		registry, err := library.NewRegistry()
		if err != nil {
			t.Fatal(err)
		}
		extra := t.TempDir()
		for i := 1; i <= 5; i++ {
			label := fmt.Sprintf("Other library %d", i)
			path := filepath.Join(extra, label)
			if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
			if err := registry.Add(context.Background(), path, label); err != nil {
				t.Fatal(err)
			}
		}
		resizeChapterModalTerminal(t, gui, 80, 10, "prepare a scrolled Library list", readerRoute)
		gui.send(t, libraryKeys+chapterModalPgDn+chapterModalDown, "open Library and page to the registered directory")
		waitRealGUI(t, gui.g, gui.loop, "registered directory selected and scrolled into view", func() bool {
			return libraryVisible() && p.Books().Selected == "Reading room" && strings.Contains(realGUIFrameText(gui.g, OpenView), "Reading room") &&
				libraryScrollbarColumn(realGUIFrameText(gui.g, OpenView+"-frame")) == "╮│░░▓▓│╯"
		})
		rows := func() []string { rows, _ := chapterPaneCellRows(gui.g, OpenView); return rows }
		before := realGUIUpdate(t, gui.g, gui.loop, "capture Library list and scroll position", rows)
		openCatalog := func() {
			t.Helper()
			gui.send(t, chapterModalEnter+"Catalog", "open the selected catalog and search for the fixture book")
			waitRealGUI(t, gui.g, gui.loop, "catalog ready", func() bool {
				return chapterCurrentViewName(gui.g) == LibrarySearchPane && p.Library().Open && !p.Library().Indexing &&
					strings.Contains(realGUIFrameText(gui.g, LibraryResultsView), "Catalog fixture")
			})
		}
		openCatalog()
		catalog := paintedCells(t, gui)
		if catalog[80+10].Fg != accent || catalog[4*80+10].Fg != accent || catalog[80].Fg == accent {
			t.Fatal("catalog should retain both frame accents and dim Library")
		}
		gui.send(t, chapterModalDown+"s", "open Sort by")
		sorted := paintedCells(t, gui)
		if sorted[2*80+23].Fg != accent || sorted[80+10].Fg == accent ||
			sorted[4*80+10].Fg != sorted[80+10].Fg || sorted[80] != catalog[80] {
			t.Fatal("Sort by should dim both catalog panes once")
		}
		// Deliver a fresh search to its owning tab while Sort by owns input.
		realGUIUpdate(t, gui.g, gui.loop, "refresh suspended search", func() bool {
			p.libraryScreen.RequestSearch(0, library.EntryID{}, libraryui.LibraryEnqueue(gui.g))
			return true
		})
		waitRealGUI(t, gui.g, gui.loop, "suspended results painted", func() bool {
			return chapterCurrentViewName(gui.g) == LibrarySortPane &&
				strings.Contains(realGUIFrameText(gui.g, LibraryResultsView), "Catalog fixture")
		})
		if refreshed := paintedCells(t, gui); refreshed[5*80+12].Fg == catalog[5*80+12].Fg ||
			refreshed[5*80+12].Fg&termbox.AttrReverse == 0 {
			t.Fatal("updated result should remain dimmed and selected")
		}
		gui.send(t, chapterModalEsc, "return to catalog")
		if restored := paintedCells(t, gui); restored[5*80+12] != catalog[5*80+12] {
			t.Fatal("Escape did not restore the catalog result colors")
		}
		gui.send(t, chapterModalPgUp+chapterModalEsc, "keep Library paging inactive in the catalog and return")
		waitRealGUI(t, gui.g, gui.loop, "Library selection and scroll restored", func() bool {
			return libraryVisible() && p.Books().Selected == "Reading room" && slices.Equal(rows(), before) && !p.Library().Open
		})
		gui.send(t, chapterModalPgUp, "page up in the restored Library")
		waitRealGUI(t, gui.g, gui.loop, "Library paging restored", func() bool {
			return libraryVisible() && p.Books().Selected == "Other library 2" && libraryScrollbarColumn(realGUIFrameText(gui.g, OpenView+"-frame")) == "╮│▓▓░░│╯" &&
				strings.HasSuffix(realGUIFrameText(gui.g, OpenView+"-frame"), "↓╯")
		})
		gui.send(t, chapterModalPgDn, "return to the registered directory")
		openCatalog()
		gui.send(t, chapterModalDown+chapterModalEnter, "focus the result and open its book actions")
		waitRealGUI(t, gui.g, gui.loop, "book actions focused", func() bool { return chapterCurrentViewName(gui.g) == LibraryBookMenuPane })
		actions := paintedCells(t, gui)
		if actions[3*80+16].Fg != accent || actions[80+10] != sorted[80+10] || actions[4*80+10] != sorted[4*80+10] {
			t.Fatal("Book actions should dim the catalog exactly as Sort by does")
		}
		gui.send(t, chapterModalEnter, "open the selected book")
		waitRealGUI(t, gui.g, gui.loop, "successful catalog book returns to the reader", func() bool {
			return p.Reading().Loaded && chapterCurrentViewName(gui.g) == readerRoute && !p.Library().Open && !p.Books().Open
		})
	})
}

func TestIndependentBookDestinationReadDiagnostics(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	missingDirectory := filepath.Join(t.TempDir(), "missing")
	p, err := NewAppPresenter(StartupOptions{Resume: true, StartDir: missingDirectory})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Resize(80, 24)
	if err := os.MkdirAll(filepath.Join(state, "ader", "history.jsonl"), 0700); err != nil {
		t.Fatal(err)
	}
	p.opener.Registry = libraryRegistryStub{list: func(context.Context) ([]library.RegistryEntry, error) {
		return nil, errors.New("unreadable registry")
	}}
	for _, tc := range []struct {
		name    string
		action  BookDialogAction
		message string
	}{
		{"Recent books", ShowRecentBooks, "read history"},
		{"File System", ShowFileSystem, missingDirectory},
		{"Library", ShowLibrary, "unreadable registry"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := p.BookDialog(tc.action); err != nil {
				t.Fatal(err)
			}
			if got := p.Books(); !got.Open || !strings.Contains(got.Message, tc.message) {
				t.Errorf("dialog status = %+v, want the diagnostic %q", got, tc.message)
			}
			if err := p.BookDialog(DismissBookDialog); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestFileSystemRegistrationRetryRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestFileSystemRegistrationRetryRealGUI", func(t *testing.T) {
		t.Setenv("XDG_STATE_HOME", t.TempDir())
		config := filepath.Join(t.TempDir(), "blocked")
		if err := os.WriteFile(config, nil, 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("XDG_CONFIG_HOME", config)
		root := t.TempDir()
		for _, name := range []string{"A", "B"} {
			if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
				t.Fatal(err)
			}
		}
		p, err := NewAppPresenter(StartupOptions{Resume: true, StartDir: root})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		gui := startChapterModalGUI(t, p)
		waitRealGUI(t, gui.g, gui.loop, "initial reader", func() bool {
			return chapterCurrentViewName(gui.g) == readerRoute
		})
		gui.send(t, "f"+chapterModalDown+"achma"+chapterModalEnter, "register the directory with A highlighted")
		waitRealGUI(t, gui.g, gui.loop, "failed registration retains edited name", func() bool {
			state := p.Library()
			return chapterCurrentViewName(gui.g) == libraryAddView && state.Registering &&
				state.RegistrationName == "chma" && state.Error != "" && p.Books().Selected == "A/"
		})
		if err := os.Remove(config); err != nil {
			t.Fatal(err)
		}
		gui.send(t, chapterModalEnter+chapterModalDown, "retry and pass Down to the restored picker")
		waitRealGUI(t, gui.g, gui.loop, "registration saved and B selected", func() bool {
			return chapterCurrentViewName(gui.g) == OpenView && !p.Library().Registering && p.Books().Selected == "B/"
		})
		gui.send(t, "adraft"+chapterModalEsc+chapterModalUp, "cancel the draft and restore picker input")
		waitRealGUI(t, gui.g, gui.loop, "cancelled draft and A selected", func() bool {
			return chapterCurrentViewName(gui.g) == OpenView && !p.Library().Registering && p.Books().Selected == "A/"
		})
		registry, err := library.NewRegistry()
		if err != nil {
			t.Fatal(err)
		}
		if entries, err := registry.List(context.Background()); err != nil || !slices.Equal(entries, []library.RegistryEntry{{Name: "chma", Path: root}}) {
			t.Fatalf("registered entries %+v, %v", entries, err)
		}
		resizeChapterModalTerminal(t, gui, 80, 7, "short File System", OpenView)
		gui.send(t, "?"+strings.Repeat(chapterModalDown, 4), "scroll Help without moving the picker")
		waitRealGUI(t, gui.g, gui.loop, "Help owns arrows", func() bool {
			return chapterCurrentViewName(gui.g) == HelpPane && p.Books().Selected == "A/" &&
				strings.Contains(realGUIFrameText(gui.g, HelpPane), "PgUp / PgDn")
		})
		gui.send(t, "?"+chapterModalDown, "return from Help and move the picker")
		waitRealGUI(t, gui.g, gui.loop, "restored picker owns arrows", func() bool {
			return chapterCurrentViewName(gui.g) == OpenView && p.Books().Selected == "B/"
		})
	})
}
