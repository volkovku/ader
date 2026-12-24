//go:build linux

package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ader/internal/library"
)

func startExportGUI(t *testing.T) (*chapterModalGUI, *AppPresenter, string) {
	t.Helper()
	isolateLibraryScreenHistory(t)
	dir := t.TempDir()
	body := `<FictionBook><description><title-info><author><nickname>Ada</nickname></author>
		<book-title>Story</book-title><lang>en</lang></title-info></description>
		<body><section><p>Story text</p></section></body></FictionBook>`
	if err := os.WriteFile(filepath.Join(dir, "source.fb2"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := NewAppPresenter(StartupOptions{Resume: true, WorkingDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	gui := startChapterModalGUI(t, r)
	if err := realGUIUpdate(t, gui.g, gui.loop, "open catalog", func() error {
		return r.beginLibraryScreen(library.RegistryEntry{Path: dir}, r.post)
	}); err != nil {
		t.Fatal(err)
	}
	waitRealGUI(t, gui.g, gui.loop, "catalog", func() bool {
		return chapterCurrentViewName(gui.g) == LibrarySearchPane && !r.Library().Indexing
	})
	gui.send(t, "Story", "search")
	waitRealGUI(t, gui.g, gui.loop, "search result", func() bool {
		return r.Library().Selected == "Ada. Story" && !r.Library().Searching
	})
	gui.send(t, realGUIBookMenuDown+realGUIBookMenuEnter+realGUIBookMenuDown+realGUIBookMenuEnter, "select Export")
	waitRealGUI(t, gui.g, gui.loop, "export menu", func() bool {
		return chapterCurrentViewName(gui.g) == "library-export" && r.Export().Format == "FB2"
	})
	return gui, r, dir
}

func TestExportEscRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestExportEscRealGUI", func(t *testing.T) {
		gui, r, _ := startExportGUI(t)
		gui.send(t, realGUIBookMenuEsc+"x", "return to catalog and edit")
		waitRealGUI(t, gui.g, gui.loop, "query after Esc", func() bool {
			return chapterCurrentViewName(gui.g) == LibrarySearchPane && r.Library().Query == "Storyx"
		})
	})
}

func TestExportMenuRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestExportMenuRealGUI", func(t *testing.T) {
		gui, r, _ := startExportGUI(t)
		check := func(w int) {
			t.Helper()
			waitRealGUI(t, gui.g, gui.loop, "format menu", func() bool {
				rows, ok := chapterPaneCellRows(gui.g, "library-export")
				return ok && len(rows) == 4 && len(rows[0]) == w-2 &&
					strings.TrimSpace(rows[0]) == "FB2" && strings.TrimSpace(rows[1]) == "FB2.ZIP" &&
					strings.TrimSpace(rows[2]) == "EPUB" && strings.TrimSpace(rows[3]) == "MOBI" && !gui.g.Cursor
			})
		}
		check(32)
		gui.send(t, "s/q", "ignore catalog shortcuts")
		gui.send(t, realGUIBookMenuUp, "wrap to MOBI")
		waitRealGUI(t, gui.g, gui.loop, "MOBI", func() bool {
			return r.Export().Format == "MOBI" && r.Library().Query == "Story"
		})
		resizeChapterModalTerminal(t, gui, 12, 7, "minimum size", "library-export")
		check(12)
		gui.send(t, realGUIBookMenuDown, "wrap to FB2")
		waitRealGUI(t, gui.g, gui.loop, "FB2", func() bool { return r.Export().Format == "FB2" })
	})
}

func TestExportPickerRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestExportPickerRealGUI", func(t *testing.T) {
		gui, r, dir := startExportGUI(t)
		for ch := 'A'; ch <= 'R'; ch++ {
			if err := os.Mkdir(filepath.Join(dir, string(ch)), 0700); err != nil {
				t.Fatal(err)
			}
		}
		gui.send(t, realGUIBookMenuEnter+"\x1b[6~"+realGUIBookMenuEnter, "descend into N")
		waitRealGUI(t, gui.g, gui.loop, "paged folder", func() bool {
			return r.Export().Directory == filepath.Join(dir, "N")
		})
		gui.send(t, "c"+realGUIBookMenuDown+"\x1b[13;5u", "confirm current folder while A highlighted")
		waitRealGUI(t, gui.g, gui.loop, "form", func() bool {
			return r.Export().Directory == dir && r.Export().Focused == "File" && gui.g.Cursor
		})
		gui.send(t, realGUIBookMenuEnter+realGUIBookMenuBacktab, "move and return")
		waitRealGUI(t, gui.g, gui.loop, "file focus", func() bool {
			return r.Export().Focused == "File"
		})
		gui.send(t, "\x1b[27;5;13~", "save")
		waitRealGUI(t, gui.g, gui.loop, "saved", func() bool {
			_, err := os.Stat(filepath.Join(dir, "Ada. Story.fb2"))
			return err == nil && chapterCurrentViewName(gui.g) == LibrarySearchPane
		})
		gui.send(t, realGUIBookMenuEnter+realGUIBookMenuDown+realGUIBookMenuEnter+realGUIBookMenuEnter+"\x1bOQ", "F2 confirm")
		waitRealGUI(t, gui.g, gui.loop, "F2 form", func() bool { return r.Export().Focused == "File" })
		gui.send(t, realGUIBookMenuEsc+"x", "cancel and type")
		waitRealGUI(t, gui.g, gui.loop, "query", func() bool { return r.Library().Query == "Storyx" })
	})
}

func TestExportEditorRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestExportEditorRealGUI", func(t *testing.T) {
		gui, r, _ := startExportGUI(t)
		gui.send(t, "\t"+realGUIBookMenuBacktab+realGUIBookMenuEnter+"\t"+realGUIBookMenuBacktab+"\x1bOQ", "confirm current folder")
		waitRealGUI(t, gui.g, gui.loop, "form", func() bool { return r.Export().Focused == "File" && gui.g.Cursor })
		gui.send(t, "ch s/q漢e\u0301\x7f", "edit filename")
		waitRealGUI(t, gui.g, gui.loop, "filename", func() bool { return r.Export().Values[0] == "Ada. Storych s/q漢.fb2" })
		gui.send(t, "\t"+"ch s/q", "edit title")
		waitRealGUI(t, gui.g, gui.loop, "title", func() bool { return r.Export().Focused == "Title" && r.Export().Values[1] == "Storych s/q" })
		resizeChapterModalTerminal(t, gui, 12, 7, "minimum form", "library-export")
		gui.send(t, realGUIBookMenuBacktab+"\x1b[H\x1b[C\x1b[3~", "edit file at minimum width")
		waitRealGUI(t, gui.g, gui.loop, "caret", func() bool {
			s := r.Export()
			return s.Focused == "File" && s.Values[0] == "Aa. Storych s/q漢.fb2" && gui.g.Cursor
		})
		gui.send(t, realGUIBookMenuEsc+"x", "cancel and type")
		waitRealGUI(t, gui.g, gui.loop, "query", func() bool { return r.Library().Query == "Storyx" })
	})
}

func TestExportCompactErrorsRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestExportCompactErrorsRealGUI", func(t *testing.T) {
		gui, r, _ := startExportGUI(t)
		gui.send(t, realGUIBookMenuEnter+"\x1bOQ", "confirm folder")
		waitRealGUI(t, gui.g, gui.loop, "form", func() bool { return r.Export().Focused == "File" })
		for _, height := range []int{8, 7} {
			resizeChapterModalTerminal(t, gui, 12, height, "compact form", "library-export")
			gui.send(t, "/\x1bOQ", "invalid filename")
			waitRealGUI(t, gui.g, gui.loop, "invalid filename diagnostic", func() bool {
				frame := realGUIFrameText(gui.g, "library-export-frame")
				return strings.Contains(frame, "File") && r.Export().Error != ""
			})
		}
	})
}

func TestExportEastAsianCaretRealGUI(t *testing.T) {
	if os.Getenv(chapterModalRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{chapterModalRealGUIEnv + "=1", "RUNEWIDTH_EASTASIAN=1"}, true)
		return
	}
	gui, r, _ := startExportGUI(t)
	gui.send(t, realGUIBookMenuEnter+"\x1bOQ", "confirm folder")
	waitRealGUI(t, gui.g, gui.loop, "form", func() bool { return r.Export().Focused == "File" })
	resizeChapterModalTerminal(t, gui, 12, 7, "minimum width", "library-export")
	gui.send(t, "x", "edit filename")
	waitRealGUI(t, gui.g, gui.loop, "caret in field", func() bool {
		v := gui.g.CurrentView()
		if v == nil || v.Name() != "library-export" {
			return false
		}
		x, y := v.Cursor()
		return x >= 3 && x < 10 && y == 0 && gui.g.Cursor && r.Export().Values[0] == "Ada. Storyx.fb2"
	})
}

func TestExportFilenameRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestExportFilenameRealGUI", func(t *testing.T) {
		gui, r, _ := startExportGUI(t)
		gui.send(t, realGUIBookMenuEnter+"\x1bOQ", "confirm folder")
		waitRealGUI(t, gui.g, gui.loop, "form", func() bool { return r.Export().Focused == "File" })
		for _, suffix := range []string{".zipper", ".fb2.zip", ".epub", ".mobichny", ".zipchy", ".zipny", ".zipy"} {
			gui.send(t, suffix, "edit filename")
			want := "Ada. Story" + suffix + ".fb2"
			if suffix == ".fb2.zip" || suffix == ".epub" {
				want = "Ada. Story.fb2"
			}
			waitRealGUI(t, gui.g, gui.loop, want, func() bool { return r.Export().Values[0] == want })
			gui.send(t, strings.Repeat("\x7f", len(suffix)), "restore name")
		}
	})
}

func TestExportReplaceBatchRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestExportReplaceBatchRealGUI", func(t *testing.T) {
		gui, r, dir := startExportGUI(t)
		path := filepath.Join(dir, "Ada. Story.fb2")
		if err := os.WriteFile(path, []byte("existing"), 0600); err != nil {
			t.Fatal(err)
		}
		gui.send(t, realGUIBookMenuEnter+"\x1bOQ", "confirm folder")
		waitRealGUI(t, gui.g, gui.loop, "form", func() bool { return r.Export().Focused == "File" })
		gui.send(t, "\t\x1bOQ", "request replacement")
		waitRealGUI(t, gui.g, gui.loop, "question", func() bool {
			return r.Export().Replace && strings.Contains(realGUIFrameText(gui.g, "library-export-frame"), "[Replace file?]")
		})
		gui.send(t, "nx", "decline and type")
		waitRealGUI(t, gui.g, gui.loop, "edited title", func() bool {
			s := r.Export()
			return !s.Replace && s.Focused == "Title" && s.Values[1] == "Storyx"
		})
		if raw, err := os.ReadFile(path); err != nil || string(raw) != "existing" {
			t.Fatalf("file= %q, %v", raw, err)
		}
	})
}

func TestExportMissingBookRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestExportMissingBookRealGUI", func(t *testing.T) {
		gui, r, dir := startExportGUI(t)
		gui.send(t, realGUIBookMenuEsc+realGUIBookMenuEnter, "book actions")
		waitRealGUI(t, gui.g, gui.loop, "open menu", func() bool { return chapterCurrentViewName(gui.g) == LibraryBookMenuPane })
		resizeChapterModalTerminal(t, gui, 12, 7, "minimum book actions", LibraryBookMenuPane)
		if err := os.Remove(filepath.Join(dir, "source.fb2")); err != nil {
			t.Fatal(err)
		}
		gui.send(t, realGUIBookMenuEnter, "open missing book")
		waitRealGUI(t, gui.g, gui.loop, "open error", func() bool {
			rows, ok := chapterPaneCellRows(gui.g, LibraryBookMenuPane)
			frame := realGUIFrameText(gui.g, LibraryBookMenuPane+"-frame")
			return ok && len(rows) == 5 && strings.TrimSpace(rows[0]) == "Open book" && strings.TrimSpace(rows[2]) == "Export" &&
				strings.TrimSpace(rows[4]) == "Go to Ada" && strings.Contains(frame, "Missing")
		})
		gui.send(t, realGUIBookMenuDown, "select export")
		waitRealGUI(t, gui.g, gui.loop, "export selected", func() bool { return r.Library().SelectedBookAction == "Export" })
		gui.send(t, realGUIBookMenuDown, "select author")
		waitRealGUI(t, gui.g, gui.loop, "author selected", func() bool { return r.Library().SelectedBookAction == "Go to Ada" })
	})
}
