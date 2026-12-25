//go:build linux

package tui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ader/internal/history"

	"github.com/jroimartin/gocui"
	"github.com/nsf/termbox-go"
)

func TestBookSearchRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestBookSearchRealGUI$", func(t *testing.T) {
		root := t.TempDir()
		t.Setenv("XDG_STATE_HOME", root)
		path := filepath.Join(root, "wood.fb2")
		body := "<FictionBook><body><section>" + strings.Repeat("<p>One.</p>", 48) +
			"</section><section><title><p>Wood</p></title><p>At dusk the fox left the wood.</p></section></body></FictionBook>"
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		p, err := NewAppPresenter(StartupOptions{Path: path})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		gui := startChapterModalGUI(t, p)
		waitRealGUI(t, gui.g, gui.loop, "initial reader", func() bool {
			return chapterCurrentViewName(gui.g) == "status" && strings.Contains(realGUIFrameText(gui.g, "left"), "One.")
		})
		reversed := func(name string) string { return chapterModalReverseText(sampleChapterPane(gui.g, name)) }
		gui.send(t, "/fo", "open search and type in one batch")
		waitRealGUI(t, gui.g, gui.loop, "focused query", func() bool {
			return gui.g.Cursor && strings.HasPrefix(realGUIFrameText(gui.g, chapterCurrentViewName(gui.g)), "/fo") &&
				reversed("left") == "fo" && strings.Contains(realGUIFrameText(gui.g, "left"), "At dusk") &&
				strings.Contains(realGUIFrameText(gui.g, "status"), "Search book") &&
				strings.HasSuffix(realGUIFrameText(gui.g, "status"), "Enter Preview  Esc Cancel")
		})
		gui.send(t, "nNlq?/", "literal characters after live result")
		waitRealGUI(t, gui.g, gui.loop, "editable query", func() bool {
			return gui.g.Cursor && p.SearchState().Query == "fonNlq?/" && reversed("left") == "" &&
				strings.Contains(realGUIFrameText(gui.g, "left"), "One.")
		})
		gui.send(t, strings.Repeat(chapterModalBackspace2, 6)+"x", "narrow the query")
		waitRealGUI(t, gui.g, gui.loop, "new live result", func() bool {
			return gui.g.Cursor && reversed("left") == "fox" && p.SearchState().Query == "fox"
		})
		gui.send(t, chapterModalEnter, "search")
		waitRealGUI(t, gui.g, gui.loop, "preview page and excerpt", func() bool {
			focus := chapterCurrentViewName(gui.g)
			return !gui.g.Cursor && reversed("left") == "fox" && reversed(focus) == "fox" &&
				strings.Contains(realGUIFrameText(gui.g, focus), "At dusk the fox left the wood.") &&
				strings.HasPrefix(realGUIFrameText(gui.g, "status"), "Wood") &&
				strings.Contains(realGUIFrameText(gui.g, "left-frame"), "╭")
		})
		gui.send(t, chapterModalEsc+"l", "cancel and immediately switch layout")
		waitRealGUI(t, gui.g, gui.loop, "restored reader", func() bool {
			return chapterCurrentViewName(gui.g) == "status" && !gui.g.Cursor && !chapterViewPresent(gui.g, "right") &&
				strings.Contains(realGUIFrameText(gui.g, "left"), "One.") && reversed("left") == "" &&
				strings.Contains(realGUIFrameText(gui.g, "book-status"), "? - help") &&
				!strings.Contains(realGUIFrameText(gui.g, "status"), "Wood")
		})
	})
}

func TestBookSearchResumeRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestBookSearchResumeRealGUI$", func(t *testing.T) {
		p := newBrowserTranslationReader(t, StartupOptions{}, "fox and FOX and Fox")
		gui := startChapterModalGUI(t, p)
		waitRealGUI(t, gui.g, gui.loop, "initial reader", func() bool {
			return chapterCurrentViewName(gui.g) == "status" && strings.Contains(realGUIFrameText(gui.g, "left"), "fox and FOX and Fox")
		})
		check := func(want string) {
			t.Helper()
			waitRealGUI(t, gui.g, gui.loop, "preview "+want, func() bool {
				focus := chapterCurrentViewName(gui.g)
				return !gui.g.Cursor && p.SearchState().Preview && !p.SearchState().Searching &&
					chapterModalReverseText(sampleChapterPane(gui.g, "left")) == want &&
					chapterModalReverseText(sampleChapterPane(gui.g, focus)) == want
			})
		}
		gui.send(t, "/fox"+chapterModalEnter, "initial search")
		check("fox")
		gui.send(t, "n", "move")
		check("FOX")
		gui.send(t, chapterModalEsc+"N", "cancel and resume backward")
		check("Fox")
		gui.send(t, chapterModalEsc+"n", "cancel and resume forward")
		check("fox")
		gui.send(t, "n"+chapterModalEnter+"N", "save and resume backward")
		check("Fox")
		gui.send(t, chapterModalEsc, "return to reader")
		waitRealGUI(t, gui.g, gui.loop, "saved position restored", func() bool {
			return chapterCurrentViewName(gui.g) == "status" && p.Reading().Position.Offset == 8 &&
				chapterModalReverseText(sampleChapterPane(gui.g, "left")) == ""
		})
	})
}

func TestBookSearchCounterRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestBookSearchCounterRealGUI$", func(t *testing.T) {
		root := t.TempDir()
		t.Setenv("XDG_STATE_HOME", root)
		title := os.Getenv(chapterModalCaseEnv)
		path := filepath.Join(root, "chapters.fb2")
		body := "<FictionBook><body><section><title><p>" + title + "</p></title><p>fox FOX</p></section></body></FictionBook>"
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		p, err := NewAppPresenter(StartupOptions{Path: path})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		gui := startChapterModalGUI(t, p)
		waitRealGUI(t, gui.g, gui.loop, "initial reader", func() bool {
			return chapterCurrentViewName(gui.g) == "status" && strings.Contains(realGUIFrameText(gui.g, "left"), "fox FOX")
		})
		gui.send(t, "/fox", "live search")
		waitRealGUI(t, gui.g, gui.loop, "no count in editor", func() bool {
			return gui.g.Cursor && p.SearchState().Match.End > 0 && !strings.Contains(realGUIFrameText(gui.g, "status"), "[")
		})
		check := func(want string) {
			t.Helper()
			waitRealGUI(t, gui.g, gui.loop, "status "+want, func() bool {
				rows, ok := chapterPaneCellRows(gui.g, "status")
				display := title
				if title == "A\u0301\u0338BC" {
					display = "Á<U+0338>BC"
				} else if title == "A\u0338" {
					display = "A<U+0338>"
				}
				return ok && len(rows) == 1 && strings.HasPrefix(rows[0], display) &&
					strings.HasSuffix(rows[0], want) && !gui.g.Cursor
			})
		}
		gui.send(t, chapterModalEnter, "preview")
		check("[1/2]")
		gui.send(t, "N", "wrap backward")
		check("[2/2]")
		gui.send(t, "n", "wrap forward")
		check("[1/2]")
		gui.send(t, chapterModalEsc+"N", "resume last visible result")
		check("[2/2]")
		focus := realGUIUpdate(t, gui.g, gui.loop, "focus", func() string { return chapterCurrentViewName(gui.g) })
		resizeChapterModalTerminal(t, gui, 32, 12, "intermediate width", focus)
		check("[2/2]")
		for _, height := range []int{7, 8} {
			resizeChapterModalTerminal(t, gui, 8, height, "minimum width", focus)
			switch title {
			case "Ch", "漢":
				check(" [2/2]")
			case "Wood":
				check(" n/N")
			default:
				waitRealGUI(t, gui.g, gui.loop, "combining marks take priority", func() bool {
					rows, ok := chapterPaneCellRows(gui.g, "status")
					return ok && len(rows) == 1 && strings.HasPrefix(rows[0], title) && !strings.Contains(rows[0], "[")
				})
			}
		}
		resizeChapterModalTerminal(t, gui, 80, 24, "restore width", focus)
		check("[2/2]")
		realGUIUpdate(t, gui.g, gui.loop, "fail save", func() bool {
			p.SavePosition = func(history.Position, float64) error { return errors.New("read only") }
			return true
		})
		gui.send(t, chapterModalEnter, "retry message")
		waitRealGUI(t, gui.g, gui.loop, "retry and counter", func() bool {
			row := realGUIFrameText(gui.g, "status")
			return strings.Contains(row, "Enter Retry") && strings.HasSuffix(row, "[2/2]")
		})
		resizeChapterModalTerminal(t, gui, 8, 6, "undersized exit", "status")
		resizeChapterModalTerminal(t, gui, 80, 24, "reader restored", "status")
		waitRealGUI(t, gui.g, gui.loop, "counter cleared", func() bool {
			return !strings.Contains(realGUIFrameText(gui.g, "status"), "[2/2]") && !p.SearchState().Open
		})
	}, "Wood", "Ch", "漢", "A\u0301\u0338BC", "A\u0338")
}

func TestBookSearchNavigationRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestBookSearchNavigationRealGUI$", func(t *testing.T) {
		root := t.TempDir()
		t.Setenv("XDG_STATE_HOME", root)
		path := filepath.Join(root, "repeat.fb2")
		body := "<FictionBook><body><section><p>fox and FOX and Fox</p></section></body></FictionBook>"
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		p, err := NewAppPresenter(StartupOptions{Path: path})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		gui := startChapterModalGUI(t, p)
		waitRealGUI(t, gui.g, gui.loop, "initial reader", func() bool {
			return strings.Contains(realGUIFrameText(gui.g, "left"), "fox and FOX and Fox")
		})
		check := func(want string) {
			t.Helper()
			waitRealGUI(t, gui.g, gui.loop, "highlight "+want, func() bool {
				return chapterModalReverseText(sampleChapterPane(gui.g, "left")) == want &&
					chapterModalReverseText(sampleChapterPane(gui.g, chapterCurrentViewName(gui.g))) == want
			})
		}
		gui.send(t, "/fox"+chapterModalEnter, "search")
		check("fox")
		gui.send(t, "n", "next")
		check("FOX")
		gui.send(t, "N", "previous")
		check("fox")
		gui.send(t, "N", "wrap")
		check("Fox")
		gui.send(t, "/and"+chapterModalEnter, "replace search")
		check("and")
		gui.send(t, "ql?vcBfrLtos "+chapterModalPgDn, "ignore reader commands")
		check("and")
		gui.send(t, chapterModalEnter+"l", "confirm and immediately switch layout")
		waitRealGUI(t, gui.g, gui.loop, "confirmed jump", func() bool {
			return chapterCurrentViewName(gui.g) == "status" && p.Reading().Visible == 1 &&
				p.Reading().Position.Offset == 4 && chapterModalReverseText(sampleChapterPane(gui.g, "left")) == ""
		})
	})
}

func TestBookSearchQuitRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestBookSearchQuitRealGUI$", func(t *testing.T) {
		p := newBrowserTranslationReader(t, StartupOptions{}, "One fox.")
		gui := startChapterModalGUI(t, p)
		waitRealGUI(t, gui.g, gui.loop, "reader", func() bool { return chapterCurrentViewName(gui.g) == "status" })
		gui.send(t, "/fox"+chapterModalEnter, "search")
		waitRealGUI(t, gui.g, gui.loop, "preview", func() bool { return p.SearchState().Preview })
		writeRealGUIInput(t, gui.master, "\x03", "quit with a preview")
		select {
		case <-gui.loop.done:
			if !errors.Is(gui.loop.err, gocui.ErrQuit) || p.Reading().Position.Offset != 0 {
				t.Fatalf("quit = %v, reading = %+v", gui.loop.err, p.Reading())
			}
		case <-time.After(5 * time.Second):
			t.Fatal("Ctrl+C did not quit")
		}
	})
}

func TestBookSearchPendingCancelRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestBookSearchPendingCancelRealGUI$", func(t *testing.T) {
		p := newBrowserTranslationReader(t, StartupOptions{}, "fox")
		gui := startChapterModalGUI(t, p)
		waitRealGUI(t, gui.g, gui.loop, "initial reader", func() bool {
			return chapterCurrentViewName(gui.g) == "status" && strings.Contains(realGUIFrameText(gui.g, "left"), "fox")
		})
		gui.send(t, "/fox"+chapterModalEnter+chapterModalEsc+"l", "submit and cancel in a batch")
		waitRealGUI(t, gui.g, gui.loop, "reader owns the next key", func() bool {
			return chapterCurrentViewName(gui.g) == "status" && !gui.g.Cursor && p.Reading().Visible == 1 &&
				p.Reading().Position.Offset == 0 && !p.SearchState().Open && chapterModalReverseText(sampleChapterPane(gui.g, "left")) == ""
		})
	})
}

func TestBookSearchColorsRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestBookSearchColorsRealGUI$", func(t *testing.T) {
		root := t.TempDir()
		t.Setenv("XDG_STATE_HOME", root)
		theme := Themes[ThemeIndexForID(os.Getenv(chapterModalCaseEnv))]
		if err := history.SaveTheme(theme.ID); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(root, "colors.fb2")
		body := "<FictionBook><body><section><p>xx</p>" + strings.Repeat("<p>One.</p>", 8) + "<p>x</p></section></body></FictionBook>"
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		p, err := NewAppPresenter(StartupOptions{Path: path})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		gui := startChapterModalGUI(t, p)
		cells := func(name string) []termbox.Cell {
			left, top, right, bottom, err := gui.g.ViewPosition(name)
			if err != nil {
				return nil
			}
			var result []termbox.Cell
			for y := top + 1; y < bottom; y++ {
				for x := left + 1; x < right; x++ {
					cell := termbox.GetCell(x, y)
					if cell.Ch == 'x' {
						result = append(result, cell)
					}
				}
			}
			return result
		}
		waitRealGUI(t, gui.g, gui.loop, "initial spread", func() bool {
			return len(cells("left")) == 2 && len(cells("right")) == 1
		})
		ordinary := termbox.Attribute(theme.PageBackground)
		check := func(active int, editing bool) {
			t.Helper()
			waitRealGUI(t, gui.g, gui.loop, "active and muted page cells", func() bool {
				hits := append(cells("left"), cells("right")...)
				if len(hits) != 3 || gui.g.Cursor != editing {
					return false
				}
				var muted termbox.Attribute
				for i, hit := range hits {
					if i == active {
						if hit.Fg&termbox.AttrReverse == 0 || hit.Bg != ordinary {
							return false
						}
					} else {
						if hit.Fg&termbox.AttrReverse != 0 || hit.Bg == ordinary || hit.Bg == 0 || hit.Bg == termbox.Attribute(theme.PageText) {
							return false
						}
						if muted != 0 && muted != hit.Bg {
							return false
						}
						muted = hit.Bg
					}
				}
				return editing || chapterModalReverseText(sampleChapterPane(gui.g, chapterCurrentViewName(gui.g))) == "x"
			})
		}
		gui.send(t, "/x", "live search")
		check(0, true)
		gui.send(t, chapterModalEnter+"n", "preview and move")
		check(1, false)
		gui.send(t, "N", "move back")
		check(0, false)
		save := realGUIUpdate(t, gui.g, gui.loop, "simulate a failed save", func() func(history.Position, float64) error {
			original := p.SavePosition
			p.SavePosition = func(history.Position, float64) error { return errors.New("read only") }
			return original
		})
		gui.send(t, chapterModalEnter, "failed save")
		waitRealGUI(t, gui.g, gui.loop, "Enter retry", func() bool {
			return strings.Contains(realGUIFrameText(gui.g, "status"), "Enter Retry") && p.Reading().Position.Offset == 0
		})
		check(0, false)
		realGUIUpdate(t, gui.g, gui.loop, "restore saving", func() bool {
			p.SavePosition = save
			return true
		})
		gui.send(t, chapterModalEsc, "cancel")
		waitRealGUI(t, gui.g, gui.loop, "unhighlighted reader", func() bool {
			hits := append(cells("left"), cells("right")...)
			if len(hits) != 3 || chapterCurrentViewName(gui.g) != "status" {
				return false
			}
			for _, hit := range hits {
				if hit.Bg != ordinary || hit.Fg&termbox.AttrReverse != 0 {
					return false
				}
			}
			return true
		})
		gui.send(t, "/x"+chapterModalEnter, "search again")
		check(0, false)
		gui.send(t, "n"+chapterModalEnter, "jump to the second adjacent hit")
		waitRealGUI(t, gui.g, gui.loop, "clear all search emphasis", func() bool {
			hits := append(cells("left"), cells("right")...)
			if len(hits) != 3 || chapterCurrentViewName(gui.g) != "status" || p.Reading().Position.Offset != 1 {
				return false
			}
			for _, hit := range hits {
				if hit.Bg != ordinary || hit.Fg&termbox.AttrReverse != 0 {
					return false
				}
			}
			return true
		})
	}, "gruvbox-dark", "gruvbox-light")
}

func TestBookSearchLiveLayoutRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestBookSearchLiveLayoutRealGUI$", func(t *testing.T) {
		p := newBrowserTranslationReader(t, StartupOptions{}, "fox fox")
		gui := startChapterModalGUI(t, p)
		waitRealGUI(t, gui.g, gui.loop, "initial reader", func() bool {
			return chapterCurrentViewName(gui.g) == "status" && strings.Contains(realGUIFrameText(gui.g, "left"), "fox")
		})
		gui.send(t, "/fox", "live search")
		waitRealGUI(t, gui.g, gui.loop, "first occurrence", func() bool {
			return gui.g.Cursor && p.SearchState().Match.End == 3
		})
		focus := realGUIUpdate(t, gui.g, gui.loop, "query focus", func() string { return chapterCurrentViewName(gui.g) })
		for _, size := range [][2]int{{32, 12}, {8, 7}, {8, 8}} {
			resizeChapterModalTerminal(t, gui, size[0], size[1], "reflow editor", focus)
			waitRealGUI(t, gui.g, gui.loop, "focused query and page", func() bool {
				rows, ok := chapterPaneCellRows(gui.g, focus)
				return ok && len(rows) == 1 && strings.TrimSpace(rows[0]) == "/fox" &&
					textSelectionCaretAt(gui.g, focus, 4, 0) && strings.HasPrefix(realGUIFrameText(gui.g, "status"), "Search") &&
					chapterModalReverseText(sampleChapterPane(gui.g, "left")) != "" && strings.Contains(realGUIFrameText(gui.g, "left-frame"), "╭")
			})
		}
		gui.send(t, chapterModalEnter, "switch to preview")
		waitRealGUI(t, gui.g, gui.loop, "compact excerpt", func() bool {
			return !gui.g.Cursor && chapterModalReverseText(sampleChapterPane(gui.g, focus)) == "fox"
		})
		resizeChapterModalTerminal(t, gui, 8, 6, "undersized exit", "status")
		resizeChapterModalTerminal(t, gui, 80, 24, "reading restored", "status")
		waitRealGUI(t, gui.g, gui.loop, "reader footer", func() bool {
			return p.Reading().Position.Offset == 0 && !p.SearchState().Open &&
				strings.Contains(realGUIFrameText(gui.g, "book-status"), "? - help") &&
				chapterModalReverseText(sampleChapterPane(gui.g, "left")) == ""
		})
	})
}

func TestBookSearchEditingRealGUI(t *testing.T) {
	if os.Getenv(chapterModalRealGUIEnv) != "1" {
		for _, mode := range []string{"0", "1"} {
			t.Run(mode, func(t *testing.T) {
				runRealGUITest(t, "TestBookSearchEditingRealGUI", 80, 24, []string{chapterModalRealGUIEnv + "=1", "RUNEWIDTH_EASTASIAN=" + mode}, true)
			})
		}
		return
	}
	p := newBrowserTranslationReader(t, StartupOptions{}, "fox")
	gui := startChapterModalGUI(t, p)
	waitRealGUI(t, gui.g, gui.loop, "initial reader", func() bool {
		return chapterCurrentViewName(gui.g) == "status" && strings.Contains(realGUIFrameText(gui.g, "left"), "fox")
	})
	gui.send(t, "/nNlq?/ 漢e\u0301", "literal shortcuts, wide and combining characters")
	check := func(query string, column int) {
		t.Helper()
		waitRealGUI(t, gui.g, gui.loop, "query "+query, func() bool {
			focus := chapterCurrentViewName(gui.g)
			rows, ok := chapterPaneCellRows(gui.g, focus)
			return ok && len(rows) == 1 && textSelectionCaretAt(gui.g, focus, column, 0) &&
				p.SearchState().Query == query && strings.TrimSpace(rows[0]) == strings.TrimSpace("/"+query)
		})
	}
	check("nNlq?/ 漢e\u0301", 12)
	gui.send(t, chapterModalLeft+"\x1b[3~", "delete combined character")
	check("nNlq?/ 漢", 10)
	gui.send(t, "\x1b[H"+chapterModalRight+"\x1b[3~", "delete a character within query")
	check("nlq?/ 漢", 2)
	gui.send(t, "\x1b[F\x7f", "backspace wide character")
	check("nlq?/ ", 7)
	gui.send(t, strings.Repeat("x", 90)+"漢e\u0301", "scroll to end")
	waitRealGUI(t, gui.g, gui.loop, "scrolled field", func() bool {
		focus := chapterCurrentViewName(gui.g)
		return textSelectionCaretAt(gui.g, focus, 79, 0) && strings.HasSuffix(realGUIFrameText(gui.g, focus), "e\u0301")
	})
	focus := realGUIUpdate(t, gui.g, gui.loop, "focus", func() string { return chapterCurrentViewName(gui.g) })
	resizeChapterModalTerminal(t, gui, 8, 7, "minimum", focus)
	waitRealGUI(t, gui.g, gui.loop, "seven field cells", func() bool {
		x, y := gui.g.CurrentView().Cursor()
		rows, ok := chapterPaneCellRows(gui.g, focus)
		return ok && len(rows) == 1 && x < 8 && y == 0 && strings.HasSuffix(strings.TrimSpace(rows[0]), "e\u0301")
	})
	resizeChapterModalTerminal(t, gui, 8, 8, "one extra row", focus)
	resizeChapterModalTerminal(t, gui, 7, 7, "too narrow", "status")
	gui.send(t, "/fox", "ignore entry below minimum")
	if got := realGUIUpdate(t, gui.g, gui.loop, "reader", func() bool { return p.SearchState().Open }); got {
		t.Fatal("search opened in undersized reader")
	}
}

func TestBookSearchExcerptRealGUI(t *testing.T) {
	runChapterModalCases(t, "^TestBookSearchExcerptRealGUI$", func(t *testing.T) {
		root := t.TempDir()
		t.Setenv("XDG_STATE_HOME", root)
		path := filepath.Join(root, "woods.fb2")
		body := "<FictionBook><body><section><title><p>Wood</p></title><p>The second FOX vanished beside a distant road. The long prefix hides the target near the end. a fox b</p><p>e\u0301lan</p></section></body></FictionBook>"
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		p, err := NewAppPresenter(StartupOptions{Path: path})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		gui := startChapterModalGUI(t, p)
		waitRealGUI(t, gui.g, gui.loop, "initial reader", func() bool { return chapterCurrentViewName(gui.g) == "status" })
		gui.send(t, "/fox"+chapterModalEnter, "search")
		waitRealGUI(t, gui.g, gui.loop, "first occurrence", func() bool { return p.SearchState().Preview })
		gui.send(t, "n", "second occurrence")
		focus := realGUIUpdate(t, gui.g, gui.loop, "focus", func() string { return chapterCurrentViewName(gui.g) })
		for _, size := range [][2]int{{32, 12}, {8, 7}, {8, 8}} {
			resizeChapterModalTerminal(t, gui, size[0], size[1], "reflow excerpt", focus)
			waitRealGUI(t, gui.g, gui.loop, "match visible in excerpt", func() bool {
				rows, ok := chapterPaneCellRows(gui.g, focus)
				return ok && len(rows) == 1 && strings.Contains(rows[0], "fox") &&
					chapterModalReverseText(sampleChapterPane(gui.g, focus)) == "fox" &&
					strings.HasPrefix(realGUIFrameText(gui.g, "status"), "Wood")
			})
		}
		gui.send(t, "/e"+chapterModalEnter, "search for part of a grapheme")
		waitRealGUI(t, gui.g, gui.loop, "accented grapheme", func() bool { return p.SearchState().Preview })
		gui.send(t, "N", "wrap to accented e")
		waitRealGUI(t, gui.g, gui.loop, "whole grapheme", func() bool {
			return chapterModalReverseText(sampleChapterPane(gui.g, focus)) == "e\u0301"
		})
		resizeChapterModalTerminal(t, gui, 8, 6, "too short", "status")
	})
}
