package tui

import (
	"context"
	"fmt"
	"strings"

	"ader/internal/library"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

const libraryBookMenuView = "library-book-menu"

type libraryBookDestination struct {
	name  string
	scope library.BookScope
}

type libraryBookMenu struct {
	entryID      library.EntryID
	destinations []libraryBookDestination
	selection    openList
}

func newLibraryBookMenu(entry library.Entry) *libraryBookMenu {
	menu := &libraryBookMenu{entryID: entry.ID}
	seen := make(map[string]bool)
	for _, author := range entry.Metadata.Authors {
		name := strings.Join(strings.Fields(author), " ")
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		menu.destinations = append(menu.destinations, libraryBookDestination{
			name:  name,
			scope: library.BookScopeAuthor,
		})
	}
	series := strings.Join(strings.Fields(entry.Metadata.Series), " ")
	if series != "" {
		menu.destinations = append(menu.destinations, libraryBookDestination{
			name:  series,
			scope: library.BookScopeSeries,
		})
	}
	return menu
}

func (m *libraryBookMenu) move(step int) {
	if m == nil {
		return
	}
	count := len(m.destinations) + 1
	m.selection.selected = max(0, min(m.selection.selected+step, count-1))
}

func (r *reader) bindLibraryBookMenu(g *gocui.Gui) error {
	for _, binding := range []struct {
		key     gocui.Key
		handler func(*gocui.Gui) error
	}{
		{gocui.KeyArrowUp, func(*gocui.Gui) error {
			if s := r.libraryScreen; s != nil && s.bookMenu != nil {
				s.bookMenu.move(-1)
			}
			return nil
		}},
		{gocui.KeyArrowDown, func(*gocui.Gui) error {
			if s := r.libraryScreen; s != nil && s.bookMenu != nil {
				s.bookMenu.move(1)
			}
			return nil
		}},
		{gocui.KeyEnter, func(g *gocui.Gui) error {
			return r.finishLibraryBookMenu(g, true)
		}},
		{gocui.KeyEsc, func(g *gocui.Gui) error {
			return r.finishLibraryBookMenu(g, false)
		}},
	} {
		binding := binding
		if err := g.SetKeybinding(libraryBookMenuView, binding.key, gocui.ModNone, func(g *gocui.Gui, _ *gocui.View) error {
			if r.libraryScreen == nil || r.libraryScreen.bookMenu == nil {
				return nil
			}
			return binding.handler(g)
		}); err != nil {
			return err
		}
	}
	return nil
}

func (r *reader) drawLibraryBookMenu(g *gocui.Gui, theme Theme) error {
	s := r.libraryScreen
	if g == nil {
		return nil
	}
	if s == nil || s.bookMenu == nil {
		return deleteDialogPane(g, libraryBookMenuView)
	}
	menu := s.bookMenu
	w, h := g.Size()
	width := min(48, w)
	height := 3
	if len(menu.destinations) > 0 {
		height = min(h, 4+len(menu.destinations))
	}
	x, y := (w-width)/2, (h-height)/2
	view, err := dialogPane(g, libraryBookMenuView, "[Book actions]", " Enter Select  Esc Cancel ",
		x, y, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	if frame, frameErr := g.View(libraryBookMenuView + "-frame"); frameErr == nil {
		frame.ClipWideUnderlay = true
	}
	view.Editable = false
	columns, rows := view.Size()
	visible := max(0, rows-2)
	if len(menu.destinations) > 0 {
		maxTop := max(0, len(menu.destinations)-visible)
		top := max(0, min(menu.selection.top, maxTop))
		selected := menu.selection.selected - 1
		if selected >= 0 && selected < len(menu.destinations) && visible > 0 {
			if selected < top {
				top = selected
			}
			if selected >= top+visible {
				top = selected - visible + 1
			}
			top = max(0, min(top, maxTop))
		}
		menu.selection.top = top
	} else {
		menu.selection.top = 0
	}
	writeRow := func(text string, selected bool) {
		line := runewidth.Truncate(text, max(0, columns), "…")
		if selected {
			line = highlightOpenRow(runewidth.FillRight(line, max(0, columns)), view.FgColor)
		}
		fmt.Fprintln(view, paneCells(line))
	}
	row := 0
	writeRow(" Open book", menu.selection.selected == 0)
	row++
	if len(menu.destinations) > 0 {
		if row < rows {
			inner := max(0, columns-2)
			fmt.Fprintln(view, paneCells(" "+strings.Repeat("─", inner)+" "))
			row++
		}
		for index := 0; row < rows && index < visible; index++ {
			destinationIndex := menu.selection.top + index
			if destinationIndex >= len(menu.destinations) {
				break
			}
			destination := menu.destinations[destinationIndex]
			label := " Go to " + libraryDisplayText(displayOpenText(destination.name))
			writeRow(label, menu.selection.selected == destinationIndex+1)
			row++
		}
	}
	if _, err := g.SetCurrentView(libraryBookMenuView); err != nil {
		return err
	}
	g.Cursor = false
	return nil
}

func (r *reader) finishLibraryBookMenu(g *gocui.Gui, apply bool) error {
	s := r.libraryScreen
	if s == nil || s.bookMenu == nil {
		return nil
	}
	menu := s.bookMenu
	s.bookMenu = nil
	if g != nil {
		g.Cursor = false
		if err := deleteDialogPane(g, libraryBookMenuView); err != nil {
			return err
		}
		if _, err := g.SetCurrentView(librarySearchView); err != nil && err != gocui.ErrUnknownView {
			return err
		}
		g.Cursor = !s.resultsFocused
	}
	if !apply {
		return nil
	}
	selected := menu.selection.selected
	if selected == 0 {
		return r.openLibraryBook(context.Background(), g, menu.entryID)
	}
	index := selected - 1
	if index < 0 || index >= len(menu.destinations) {
		return nil
	}
	destination := menu.destinations[index]
	s.enterGroup(destination.name, destination.scope, libraryEnqueue(g))
	return nil
}

func (r *reader) openLibraryBook(ctx context.Context, g *gocui.Gui, id library.EntryID) error {
	s := r.libraryScreen
	if s == nil || s.source == nil {
		return nil
	}
	opened, location, err := s.source.OpenWithLocation(ctx, id)
	if err != nil {
		s.openErr = err
		return nil
	}
	if err := r.useBook(location, opened); err != nil {
		s.openErr = err
		return nil
	}
	if err := r.closeLibraryScreen(g); err != nil {
		return err
	}
	if g == nil {
		r.opener.active = false
		r.opener.stopFileScroll()
		r.opener.cancelLibraryAdd()
		return nil
	}
	return r.closeBookDialog(g)
}
