//go:build linux

package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ader/internal/tui/filepicker"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
	"golang.org/x/sys/unix"
)

func startPickerGUI(t *testing.T, view filepicker.FilePickerView[struct{}]) *chapterModalGUI {
	t.Helper()
	return startPickerGUIWithOpen(t, view, nil)
}

func startPickerGUIWithOpen(t *testing.T, view filepicker.FilePickerView[struct{}], open func()) *chapterModalGUI {
	t.Helper()
	g, err := gocui.NewGui(gocui.Output256)
	if err != nil {
		t.Fatal(err)
	}
	gui := &chapterModalGUI{g: g, barrier: &chapterModalBarrier{}, master: os.NewFile(3, "pty-master")}
	g.SetManagerFunc(func(g *gocui.Gui) error {
		return view.Draw(g, ui.Themes[0])
	})
	if err := view.Bind(g.SetKeybinding); err != nil {
		t.Fatal(err)
	}
	if err := g.SetKeybinding("", gocui.KeyCtrlT, gocui.ModNone, func(*gocui.Gui, *gocui.View) error {
		gui.barrier.count.Add(1)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if open != nil {
		open()
	}
	view.Picker.Enter()
	gui.loop = startRealGUILoop(g)
	t.Cleanup(func() {
		gui.stop(t)
		view.Picker.Exit()
	})
	return gui
}

func TestFilesPickerRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestFilesPickerRealGUI", func(t *testing.T) {
		root := t.TempDir()
		for _, name := range []string{"A", "B"} {
			if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
				t.Fatal(err)
			}
		}
		notes := filepath.Join(root, "notes.txt")
		if err := os.WriteFile(notes, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if err := unix.Mkfifo(filepath.Join(root, "pipe"), 0600); err != nil {
			t.Fatal(err)
		}
		p := filepicker.New(root)
		if len(p.Files) != 4 {
			t.Fatalf("unexpected files %+v", p.Files)
		}
		var opened string
		var cancelled bool
		const pane = "notes-picker"
		gui := startPickerGUI(t, filepicker.FilePickerView[struct{}]{
			Picker: p, Pane: pane,
			Actions: filepicker.Actions{
				LaunchDir: root,
				OpenFile:  func(path string) error { opened = path; return nil },
				Cancel:    func() { cancelled = true },
			},
		})
		waitRealGUI(t, gui.g, gui.loop, "Files pane", func() bool {
			return chapterCurrentViewName(gui.g) == pane
		})
		gui.send(t, "am"+chapterModalDown, "ignore book commands and choose A")
		waitRealGUI(t, gui.g, gui.loop, "wide Files layout", func() bool {
			frame, ok := chapterPaneCellRows(gui.g, pane+"-frame")
			rows, painted := chapterPaneCellRows(gui.g, pane)
			return ok && painted && len(frame) == 18 && len(frame[0]) >= 80 &&
				strings.HasPrefix(frame[0], "╭[Files] ") && strings.HasPrefix(frame[17], "╰ Enter Open  c Launch dir  h Home  Esc Close ") &&
				len(rows) == 16 && strings.TrimSpace(rows[0]) == "" && strings.TrimSpace(rows[15]) == "" &&
				strings.HasPrefix(rows[1], " ../") && strings.HasPrefix(rows[2], " A/") && strings.HasPrefix(rows[4], " notes.txt") &&
				p.FilesList.Selected == 1
		})
		resizeChapterModalTerminal(t, gui, 8, 7, "minimum Files geometry", pane)
		waitRealGUI(t, gui.g, gui.loop, "narrow Files layout", func() bool {
			frame, ok := chapterPaneCellRows(gui.g, pane+"-frame")
			return ok && len(frame) == 7 && frame[0] == "╭[Files╮" && frame[6] == "╰Enter↓╯" &&
				libraryScrollbarColumn(realGUIFrameText(gui.g, pane+"-frame")) == "╮│▓▓░│╯"
		})
		gui.send(t, chapterModalPgDn+chapterModalEnter, "page to notes and open")
		waitRealGUI(t, gui.g, gui.loop, "original notes path", func() bool {
			return opened == notes && p.FilesList.Top == 1
		})
		gui.send(t, chapterModalEsc, "cancel Files")
		waitRealGUI(t, gui.g, gui.loop, "host cancellation", func() bool { return cancelled })
	})
}

func TestFoldersPickerRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestFoldersPickerRealGUI", func(t *testing.T) {
		root := t.TempDir()
		for letter := 'A'; letter <= 'R'; letter++ {
			if err := os.Mkdir(filepath.Join(root, string(letter)), 0700); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(root, "notes.txt"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		var p filepicker.FilePickerPresenter[struct{}]
		p.Open(root, filepicker.Policy[struct{}]{FoldersOnly: true})
		var chosen []string
		var cancelled bool
		const pane = "folder-picker"
		gui := startPickerGUI(t, filepicker.FilePickerView[struct{}]{
			Picker: &p, Pane: pane,
			Current: &filepicker.DirectoryBinding{Key: 's', Hint: "Select", ShortHint: "Use"},
			Actions: filepicker.Actions{
				LaunchDir:       root,
				ChooseDirectory: func(path string) error { chosen = append(chosen, path); return nil },
				Cancel:          func() { cancelled = true },
			},
		})
		waitRealGUI(t, gui.g, gui.loop, "folder pane", func() bool {
			return chapterCurrentViewName(gui.g) == pane
		})
		gui.send(t, chapterModalDown+"s", "choose current directory while A is highlighted")
		waitRealGUI(t, gui.g, gui.loop, "wide Folders layout", func() bool {
			frame, ok := chapterPaneCellRows(gui.g, pane+"-frame")
			rows, painted := chapterPaneCellRows(gui.g, pane)
			return ok && painted && len(frame) == 18 && strings.HasPrefix(frame[0], "╭[Folders] ") &&
				strings.HasPrefix(frame[17], "╰ s Select  Enter Open  c Launch dir  h Home  Esc Close ") &&
				strings.HasSuffix(frame[17], "↓╯") && len(rows) == 16 && strings.HasPrefix(rows[2], " A/") &&
				strings.HasPrefix(rows[14], " M/") && len(p.Files) == 19 && len(chosen) == 1 && chosen[0] == root
		})
		resizeChapterModalTerminal(t, gui, 8, 7, "minimum Folders geometry", pane)
		waitRealGUI(t, gui.g, gui.loop, "narrow Folders layout", func() bool {
			frame, ok := chapterPaneCellRows(gui.g, pane+"-frame")
			return ok && len(frame) == 7 && frame[0] == "╭[Folde╮" && frame[6] == "╰s Use↓╯" &&
				libraryScrollbarColumn(realGUIFrameText(gui.g, pane+"-frame")) == "╮│▓░░│╯"
		})
		gui.send(t, chapterModalPgDn+chapterModalEnter+"s", "page to D, descend and choose")
		waitRealGUI(t, gui.g, gui.loop, "empty D selected", func() bool {
			return p.Dir == filepath.Join(root, "D") && len(chosen) == 2 && chosen[1] == p.Dir &&
				p.FilesList.Selected == 0 && p.FilesList.Top == 0 && len(p.Files) == 1
		})
		gui.send(t, chapterModalBackspace+chapterModalEsc, "return to root and cancel")
		waitRealGUI(t, gui.g, gui.loop, "folder cancellation", func() bool {
			return cancelled && p.Dir == root && len(chosen) == 2
		})
	})
}

func TestFilesPickerUndersizedRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestFilesPickerUndersizedRealGUI", func(t *testing.T) {
		const pane = "small-picker"
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "notes.txt"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		p := filepicker.New(root)
		var opened int
		gui := startPickerGUI(t, filepicker.FilePickerView[struct{}]{
			Picker: p, Pane: pane,
			Actions: filepicker.Actions{
				OpenFile: func(string) error { opened++; return nil },
			},
		})
		waitRealGUI(t, gui.g, gui.loop, "initial pane", func() bool {
			return chapterCurrentViewName(gui.g) == pane
		})
		gui.send(t, chapterModalDown, "highlight notes.txt")
		waitRealGUI(t, gui.g, gui.loop, "file selected", func() bool {
			return p.Files[p.FilesList.Selected].Name == "notes.txt"
		})
		setRealGUITerminalSize(t, 7, 7)
		waitRealGUI(t, gui.g, gui.loop, "picker closes below minimum width", func() bool {
			width, _ := gui.g.Size()
			return width == 7 && !chapterViewPresent(gui.g, pane) && !chapterViewPresent(gui.g, pane+"-frame")
		})
		gui.send(t, chapterModalEnter, "send Enter after the picker is gone")
		if count := realGUIUpdate(t, gui.g, gui.loop, "count file opens", func() int { return opened }); count != 0 {
			t.Fatalf("removed picker invoked OpenFile %d times", count)
		}
	})
}

func TestFilesPickerUnicodeSuffixRealGUI(t *testing.T) {
	t.Setenv("RUNEWIDTH_EASTASIAN", "0")
	runChapterModalCases(t, "TestFilesPickerUnicodeSuffixRealGUI", func(t *testing.T) {
		const pane = "unicode-picker"
		const name = "A\u0301\u0338BC"
		root := t.TempDir()
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
		p := filepicker.New(root)
		var opened string
		gui := startPickerGUI(t, filepicker.FilePickerView[struct{}]{
			Picker: p, Pane: pane,
			Label: func(e filepicker.Entry[struct{}]) (string, string) { return e.Name, "TXT" },
			Actions: filepicker.Actions{
				OpenFile: func(path string) error { opened = path; return nil },
			},
		})
		waitRealGUI(t, gui.g, gui.loop, "initial pane", func() bool {
			return chapterCurrentViewName(gui.g) == pane
		})
		resizeChapterModalTerminal(t, gui, 12, 7, "eight content cells", pane)
		row := func() string {
			sample := sampleRealGUIRow(gui.g, pane, 2)
			if !sample.ok || len(sample.cells) != 10 {
				return ""
			}
			return realGUICellsText(sample.cells)
		}
		checkRow := func(label string) string {
			t.Helper()
			painted := realGUIUpdate(t, gui.g, gui.loop, label, row)
			if !strings.HasPrefix(painted, " ") || !strings.HasSuffix(painted, " TXT ") {
				t.Fatalf("%s painted %q, want blank margins and fixed TXT suffix", label, painted)
			}
			return painted
		}
		checkRow("unfocused file")
		gui.send(t, chapterModalDown, "highlight the decomposed name")
		waitRealGUI(t, gui.g, gui.loop, "selected file", func() bool {
			return p.Files[p.FilesList.Selected].Name == name
		})
		initial := checkRow("selected file")
		waitRealGUI(t, gui.g, gui.loop, "horizontal scrolling", func() bool {
			return row() != initial
		})
		checkRow("scrolled file")
		gui.send(t, chapterModalEnter, "open the original path")
		if got := realGUIUpdate(t, gui.g, gui.loop, "selected path", func() string { return opened }); got != path {
			t.Fatalf("opened %q, want %q", got, path)
		}
	})
}

func TestFavoritePickerBindBeforeOpenRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestFavoritePickerBindBeforeOpenRealGUI", func(t *testing.T) {
		root := t.TempDir()
		child := filepath.Join(root, "Books")
		if err := os.Mkdir(child, 0700); err != nil {
			t.Fatal(err)
		}
		var p filepicker.FilePickerPresenter[struct{}]
		var saved, opened string
		view := filepicker.FilePickerView[struct{}]{
			Picker: &p, Pane: "picker", Favorites: true,
			Actions: filepicker.Actions{Favorites: &filepicker.FavoriteActions{
				Add:  func(path string) (bool, error) { saved = path; return true, nil },
				Open: func(current string, _ func(string) error) error { opened = current; return nil },
			}},
		}
		gui := startPickerGUIWithOpen(t, view, func() { p.Open(root, filepicker.Policy[struct{}]{Favorites: true}) })
		waitRealGUI(t, gui.g, gui.loop, "initial parent", func() bool {
			return chapterCurrentViewName(gui.g) == view.Pane && p.Files[p.FilesList.Selected].Name == ".."
		})
		gui.send(t, chapterModalDown+"bB", "save highlighted folder and open Favorites")
		if !realGUIUpdate(t, gui.g, gui.loop, "verify callbacks", func() bool { return saved == child && opened == root }) {
			t.Fatal("pre-open bindings did not invoke both callbacks")
		}
	})
}
