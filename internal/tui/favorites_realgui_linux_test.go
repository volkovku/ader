package tui

import (
	"ader/internal/history"
	"errors"
	"github.com/jroimartin/gocui"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ader/internal/tui/favorites"
)

func TestFileSystemFavoritesRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestFileSystemFavoritesRealGUI", func(t *testing.T) {
		t.Setenv("XDG_STATE_HOME", t.TempDir())
		root := t.TempDir()
		child := filepath.Join(root, "Novels")
		if err := os.Mkdir(child, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "story.fb2"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		p, err := NewAppPresenter(StartupOptions{Resume: true, StartDir: root})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		gui := startChapterModalGUI(t, p)
		wait := func(label string, ready func() bool) { waitRealGUI(t, gui.g, gui.loop, label, ready) }
		notice := func() string {
			v, err := gui.g.ViewByPosition(40, 12)
			if err != nil {
				return ""
			}
			return v.Buffer()
		}
		gui.send(t, "fB", "open empty Favorites")
		wait("empty list", func() bool {
			return chapterCurrentViewName(gui.g) == favorites.Pane && strings.Contains(realGUIFrameText(gui.g, favorites.Pane), "No favorites")
		})
		gui.send(t, chapterModalEsc+chapterModalDown+"b", "save highlighted folder")
		wait("success notice", func() bool {
			return chapterCurrentViewName(gui.g) == OpenView && p.Books().Selected == "Novels/" && strings.Contains(notice(), "│  Directory added to favorites") && strings.Contains(notice(), "│  "+child)
		})
		gui.send(t, "bB", "duplicate then open list")
		wait("single path", func() bool {
			return chapterCurrentViewName(gui.g) == favorites.Pane && p.Favorites().Selected == child && !strings.Contains(notice(), "Directory added")
		})
		gui.send(t, chapterModalEsc+chapterModalDown+"b", "reject file")
		wait("file notice", func() bool {
			return chapterCurrentViewName(gui.g) == OpenView && p.Books().Selected == "story.fb2" && strings.Contains(notice(), "│  Files cannot be added to favorites  │")
		})
		gui.send(t, "B"+chapterModalEnter, "browse favorite")
		wait("browse", func() bool {
			return chapterCurrentViewName(gui.g) == OpenView && p.Books().Selected == "../" && strings.Contains(realGUIFrameText(gui.g, OpenView+"-frame"), "Novels")
		})
	})
}

func TestFavoritesSearchRealGUI(t *testing.T) {
	runChapterModalCases(t, "TestFavoritesSearchRealGUI", func(t *testing.T) {
		t.Setenv("XDG_STATE_HOME", t.TempDir())
		root := t.TempDir()
		first := filepath.Join(root, "A")
		second := filepath.Join(root, "bBdNn", "Books")
		third := filepath.Join(root, "bbdnn", "Files")
		for _, path := range []string{first, second, third} {
			if err := os.MkdirAll(path, 0700); err != nil {
				t.Fatal(err)
			}
			if _, err := history.AddFavorite(path); err != nil {
				t.Fatal(err)
			}
		}
		p, err := NewAppPresenter(StartupOptions{Resume: true, StartDir: root})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		gui := startChapterModalGUI(t, p)
		wait := func(label string, ready func() bool) { waitRealGUI(t, gui.g, gui.loop, label, ready) }
		gui.send(t, "fB", "open list")
		wait("first", func() bool { return chapterCurrentViewName(gui.g) == favorites.Pane && p.Favorites().Selected == first })
		gui.send(t, "/bBdNnx\x7f"+chapterModalDown+"\x1b[3~?", "query and help")
		wait("search Help", func() bool {
			return chapterCurrentViewName(gui.g) == HelpPane && p.Favorites().Query == "bBdNn" && p.Favorites().Selected == first && strings.Contains(p.Help(), "search")
		})
		gui.send(t, chapterModalEsc+chapterModalEnter, "restore query and search")
		wait("match full path", func() bool {
			return chapterCurrentViewName(gui.g) == favorites.Pane && p.Favorites().Selected == second
		})
		gui.send(t, "n", "repeat")
		wait("next", func() bool { return p.Favorites().Selected == third })
		gui.send(t, "/"+chapterModalEnter, "repeat empty query")
		wait("wrap", func() bool { return p.Favorites().Selected == second })
		gui.send(t, "N/["+chapterModalEnter, "invalid")
		wait("invalid", func() bool {
			return p.Favorites().Message == "Invalid search pattern" && p.Favorites().Selected == third
		})
		gui.send(t, "/none"+chapterModalEnter, "miss")
		wait("miss", func() bool { return p.Favorites().Message == "Pattern not found" && p.Favorites().Selected == third })
		gui.send(t, "?", "list help")
		wait("list Help", func() bool { return p.Help() == "Favorites" && chapterCurrentViewName(gui.g) == HelpPane })
		gui.send(t, "?"+chapterModalUp+"dYN?bB"+chapterModalDown+chapterModalEnter, "ask and ignore input")
		wait("exclusive question", func() bool {
			return chapterCurrentViewName(gui.g) == favorites.RemovePane && p.Favorites().Confirming == second && !p.HelpOpen
		})
		gui.send(t, "n"+chapterModalDown+"\x1b[3~", "cancel and ask on next")
		wait("new question", func() bool { return p.Favorites().Confirming == third })
		gui.send(t, chapterModalEsc+"y"+chapterModalUp+"dy", "cancel, ignore stale y and remove")
		wait("one removal", func() bool { return p.Favorites().Selected == third && len(p.Favorites().Paths) == 2 })
		gui.send(t, "/"+chapterModalEsc+chapterModalDown, "leave search and move picker")
		wait("return", func() bool {
			return !p.Favorites().Active && chapterCurrentViewName(gui.g) == OpenView && p.Books().Selected == "A/"
		})
		gui.send(t, "Bd", "ask before quit")
		wait("question", func() bool { return chapterCurrentViewName(gui.g) == favorites.RemovePane })
		writeRealGUIInput(t, gui.master, "\x03", "quit during confirmation")
		select {
		case <-gui.loop.done:
			if !errors.Is(gui.loop.err, gocui.ErrQuit) {
				t.Fatal(gui.loop.err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("Ctrl+C did not quit")
		}
	})
}

func TestFavoritesLayoutRealGUI(t *testing.T) {
	if os.Getenv(chapterModalRealGUIEnv) != "1" {
		for _, width := range []string{"0", "1"} {
			runRealGUITest(t, t.Name(), 80, 24, []string{chapterModalRealGUIEnv + "=1", "RUNEWIDTH_EASTASIAN=" + width}, true)
		}
		return
	}
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := t.TempDir()
	var paths []string
	for letter := 'A'; letter <= 'T'; letter++ {
		path := filepath.Join(root, string(letter)+"界")
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		if _, err := history.AddFavorite(path); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	p, err := NewAppPresenter(StartupOptions{Resume: true, StartDir: root})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	gui := startChapterModalGUI(t, p)
	gui.send(t, "f"+chapterModalPgDn+"B", "page picker and open list")
	wait := func(label string, ready func() bool) { waitRealGUI(t, gui.g, gui.loop, label, ready) }
	frameRow := func(row int) string {
		var text strings.Builder
		for _, cell := range sampleRealGUIRow(gui.g, favorites.Pane+"-frame", row).cells {
			text.WriteRune(cell.ch)
		}
		return text.String()
	}
	wait("full layout", func() bool {
		frame, ok := chapterPaneCellRows(gui.g, favorites.Pane+"-frame")
		rows, painted := chapterPaneCellRows(gui.g, favorites.Pane)
		return ok && painted && len(frame) == 18 && len(rows) == 16 && strings.HasPrefix(frameRow(0), "╭[Favorites]") && strings.Contains(frame[17], "d / Delete Remove") && strings.Contains(rows[1], paths[0]) && strings.TrimSpace(rows[14]) == "" && p.Books().Top == 8
	})
	gui.send(t, chapterModalPgDn, "thirteen rows")
	wait("selected N", func() bool { return p.Favorites().Selected == paths[13] && p.Favorites().Top == 7 })
	resizeChapterModalTerminal(t, gui, 8, 7, "minimum", favorites.Pane)
	gui.send(t, chapterModalPgDn, "two rows")
	wait("selected P", func() bool {
		frame, ok := chapterPaneCellRows(gui.g, favorites.Pane+"-frame")
		rows, painted := chapterPaneCellRows(gui.g, favorites.Pane)
		return ok && painted && len(frame) == 7 && frameRow(0) == "╭[Favs]╮" && frameRow(6) == "╰d /Esc╯" && strings.Contains(rows[2], "P界") && p.Favorites().Selected == paths[15] && p.Favorites().Top == 14
	})
	gui.send(t, "d", "ask")
	wait("compact question", func() bool {
		return chapterCurrentViewName(gui.g) == favorites.RemovePane && strings.Contains(realGUIFrameText(gui.g, favorites.RemovePane), "P界")
	})
	resizeChapterModalTerminal(t, gui, 80, 24, "covered at full size", favorites.RemovePane)
	wait("covered positions", func() bool {
		return p.Favorites().Top == 14 && p.Books().Top == 8 && p.Favorites().Confirming == paths[15]
	})
	resizeChapterModalTerminal(t, gui, 8, 7, "minimum again", favorites.RemovePane)
	gui.send(t, "n?", "cancel and open Help")
	wait("help", func() bool { return chapterCurrentViewName(gui.g) == HelpPane && p.Favorites().Selected == paths[15] })
	resizeChapterModalTerminal(t, gui, 7, 7, "close all", readerRoute)
	wait("reader", func() bool {
		return !p.Favorites().Active && !p.HelpOpen && !p.Books().Open && !chapterViewPresent(gui.g, favorites.Pane) && !chapterViewPresent(gui.g, HelpPane)
	})
}
