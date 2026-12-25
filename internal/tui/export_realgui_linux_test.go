//go:build linux

package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ader/internal/bookexport"
	"ader/internal/history"
	"ader/internal/library"
	"ader/internal/tui/favorites"
	"github.com/nsf/termbox-go"
)

func startExportGUI(t *testing.T, exporters ...bookexport.Exporter) (*chapterModalGUI, *AppPresenter, string) {
	t.Helper()
	isolateLibraryScreenHistory(t)
	return startExportGUIWithState(t, exporters...)
}

func startExportGUIWithState(t *testing.T, exporters ...bookexport.Exporter) (*chapterModalGUI, *AppPresenter, string) {
	t.Helper()
	dir := t.TempDir()
	body := `<FictionBook><description><title-info><author><nickname>Ada</nickname></author>
		<book-title>Story</book-title><lang>en</lang></title-info></description>
		<body><section><p>Story text</p></section></body></FictionBook>`
	if err := os.WriteFile(filepath.Join(dir, "source.fb2"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := NewAppPresenter(StartupOptions{Resume: true, WorkingDir: dir, Exporters: exporters})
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
		check := func(w, index int) {
			t.Helper()
			waitRealGUI(t, gui.g, gui.loop, "format menu", func() bool {
				rows, ok := chapterPaneCellRows(gui.g, "library-export")
				selected := sampleRealGUIRow(gui.g, "library-export", index)
				return ok && len(rows) == 4 && len(rows[0]) == w-2 &&
					realGUIReverseContains(realGUIRowReverseRuns(selected.cells), r.Export().Format) &&
					strings.TrimSpace(rows[0]) == "FB2" && strings.TrimSpace(rows[1]) == "FB2.ZIP" &&
					strings.TrimSpace(rows[2]) == "EPUB" && strings.TrimSpace(rows[3]) == "MOBI" && !gui.g.Cursor
			})
		}
		check(28, 0)
		gui.send(t, "s/q", "ignore catalog shortcuts")
		gui.send(t, realGUIBookMenuUp, "wrap to MOBI")
		waitRealGUI(t, gui.g, gui.loop, "MOBI", func() bool {
			return r.Export().Format == "MOBI" && r.Library().Query == "Story"
		})
		resizeChapterModalTerminal(t, gui, 12, 7, "minimum size", "library-export")
		check(12, 3)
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
		gui.send(t, realGUIBookMenuEnter, "open picker")
		waitRealGUI(t, gui.g, gui.loop, "initial parent selected", func() bool {
			rows, ok := chapterPaneCellRows(gui.g, "library-export")
			return ok && strings.HasPrefix(rows[1], " ./") && strings.HasPrefix(rows[2], " ../") && r.Export().Selected == ".."
		})
		gui.send(t, chapterModalUp+chapterModalEnter, "refresh current directory")
		waitRealGUI(t, gui.g, gui.loop, "current directory stays selected", func() bool {
			return r.Export().Selected == "." && r.Export().Directory == dir
		})
		gui.send(t, chapterModalDown+"\x1b[6~"+realGUIBookMenuEnter, "descend into N")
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
		resizeChapterModalTerminal(t, gui, 24, 16, "minimum form", "library-export")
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
		gui, r, dir := startExportGUI(t)
		gui.send(t, realGUIBookMenuEnter+"\x1bOQ", "confirm folder")
		waitRealGUI(t, gui.g, gui.loop, "form", func() bool { return r.Export().Focused == "File" })
		for _, height := range []int{17, 16} {
			resizeChapterModalTerminal(t, gui, 24, height, "compact form", "library-export")
			gui.send(t, "/\x1bOQ", "invalid filename")
			waitRealGUI(t, gui.g, gui.loop, "invalid filename diagnostic", func() bool {
				frame := realGUIFrameText(gui.g, "library-export-frame")
				rows, ok := chapterPaneCellRows(gui.g, "library-export")
				return ok && len(rows) == 14 && strings.Contains(frame, "[Bad File]") && strings.Contains(rows[13], "Enter a single valid") && r.Export().Focused == "File" && r.Export().Values[0] == "Ada. Story/.fb2" && gui.g.Cursor
			})
			gui.send(t, "\x7f", "correct filename")
			waitRealGUI(t, gui.g, gui.loop, "corrected", func() bool { return r.Export().Error == "" && r.Export().Values[0] == "Ada. Story.fb2" })
		}
		gui.send(t, "\x1bOQ", "save corrected file")
		waitRealGUI(t, gui.g, gui.loop, "saved", func() bool {
			_, err := os.Stat(filepath.Join(dir, "Ada. Story.fb2"))
			return err == nil && chapterCurrentViewName(gui.g) == LibrarySearchPane
		})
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
	resizeChapterModalTerminal(t, gui, 24, 16, "minimum width", "library-export")
	gui.send(t, "ch漢e\u0301", "edit filename")
	waitRealGUI(t, gui.g, gui.loop, "caret in field", func() bool {
		v := gui.g.CurrentView()
		if v == nil || v.Name() != "library-export" {
			return false
		}
		x, y := v.Cursor()
		return x >= 8 && x < 22 && y == 3 && gui.g.Cursor && r.Export().Values[0] == "Ada. Storych漢e\u0301.fb2" && strings.Contains(realGUIFrameText(gui.g, "library-export"), "…")
	})
	gui.send(t, "\x1b[D\x1b[3~\x7f", "move and delete graphemes")
	waitRealGUI(t, gui.g, gui.loop, "corrected stem", func() bool {
		x, y := gui.g.CurrentView().Cursor()
		return r.Export().Values[0] == "Ada. Storych.fb2" && x == 20 && y == 3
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
		resizeChapterModalTerminal(t, gui, 23, 16, "hide question", "library-export")
		waitRealGUI(t, gui.g, gui.loop, "resize notice", func() bool {
			rows, ok := chapterPaneCellRows(gui.g, "library-export")
			return ok && len(rows) == 1 && strings.Contains(rows[0], "24x16")
		})
		resizeChapterModalTerminal(t, gui, 24, 16, "restore question", "library-export")
		waitRealGUI(t, gui.g, gui.loop, "restored replacement", func() bool {
			return r.Export().Replace && strings.Contains(realGUIFrameText(gui.g, "library-export-frame"), "[Replace?]")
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

type longExportFormat struct{ bookexport.FB2 }

func (longExportFormat) Format() bookexport.Format {
	format := bookexport.FB2{}.Format()
	format.Name = "A longer format for illustrated books"
	return format
}

func TestExportMenuLongRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestExportMenuLongRealGUI", func(t *testing.T) {
		gui, r, _ := startExportGUI(t, bookexport.FB2{}, longExportFormat{})
		gui.send(t, realGUIBookMenuDown, "select longer format")
		waitRealGUI(t, gui.g, gui.loop, "content-sized format menu", func() bool {
			rows, ok := chapterPaneCellRows(gui.g, "library-export")
			return ok && len(rows) == 2 && rows[1] == " A longer format for illustrated books " &&
				r.Export().Format == "A longer format for illustrated books" && !gui.g.Cursor
		})
		gui.send(t, realGUIBookMenuEnter, "select format")
		waitRealGUI(t, gui.g, gui.loop, "picker", func() bool { return r.Export().Directory != "" })
	})
}

func TestExportUndersizedRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestExportUndersizedRealGUI", func(t *testing.T) {
		gui, r, dir := startExportGUI(t)
		resizeChapterModalTerminal(t, gui, 12, 7, "minimum menu", "library-export")
		gui.send(t, realGUIBookMenuEnter, "open picker")
		waitRealGUI(t, gui.g, gui.loop, "minimum picker", func() bool { return r.Export().Directory == dir })
		gui.send(t, "\x1bOQ", "confirm directory")
		notice := func() bool {
			rows, ok := chapterPaneCellRows(gui.g, "library-export")
			return ok && !gui.g.Cursor && r.Export().Focused == "File" && strings.Contains(strings.Join(rows, " "), "24x16")
		}
		waitRealGUI(t, gui.g, gui.loop, "enlarge instruction", notice)
		gui.send(t, "xchy\t\x1bOQ", "ignore hidden input")
		resizeChapterModalTerminal(t, gui, 24, 16, "minimum form", "library-export")
		waitRealGUI(t, gui.g, gui.loop, "unchanged draft", func() bool {
			s := r.Export()
			return gui.g.Cursor && s.Focused == "File" && s.Values[0] == "Ada. Story.fb2" && s.Caret == 10
		})
		path := filepath.Join(dir, "Ada. Story.fb2")
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("hidden save = %v", err)
		}
		if err := os.WriteFile(path, []byte("existing"), 0600); err != nil {
			t.Fatal(err)
		}
		gui.send(t, "\x1bOQ", "request replacement")
		waitRealGUI(t, gui.g, gui.loop, "replacement", func() bool { return r.Export().Replace })
		for _, size := range [][2]int{{23, 16}, {24, 15}} {
			resizeChapterModalTerminal(t, gui, size[0], size[1], "hidden confirmation", "library-export")
			waitRealGUI(t, gui.g, gui.loop, "enlarge instruction", notice)
			gui.send(t, "ynx\x1bOQ", "ignore hidden replacement")
			resizeChapterModalTerminal(t, gui, 24, 16, "return to confirmation", "library-export")
			waitRealGUI(t, gui.g, gui.loop, "restored prompt", func() bool {
				return r.Export().Replace && strings.Contains(realGUIFrameText(gui.g, "library-export-frame"), "[Replace?]")
			})
		}
		resizeChapterModalTerminal(t, gui, 23, 16, "hidden confirmation", "library-export")
		gui.send(t, realGUIBookMenuEsc+"x", "cancel and type")
		waitRealGUI(t, gui.g, gui.loop, "query", func() bool { return r.Library().Query == "Storyx" })
		if data, err := os.ReadFile(path); err != nil || string(data) != "existing" {
			t.Fatalf("target = %q, %v", data, err)
		}
	})
}

func TestExportFormLayoutRealGUI(t *testing.T) {
	if os.Getenv(chapterModalRealGUIEnv) != "1" {
		for _, tc := range []struct{ name, width string }{
			{"normal", "0"},
			{"east-asian", "1"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				runRealGUITest(t, "TestExportFormLayoutRealGUI", 80, 24,
					[]string{chapterModalRealGUIEnv + "=1", "RUNEWIDTH_EASTASIAN=" + tc.width}, true)
			})
		}
		return
	}
	gui, r, dir := startExportGUI(t)
	folder := filepath.Join(dir, "long-folder-漢e\u0301\nBooks")
	if err := os.MkdirAll(filepath.Join(folder, "child"), 0700); err != nil {
		t.Fatal(err)
	}
	gui.send(t, realGUIBookMenuEnter+realGUIBookMenuDown+realGUIBookMenuEnter, "descend")
	waitRealGUI(t, gui.g, gui.loop, "destination", func() bool { return r.Export().Directory == folder })
	gui.send(t, realGUIBookMenuDown+"\x1bOQ", "confirm directory with child selected")
	check := func(bounds [4]int, prefix, file, number string) {
		t.Helper()
		waitRealGUI(t, gui.g, gui.loop, "folder and fields", func() bool {
			rows, ok := chapterPaneCellRows(gui.g, "library-export")
			pos, _ := realGUIViewPosition(gui.g, "library-export")
			s := r.Export()
			if !ok || pos != bounds || len(rows) != 14 || s.Directory != folder || len(s.Fields) != 5 || s.Focused != "File" || s.Caret != 10 || !gui.g.Cursor {
				return false
			}
			for i, label := range []string{"Folder", "File", "Title", "Author", "Series", number} {
				if !strings.HasPrefix(rows[1+2*i], " "+label) || strings.TrimSpace(rows[2*i]) != "" {
					return false
				}
			}
			return strings.HasSuffix(strings.TrimSpace(rows[1]), prefix) && strings.TrimSpace(rows[3]) == file
		})
	}
	check([4]int{2, 4, 76, 19}, "long-folder-漢e\u0301 Books", "File           Ada. Story.fb2", "Series Number")
	resizeChapterModalTerminal(t, gui, 24, 16, "minimum form", "library-export")
	compactFolder := "Folder …er-漢e\u0301 Books"
	if os.Getenv("RUNEWIDTH_EASTASIAN") == "1" {
		compactFolder = "Folder …r-漢e\u0301 Books"
	}
	check([4]int{0, 0, 23, 15}, compactFolder, "File   Ada. Story.fb2", "Number")
	gui.send(t, realGUIBookMenuBacktab, "wrap back")
	waitRealGUI(t, gui.g, gui.loop, "series number", func() bool { return r.Export().Focused == "Series Number" })
	gui.send(t, "\t", "wrap forward")
	waitRealGUI(t, gui.g, gui.loop, "file", func() bool { return r.Export().Focused == "File" })
	gui.send(t, "\x1bOQ", "save")
	waitRealGUI(t, gui.g, gui.loop, "saved to destination", func() bool {
		_, err := os.Stat(filepath.Join(folder, "Ada. Story.fb2"))
		return err == nil && chapterCurrentViewName(gui.g) == LibrarySearchPane
	})
}

func TestExportMOBIFormRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestExportMOBIFormRealGUI", func(t *testing.T) {
		gui, r, _ := startExportGUI(t)
		gui.send(t, realGUIBookMenuUp+realGUIBookMenuEnter+"\x1bOQ", "MOBI form")
		waitRealGUI(t, gui.g, gui.loop, "MOBI", func() bool {
			rows, ok := chapterPaneCellRows(gui.g, "library-export")
			return ok && len(rows) == 14 && len(rows[0]) == 73 && strings.Contains(rows[1], "Folder") &&
				strings.Contains(rows[3], "Ada. Story.mobi") && strings.Contains(rows[7], "Author") &&
				strings.TrimSpace(rows[9]) == "" && len(r.Export().Fields) == 3
		})
		resizeChapterModalTerminal(t, gui, 24, 17, "compact MOBI", "library-export")
		gui.send(t, realGUIBookMenuBacktab, "wrap back")
		waitRealGUI(t, gui.g, gui.loop, "author", func() bool {
			rows, ok := chapterPaneCellRows(gui.g, "library-export")
			return ok && len(rows) == 14 && len(rows[0]) == 22 && strings.HasPrefix(rows[1], " Folder ") && r.Export().Focused == "Author"
		})
	})
}

func TestExportFocusRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestExportFocusRealGUI", func(t *testing.T) {
		isolateLibraryScreenHistory(t)
		theme := os.Getenv(chapterModalCaseEnv)
		if err := history.SaveTheme(theme); err != nil {
			t.Fatal(err)
		}
		active := termbox.Attribute(239 + 1)
		if theme == "gruvbox-light" {
			active = 181 + 1
		}
		gui, r, _ := startExportGUIWithState(t)
		gui.send(t, realGUIBookMenuEnter+"\x1bOQ", "confirm directory")
		waitRealGUI(t, gui.g, gui.loop, "form", func() bool { return r.Export().Focused == "File" && gui.g.Cursor })
		check := func(focused int, labelWidth int, labels [][]termbox.Cell) [][]termbox.Cell {
			t.Helper()
			var snapshot [][]termbox.Cell
			waitRealGUI(t, gui.g, gui.loop, "input colors", func() bool {
				bounds, ok := realGUIViewPosition(gui.g, "library-export")
				width, height := termbox.Size()
				cells := termbox.CellBuffer()
				if !ok || len(cells) < width*height || bounds[3]-bounds[1] != 15 || bounds[2]-bounds[0] <= labelWidth {
					return false
				}
				snapshot = nil
				for i := 0; i < 6; i++ {
					start := (bounds[1]+2+2*i)*width + bounds[0] + 1
					row := cells[start : start+bounds[2]-bounds[0]-1]
					label := row[:labelWidth]
					for x, cell := range label {
						if cell.Fg&termbox.AttrReverse != 0 || (labels != nil && labels[i][x] != cell) {
							return false
						}
					}
					snapshot = append(snapshot, append([]termbox.Cell(nil), label...))
					bg := row[labelWidth].Bg
					if (bg == active) != (i == focused) || bg == label[0].Bg {
						return false
					}
					for _, cell := range row[labelWidth:] {
						if cell.Bg != bg {
							return false
						}
					}
				}
				return true
			})
			return snapshot
		}
		labels := check(1, 16, nil)
		gui.send(t, realGUIBookMenuBacktab, "focus empty number")
		check(5, 16, labels)
		resizeChapterModalTerminal(t, gui, 24, 16, "compact form", "library-export")
		labels = check(5, 8, nil)
		gui.send(t, "\t", "focus file")
		check(1, 8, labels)
	}, "gruvbox-dark", "gruvbox-light")
}

func TestExportFavoritesRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestExportFavoritesRealGUI", func(t *testing.T) {
		gui, r, dir := startExportGUI(t)
		child := filepath.Join(dir, "Novels")
		if err := os.Mkdir(child, 0700); err != nil {
			t.Fatal(err)
		}
		wait := func(label string, ready func() bool) { waitRealGUI(t, gui.g, gui.loop, label, ready) }
		notice := func() string {
			v, err := gui.g.ViewByPosition(40, 12)
			if err != nil {
				return ""
			}
			return v.Buffer()
		}
		gui.send(t, realGUIBookMenuEnter+realGUIBookMenuDown+"b", "add from export")
		wait("notice", func() bool {
			return strings.Contains(notice(), "Directory added to favorites") && strings.Contains(notice(), child) && r.Export().Selected == "Novels"
		})
		gui.send(t, "B", "overlay")
		wait("overlay", func() bool {
			return chapterCurrentViewName(gui.g) == favorites.Pane && r.Favorites().Selected == child && !strings.Contains(notice(), "Directory added")
		})
		gui.send(t, realGUIBookMenuEsc+realGUIBookMenuUp+realGUIBookMenuUp+"b", "save current folder")
		wait("current", func() bool { return r.Export().Selected == "." && strings.Contains(notice(), dir) })
		gui.send(t, "\x1bOQ", "choose destination")
		wait("editor without notice", func() bool { return r.Export().Focused == "File" && !strings.Contains(notice(), "Directory added") })
		gui.send(t, "bB", "type in editor")
		wait("text", func() bool { return r.Export().Values[0] == "Ada. StorybB.fb2" })
		gui.send(t, realGUIBookMenuEsc, "return to catalog")
		wait("catalog", func() bool { return chapterCurrentViewName(gui.g) == LibrarySearchPane && r.Library().Query == "Story" })
	})
}

func TestExportFavoritesHelpRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestExportFavoritesHelpRealGUI", func(t *testing.T) {
		gui, r, dir := startExportGUI(t)
		gui.send(t, realGUIBookMenuEnter+chapterModalUp+"bB/Story?", "help in export search")
		waitRealGUI(t, gui.g, gui.loop, "search Help", func() bool {
			return chapterCurrentViewName(gui.g) == HelpPane && r.Favorites().Query == "Story" && r.Library().Query == "Story"
		})
		gui.send(t, "?\x7f"+realGUIBookMenuEsc+realGUIBookMenuDown, "restore and dismiss")
		waitRealGUI(t, gui.g, gui.loop, "picker", func() bool {
			return chapterCurrentViewName(gui.g) == "library-export" && r.Export().Selected == ".." && r.Export().Directory == dir && r.Library().Query == "Story"
		})
	})
}

func TestExportFavoritesLayoutRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestExportFavoritesLayoutRealGUI", func(t *testing.T) {
		gui, r, dir := startExportGUI(t)
		for letter := 'A'; letter <= 'T'; letter++ {
			path := filepath.Join(dir, string(letter))
			if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
			if _, err := history.AddFavorite(path); err != nil {
				t.Fatal(err)
			}
		}
		gui.send(t, realGUIBookMenuEnter+chapterModalPgDn+"B", "select and cover picker")
		waitRealGUI(t, gui.g, gui.loop, "overlay", func() bool { return r.Export().Top == 8 && chapterCurrentViewName(gui.g) == favorites.Pane })
		resizeChapterModalTerminal(t, gui, 12, 7, "minimum export", favorites.Pane)
		gui.send(t, chapterModalPgDn, "page")
		waitRealGUI(t, gui.g, gui.loop, "two rows", func() bool {
			frame, ok := chapterPaneCellRows(gui.g, favorites.Pane+"-frame")
			return ok && frame[6] == "╰Enter Esc─╯" && r.Favorites().Selected == filepath.Join(dir, "C") && r.Favorites().Top == 2
		})
		gui.send(t, "d", "confirm")
		waitRealGUI(t, gui.g, gui.loop, "question", func() bool {
			return chapterCurrentViewName(gui.g) == favorites.RemovePane && strings.Contains(realGUIFrameText(gui.g, favorites.RemovePane), "/C")
		})
		resizeChapterModalTerminal(t, gui, 11, 7, "dismiss export and question", readerRoute)
		waitRealGUI(t, gui.g, gui.loop, "restored reader", func() bool {
			return !r.Library().Open && !r.Favorites().Active && r.Export().Format == "" && !chapterViewPresent(gui.g, favorites.RemovePane) && !chapterViewPresent(gui.g, "library-export")
		})
	})
}
