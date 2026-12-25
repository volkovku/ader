//go:build linux

package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ader/internal/tui/filepicker"
	"ader/internal/tui/ui"

	"github.com/nsf/termbox-go"
)

func startNewDirectoryGUI(t *testing.T, root string) (*chapterModalGUI, *AppPresenter) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	p, err := NewAppPresenter(StartupOptions{Resume: true, StartDir: root})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return startChapterModalGUI(t, p), p
}

func TestNewDirectoryCancelRealGUI(t *testing.T) {
	runChapterModalCases(t, t.Name(), func(t *testing.T) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "broken.fb2"), []byte("invalid"), 0600); err != nil {
			t.Fatal(err)
		}
		gui, p := startNewDirectoryGUI(t, root)
		wait := func(label string, ready func() bool) { waitRealGUI(t, gui.g, gui.loop, label, ready) }
		gui.send(t, "f"+chapterModalDown+chapterModalEnter, "select broken book")
		var before BookDialogState
		wait("File System diagnostic", func() bool {
			before = p.Books()
			return before.Selected == "broken.fb2" && before.Message != "" && chapterCurrentViewName(gui.g) == OpenView
		})
		const pane = filepicker.NewDirectoryPane
		const name = "Aa bBchmq?"
		gui.send(t, "A"+name+chapterModalPgUp+"\x1bOQ", "open and type shortcuts")
		wait("focused directory prompt", func() bool {
			if chapterCurrentViewName(gui.g) != pane || !gui.g.Cursor {
				return false
			}
			x, y := gui.g.CurrentView().Cursor()
			frame := realGUIFrameText(gui.g, pane+"-frame")
			return x == 11 && y == 1 && p.Books() == before && strings.HasPrefix(frame, "╭[New directory]") &&
				strings.Contains(frame, " Enter Create  Esc Cancel ") && strings.Contains(realGUIFrameText(gui.g, pane), " "+name)
		})
		gui.send(t, chapterModalEsc, "cancel")
		wait("restored picker", func() bool {
			return chapterCurrentViewName(gui.g) == OpenView && !gui.g.Cursor && p.Books() == before && !chapterViewPresent(gui.g, pane)
		})
		gui.send(t, "A", "open again")
		wait("blank prompt", func() bool {
			return chapterCurrentViewName(gui.g) == pane && strings.TrimSpace(realGUIFrameText(gui.g, pane)) == ""
		})
		gui.send(t, chapterModalEsc+"a", "cancel and register")
		wait("lowercase registration", func() bool { return chapterCurrentViewName(gui.g) == libraryAddView })
		if entries, err := os.ReadDir(root); err != nil || len(entries) != 1 {
			t.Fatalf("cancel changed directory: %v, %v", entries, err)
		}
	})
}

func TestNewDirectoryCreateRealGUI(t *testing.T) {
	runChapterModalCases(t, t.Name(), func(t *testing.T) {
		root := t.TempDir()
		for _, name := range []string{"Alpha", "Bravo", "Charlie", "Delta", "Echo"} {
			if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
				t.Fatal(err)
			}
		}
		gui, p := startNewDirectoryGUI(t, root)
		resizeChapterModalTerminal(t, gui, 48, 7, "three available rows", readerRoute)
		gui.send(t, "f"+chapterModalDown, "highlight child")
		waitRealGUI(t, gui.g, gui.loop, "Alpha", func() bool { return p.Books().Selected == "Alpha/" })
		gui.send(t, "AZulu"+chapterModalEnter, "create sibling")
		waitRealGUI(t, gui.g, gui.loop, "visible new child", func() bool {
			s := p.Books()
			return chapterCurrentViewName(gui.g) == OpenView && s.Selected == "Zulu/" && s.Top == 5 && s.Message == "" &&
				strings.Contains(realGUIFrameText(gui.g, OpenView), "Zulu/")
		})
		child := filepath.Join(root, "Zulu")
		if info, err := os.Stat(child); err != nil || !info.IsDir() {
			t.Fatalf("missing directory: %v", err)
		}
		gui.send(t, chapterModalEnter, "open new child")
		waitRealGUI(t, gui.g, gui.loop, "browse child", func() bool {
			return p.Books().Selected == "../" && strings.Contains(realGUIFrameText(gui.g, OpenView+"-frame"), "Zulu")
		})
	})
}

func TestNewDirectoryRetryRealGUI(t *testing.T) {
	runChapterModalCases(t, t.Name(), func(t *testing.T) {
		root := t.TempDir()
		gui, p := startNewDirectoryGUI(t, root)
		wait := func(label string, ready func() bool) { waitRealGUI(t, gui.g, gui.loop, label, ready) }
		const pane = filepicker.NewDirectoryPane
		gui.send(t, "fABooks"+chapterModalLeft, "open prompt")
		wait("draft", func() bool {
			return chapterCurrentViewName(gui.g) == pane && strings.Contains(realGUIFrameText(gui.g, pane), "Books")
		})
		if err := os.Mkdir(filepath.Join(root, "Books"), 0700); err != nil {
			t.Fatal(err)
		}
		duplicate := func() bool {
			if chapterCurrentViewName(gui.g) != pane || !gui.g.Cursor {
				return false
			}
			x, y := gui.g.CurrentView().Cursor()
			return x == 5 && y == 1 && strings.Contains(realGUIFrameText(gui.g, "notice"), "│  Directory already exists  │")
		}
		gui.send(t, chapterModalEnter, "confirm duplicate")
		wait("notice", duplicate)
		wait("notice expired", func() bool {
			return !chapterViewPresent(gui.g, "notice") && chapterCurrentViewName(gui.g) == pane && strings.Contains(realGUIFrameText(gui.g, pane), "Books")
		})
		gui.send(t, chapterModalEnter, "confirm again")
		wait("repeated notice", duplicate)
		gui.send(t, "2", "edit name")
		wait("notice dismissed", func() bool {
			return !chapterViewPresent(gui.g, "notice") && strings.Contains(realGUIFrameText(gui.g, pane), "Book2s")
		})
		gui.send(t, chapterModalEnter, "retry")
		wait("created", func() bool { return p.Books().Selected == "Book2s/" && chapterCurrentViewName(gui.g) == OpenView })
		gui.send(t, "A/"+chapterModalEnter, "reject path")
		wait("validation", func() bool {
			return strings.Contains(realGUIFrameText(gui.g, "notice"), "Invalid directory name") && chapterCurrentViewName(gui.g) == pane
		})
		gui.send(t, chapterModalEsc, "cancel after error")
		wait("picker without notice", func() bool {
			return chapterCurrentViewName(gui.g) == OpenView && p.Books().Selected == "Book2s/" && !chapterViewPresent(gui.g, "notice")
		})
	})
}

func TestNewDirectoryExportRealGUI(t *testing.T) {
	runChapterModalCases(t, t.Name(), func(t *testing.T) {
		gui, r, dir := startExportGUI(t)
		wait := func(label string, ready func() bool) { waitRealGUI(t, gui.g, gui.loop, label, ready) }
		const pane = filepicker.NewDirectoryPane
		gui.send(t, "A"+chapterModalEnter, "ignore A in format menu")
		wait("folders", func() bool { return r.Export().Directory == dir && chapterCurrentViewName(gui.g) == "library-export" })
		hint := realGUIUpdate(t, gui.g, gui.loop, "folders hint", func() bool { return strings.Contains(realGUIFrameText(gui.g, "library-export-frame"), "A New") })
		gui.send(t, "ACancel"+chapterModalEsc+chapterModalUp, "cancel and move")
		wait("restored picker", func() bool { return r.Export().Selected == "." && chapterCurrentViewName(gui.g) == "library-export" })
		gui.send(t, "ANew"+chapterModalEnter, "create directory")
		wait("new child", func() bool {
			return r.Export().Selected == "New" && r.Export().Directory == dir && chapterCurrentViewName(gui.g) == "library-export"
		})
		gui.send(t, "ANew"+chapterModalEnter+"\x1bOQ", "retry duplicate and ignore F2")
		wait("duplicate", func() bool {
			return chapterCurrentViewName(gui.g) == pane && strings.Contains(realGUIFrameText(gui.g, "notice"), "Directory already exists") && !r.Export().Loading
		})
		gui.send(t, "2"+chapterModalEnter+chapterModalEnter+"\x1bOQ", "create, descend, choose")
		wait("chosen child", func() bool { return r.Export().Directory == filepath.Join(dir, "New2") && r.Export().Focused == "File" })
		gui.send(t, "A", "edit file")
		wait("literal A", func() bool { return r.Export().Values[0] == "Ada. StoryA.fb2" })
		gui.send(t, chapterModalEsc+"x", "return to catalog")
		wait("query restored", func() bool {
			return chapterCurrentViewName(gui.g) == LibrarySearchPane && r.Library().Query == "Storyx"
		})
		if !hint {
			t.Error("missing Folders hint")
		}
		if _, err := os.Stat(filepath.Join(dir, "Cancel")); !os.IsNotExist(err) {
			t.Fatalf("cancelled directory: %v", err)
		}
	})
}

func TestNewDirectoryHelpRealGUI(t *testing.T) {
	runChapterModalCases(t, t.Name(), func(t *testing.T) {
		gui, p := startNewDirectoryGUI(t, t.TempDir())
		gui.send(t, "f", "open picker")
		waitRealGUI(t, gui.g, gui.loop, "File System", func() bool { return p.Books().Selected == "../" && chapterCurrentViewName(gui.g) == OpenView })
		hint := realGUIUpdate(t, gui.g, gui.loop, "File System hint", func() bool { return strings.Contains(realGUIFrameText(gui.g, OpenView+"-frame"), "A New") })
		gui.send(t, "?", "show help")
		waitRealGUI(t, gui.g, gui.loop, "help", func() bool {
			return chapterCurrentViewName(gui.g) == HelpPane && strings.Contains(realGUIFrameText(gui.g, HelpPane), "A            New directory")
		})
		if !hint {
			t.Error("missing File System hint")
		}
	})
}

func TestNewDirectoryLayoutRealGUI(t *testing.T) {
	runChapterModalCases(t, t.Name(), func(t *testing.T) {
		root := t.TempDir()
		if err := os.Mkdir(filepath.Join(root, "New"), 0700); err != nil {
			t.Fatal(err)
		}
		gui, p := startNewDirectoryGUI(t, root)
		const pane = filepicker.NewDirectoryPane
		gui.send(t, "fANew", "open")
		waitRealGUI(t, gui.g, gui.loop, "centered and shaded", func() bool {
			pos, ok := realGUIViewPosition(gui.g, pane+"-frame")
			if !ok || pos != [4]int{15, 8, 64, 14} || chapterCurrentViewName(gui.g) != pane || !gui.g.Cursor {
				return false
			}
			cells := termbox.CellBuffer()
			start := 11*80 + 17
			if len(cells) < start+46 {
				return false
			}
			row := cells[start : start+46]
			theme := p.activeTheme()
			active := termbox.Attribute(ui.InputBackground(theme.FooterText, theme.FooterBackground))
			if row[0].Bg == active || row[45].Bg == active || row[1].Ch != 'N' {
				return false
			}
			for _, cell := range row[1:45] {
				if cell.Bg != active {
					return false
				}
			}
			return true
		})
		gui.send(t, chapterModalEnter, "duplicate")
		waitRealGUI(t, gui.g, gui.loop, "notice", func() bool { return chapterViewPresent(gui.g, "notice") })
		for _, size := range [][2]int{{30, 7}, {29, 7}, {8, 7}, {8, 8}} {
			width, height := size[0], size[1]
			resizeChapterModalTerminal(t, gui, width, height, "resize", pane)
			waitRealGUI(t, gui.g, gui.loop, "notice or inline feedback", func() bool {
				frame, ok := chapterPaneCellRows(gui.g, pane+"-frame")
				rows, painted := chapterPaneCellRows(gui.g, pane)
				if !ok || !painted || len(frame) != 5 || len(rows) != 3 || !gui.g.Cursor {
					return false
				}
				x, y := gui.g.CurrentView().Cursor()
				if x != 4 || y != 1 {
					return false
				}
				if width == 30 {
					return chapterViewPresent(gui.g, "notice") && strings.Contains(rows[1], "Directory already exists") &&
						strings.Contains(realGUIFrameText(gui.g, pane), " New")
				}
				if !strings.HasPrefix(rows[1], " New") || chapterViewPresent(gui.g, "notice") || strings.TrimSpace(rows[2]) != "Exists" {
					return false
				}
				return width != 8 || frame[0] == "╭[New]─╮" && frame[4] == "╰ ↵ Esc╯" && rows[1] == " New  "
			})
		}
		gui.send(t, "x", "replace duplicate")
		waitRealGUI(t, gui.g, gui.loop, "clear error", func() bool { return !strings.Contains(realGUIFrameText(gui.g, pane), "Exists") })
		resizeChapterModalTerminal(t, gui, 80, 24, "expand", pane)
		gui.send(t, chapterModalEnter, "create after resize")
		waitRealGUI(t, gui.g, gui.loop, "selected child", func() bool { return p.Books().Selected == "Newx/" })
		gui.send(t, "ANew"+chapterModalEnter, "another notice")
		waitRealGUI(t, gui.g, gui.loop, "notice before dismissal", func() bool { return chapterViewPresent(gui.g, "notice") })
		resizeChapterModalTerminal(t, gui, 7, 7, "dismiss File System", readerRoute)
		waitRealGUI(t, gui.g, gui.loop, "cleanup", func() bool {
			return !p.Books().Open && !gui.g.Cursor && !chapterViewPresent(gui.g, pane) && !chapterViewPresent(gui.g, "notice") && !chapterViewPresent(gui.g, OpenView)
		})
	})
}

func TestNewDirectoryExportResizeRealGUI(t *testing.T) {
	runChapterModalCases(t, t.Name(), func(t *testing.T) {
		gui, r, dir := startExportGUI(t)
		const pane = filepicker.NewDirectoryPane
		if err := os.Mkdir(filepath.Join(dir, "Books"), 0700); err != nil {
			t.Fatal(err)
		}
		gui.send(t, chapterModalEnter+"ABooks"+chapterModalEnter, "duplicate folder")
		waitRealGUI(t, gui.g, gui.loop, "notice", func() bool { return chapterViewPresent(gui.g, "notice") })
		for _, height := range []int{7, 8} {
			resizeChapterModalTerminal(t, gui, 12, height, "minimum Folders geometry", pane)
			waitRealGUI(t, gui.g, gui.loop, "compact prompt", func() bool {
				frame, ok := chapterPaneCellRows(gui.g, pane+"-frame")
				rows, painted := chapterPaneCellRows(gui.g, pane)
				x, y := gui.g.CurrentView().Cursor()
				return ok && painted && len(frame) == 5 && len(rows) == 3 && frame[0] == "╭[New dir]─╮" && frame[4] == "╰Enter Esc─╯" &&
					rows[1] == " Books    " && rows[2] == " Exists   " && x == 6 && y == 1 && gui.g.Cursor
			})
		}
		gui.send(t, "2", "edit before dismissal")
		resizeChapterModalTerminal(t, gui, 11, 7, "dismiss export", readerRoute)
		waitRealGUI(t, gui.g, gui.loop, "cleanup", func() bool {
			return !r.Library().Open && r.Export().Format == "" && !gui.g.Cursor && !chapterViewPresent(gui.g, pane) && !chapterViewPresent(gui.g, "notice") && !chapterViewPresent(gui.g, "library-export")
		})
		if _, err := os.Stat(filepath.Join(dir, "Books2")); !os.IsNotExist(err) {
			t.Fatalf("dismissed child: %v", err)
		}
	})
}

func TestNewDirectoryCaretRealGUI(t *testing.T) {
	if os.Getenv(chapterModalRealGUIEnv) != "1" {
		for _, width := range []string{"0", "1"} {
			t.Run(width, func(t *testing.T) {
				runRealGUITest(t, "TestNewDirectoryCaretRealGUI", 80, 24, []string{chapterModalRealGUIEnv + "=1", "RUNEWIDTH_EASTASIAN=" + width}, true)
			})
		}
		return
	}
	root := t.TempDir()
	gui, p := startNewDirectoryGUI(t, root)
	const pane = filepicker.NewDirectoryPane
	check := func(label, visible string, col int) {
		t.Helper()
		waitRealGUI(t, gui.g, gui.loop, label, func() bool {
			if chapterCurrentViewName(gui.g) != pane || !gui.g.Cursor {
				return false
			}
			x, y := gui.g.CurrentView().Cursor()
			rows, ok := chapterPaneCellRows(gui.g, pane)
			return ok && len(rows) == 3 && x == col && y == 1 && strings.TrimSpace(rows[1]) == visible
		})
	}
	gui.send(t, "fA\u0301\x1b[He\x7f", "merge then delete")
	check("merged grapheme removed", "", 1)
	gui.send(t, "漢e\u0301", "wide and combining")
	check("pane cells", "漢e\u0301", 5)
	gui.send(t, chapterModalLeft+"\x1b[3~", "delete combining sequence")
	check("wide only", "漢", 3)
	gui.send(t, "\x7f"+strings.Repeat("x", 50)+"漢e\u0301", "long directory name")
	waitRealGUI(t, gui.g, gui.loop, "scrolled caret", func() bool {
		x, y := gui.g.CurrentView().Cursor()
		return x == 44 && y == 1 && strings.Contains(realGUIFrameText(gui.g, pane), "…")
	})
	resizeChapterModalTerminal(t, gui, 8, 7, "minimum width", pane)
	waitRealGUI(t, gui.g, gui.loop, "caret in four cells", func() bool {
		x, y := gui.g.CurrentView().Cursor()
		rows, ok := chapterPaneCellRows(gui.g, pane)
		return ok && len(rows) == 3 && x == 4 && y == 1 && strings.HasSuffix(strings.TrimSpace(rows[1]), "e\u0301")
	})
	gui.send(t, "\x1b[H"+chapterModalRight+"\x1b[3~"+"\x1b[F", "edit start and return to end")
	gui.send(t, chapterModalEnter, "save untruncated")
	name := strings.Repeat("x", 49) + "漢e\u0301"
	waitRealGUI(t, gui.g, gui.loop, "created long name", func() bool { return chapterCurrentViewName(gui.g) == OpenView && p.Books().Selected == name+"/" })
	if _, err := os.Stat(filepath.Join(root, name)); err != nil {
		t.Fatal(err)
	}
}

func TestNewDirectoryCompactInvalidRealGUI(t *testing.T) {
	runChapterModalCases(t, t.Name(), func(t *testing.T) {
		gui, p := startNewDirectoryGUI(t, t.TempDir())
		const pane = filepicker.NewDirectoryPane
		resizeChapterModalTerminal(t, gui, 8, 7, "minimum picker", readerRoute)
		gui.send(t, "fA/"+chapterModalEnter, "invalid path")
		waitRealGUI(t, gui.g, gui.loop, "readable error", func() bool {
			rows, ok := chapterPaneCellRows(gui.g, pane)
			return ok && len(rows) == 3 && strings.TrimSpace(rows[2]) == "Name?" && chapterCurrentViewName(gui.g) == pane && gui.g.Cursor
		})
		gui.send(t, "\x7fN"+chapterModalEnter, "correct")
		waitRealGUI(t, gui.g, gui.loop, "new directory", func() bool { return chapterCurrentViewName(gui.g) == OpenView && p.Books().Selected == "N/" })
	})
}

func TestNewDirectoryUnicodeNameRealGUI(t *testing.T) {
	runChapterModalCases(t, t.Name(), func(t *testing.T) {
		root := t.TempDir()
		gui, p := startNewDirectoryGUI(t, root)
		gui.send(t, "fA\u00a0\u3000"+chapterModalEnter, "reject Unicode whitespace alone")
		waitRealGUI(t, gui.g, gui.loop, "invalid name", func() bool {
			return chapterCurrentViewName(gui.g) == filepicker.NewDirectoryPane && strings.Contains(realGUIFrameText(gui.g, "notice"), "Invalid directory name")
		})
		gui.send(t, chapterModalEsc, "cancel")
		waitRealGUI(t, gui.g, gui.loop, "File System", func() bool { return chapterCurrentViewName(gui.g) == OpenView })
		for _, name := range []string{"Upper\u00a0Shelf", "👩\u200d💻", "می\u200cروم"} {
			gui.send(t, "A"+name+chapterModalEnter, "create Unicode directory")
			waitRealGUI(t, gui.g, gui.loop, "select "+name, func() bool {
				return chapterCurrentViewName(gui.g) == OpenView && p.Books().Selected == name+"/"
			})
			if info, err := os.Stat(filepath.Join(root, name)); err != nil || !info.IsDir() {
				t.Errorf("missing exact path %q: %v", name, err)
			}
		}
	})
}

func TestNewDirectoryNarrowDraftRealGUI(t *testing.T) {
	if os.Getenv(chapterModalRealGUIEnv) != "1" {
		runRealGUITest(t, t.Name(), 80, 24, []string{chapterModalRealGUIEnv + "=1", "RUNEWIDTH_EASTASIAN=1"}, true)
		return
	}
	root := t.TempDir()
	gui, p := startNewDirectoryGUI(t, root)
	const pane = filepicker.NewDirectoryPane
	resizeChapterModalTerminal(t, gui, 8, 7, "minimum picker", readerRoute)
	gui.send(t, "f", "open picker")
	waitRealGUI(t, gui.g, gui.loop, "picker", func() bool { return chapterCurrentViewName(gui.g) == OpenView && p.Books().Selected == "../" })
	for _, tc := range []struct {
		width               int
		name, keys, visible string
	}{
		{8, "漢漢", "", "漢"},
		{8, "abcdef", chapterModalLeft + chapterModalLeft, "d"},
		{9, "漢漢漢漢", chapterModalLeft, "漢"},
	} {
		resizeChapterModalTerminal(t, gui, tc.width, 7, "narrow field", OpenView)
		gui.send(t, "A"+tc.name+tc.keys, "edit a narrow draft")
		waitRealGUI(t, gui.g, gui.loop, "visible text and caret", func() bool {
			if chapterCurrentViewName(gui.g) != pane || !gui.g.Cursor {
				return false
			}
			rows, ok := chapterPaneCellRows(gui.g, pane)
			x, y := gui.g.CurrentView().Cursor()
			return ok && len(rows) == 3 && x >= 1 && x <= tc.width-4 && y == 1 && strings.Contains(rows[1], tc.visible)
		})
		gui.send(t, chapterModalEnter, "create exact name")
		waitRealGUI(t, gui.g, gui.loop, "selected child", func() bool { return chapterCurrentViewName(gui.g) == OpenView && p.Books().Selected == tc.name+"/" })
		if _, err := os.Stat(filepath.Join(root, tc.name)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNewDirectoryWideUnderlayRealGUI(t *testing.T) {
	runChapterModalCases(t, t.Name(), func(t *testing.T) {
		root := t.TempDir()
		for _, name := range []string{"a", "b", "c", "d", "e123456789012漢"} {
			if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
				t.Fatal(err)
			}
		}
		gui, p := startNewDirectoryGUI(t, root)
		gui.send(t, "f", "open picker")
		const offset = 11*80 + 15
		waitRealGUI(t, gui.g, gui.loop, "wide glyph crossing future frame edge", func() bool {
			return chapterCurrentViewName(gui.g) == OpenView && p.Books().Selected == "../" && termbox.CellBuffer()[offset].Ch == '漢'
		})
		gui.send(t, "A", "open directory prompt")
		waitRealGUI(t, gui.g, gui.loop, "prompt", func() bool { return chapterCurrentViewName(gui.g) == filepicker.NewDirectoryPane && gui.g.Cursor })
		cells := paintedCells(t, gui)
		if cells[offset].Ch != ' ' || cells[offset+1].Ch != '│' {
			t.Errorf("wide underlay crossing left border: %q %q", cells[offset].Ch, cells[offset+1].Ch)
		}
		gui.send(t, chapterModalEsc, "cancel")
		waitRealGUI(t, gui.g, gui.loop, "restored listing", func() bool {
			return chapterCurrentViewName(gui.g) == OpenView && p.Books().Selected == "../" && termbox.CellBuffer()[offset].Ch == '漢'
		})
	})
}
