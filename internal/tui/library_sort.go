package tui

import (
	"fmt"

	"ader/internal/library"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

const (
	librarySortView     = "library-sort"
	libraryDefaultOrder = library.BookOrderAuthor
)

type librarySortMenu struct {
	selected library.BookOrder
}

var librarySortOptions = [...]string{
	"Author",
	"Series",
	"Title",
}

func (s *libraryScreen) applySortOrder(order library.BookOrder, enqueue func(func())) {
	if s == nil || order == s.order {
		return
	}
	keep := library.EntryID{}
	if entry, ok := s.selectedBook(); ok {
		keep = entry.ID
	}
	s.order = order
	s.requestSearch(0, keep, enqueue)
}

func (s *libraryScreen) moveSort(step int) {
	if s == nil || s.sortMenu == nil {
		return
	}
	selected := s.sortMenu.selected
	if selected < library.BookOrderAuthor || selected > library.BookOrderTitle {
		selected = libraryDefaultOrder
	}
	index := int(selected) - int(library.BookOrderAuthor) + step
	index = max(0, min(index, len(librarySortOptions)-1))
	s.sortMenu.selected = library.BookOrderAuthor + library.BookOrder(index)
}

func (r *reader) librarySortShortcut(g *gocui.Gui) error {
	s := r.libraryScreen
	if s == nil || s.sortMenu != nil {
		return nil
	}
	if s.group == nil && (!s.resultsFocused || !s.bookMode()) {
		r.editLibraryScreen(0, 's', g)
		return nil
	}
	if !s.bookMode() || s.resultCount() == 0 {
		return nil
	}
	selected := s.order
	if selected < library.BookOrderAuthor || selected > library.BookOrderTitle {
		selected = libraryDefaultOrder
	}
	s.sortMenu = &librarySortMenu{selected: selected}
	if g == nil {
		return nil
	}
	g.Cursor = false
	if err := r.drawLibrarySort(g, r.activeTheme()); err != nil {
		s.sortMenu = nil
		_ = deleteDialogPane(g, librarySortView)
		return err
	}
	return nil
}

func (r *reader) librarySearchShortcut(g *gocui.Gui) error {
	s := r.libraryScreen
	if s == nil || s.sortMenu != nil {
		return nil
	}
	if s.group != nil {
		s.closeGroup()
		if g != nil {
			g.Cursor = s.group == nil && !s.resultsFocused && s.sortMenu == nil
		}
		return nil
	}
	if s.resultsFocused && s.bookMode() {
		s.resultsFocused = false
		if g != nil {
			g.Cursor = true
		}
		return nil
	}
	r.editLibraryScreen(0, '/', g)
	return nil
}

func (r *reader) bindLibrarySort(g *gocui.Gui) error {
	if err := g.SetKeybinding(librarySearchView, 's', gocui.ModNone, func(g *gocui.Gui, _ *gocui.View) error {
		return r.librarySortShortcut(g)
	}); err != nil {
		return err
	}
	if err := g.SetKeybinding(librarySearchView, '/', gocui.ModNone, func(g *gocui.Gui, _ *gocui.View) error {
		return r.librarySearchShortcut(g)
	}); err != nil {
		return err
	}
	for _, binding := range []struct {
		key     gocui.Key
		handler func(*gocui.Gui) error
	}{
		{gocui.KeyArrowUp, func(*gocui.Gui) error {
			if s := r.libraryScreen; s != nil && s.sortMenu != nil {
				s.moveSort(-1)
			}
			return nil
		}},
		{gocui.KeyArrowDown, func(*gocui.Gui) error {
			if s := r.libraryScreen; s != nil && s.sortMenu != nil {
				s.moveSort(1)
			}
			return nil
		}},
		{gocui.KeyEnter, func(g *gocui.Gui) error {
			return r.closeLibrarySort(g, true)
		}},
		{gocui.KeyEsc, func(g *gocui.Gui) error {
			return r.closeLibrarySort(g, false)
		}},
	} {
		binding := binding
		if err := g.SetKeybinding(librarySortView, binding.key, gocui.ModNone, func(g *gocui.Gui, _ *gocui.View) error {
			if r.libraryScreen == nil || r.libraryScreen.sortMenu == nil {
				return nil
			}
			return binding.handler(g)
		}); err != nil {
			return err
		}
	}
	return nil
}

func (r *reader) closeLibrarySort(g *gocui.Gui, apply bool) error {
	s := r.libraryScreen
	if s == nil || s.sortMenu == nil {
		return nil
	}
	menu := s.sortMenu
	s.sortMenu = nil
	if g != nil {
		g.Cursor = false
		if err := deleteDialogPane(g, librarySortView); err != nil {
			return err
		}
		if _, err := g.SetCurrentView(librarySearchView); err != nil && err != gocui.ErrUnknownView {
			return err
		}
	}
	if apply && menu.selected != s.order {
		s.applySortOrder(menu.selected, libraryEnqueue(g))
	}
	if g != nil {
		g.Cursor = s.group == nil && !s.resultsFocused && s.sortMenu == nil
	}
	return nil
}

func (r *reader) drawLibrarySort(g *gocui.Gui, theme Theme) error {
	s := r.libraryScreen
	if g == nil {
		return nil
	}
	if s == nil || s.sortMenu == nil {
		return deleteDialogPane(g, librarySortView)
	}
	w, h := g.Size()
	width := min(34, w)
	height := 5
	x, y := (w-width)/2, (h-height)/2
	footer := " Enter Apply  Esc Cancel "
	if width-2 < runewidth.StringWidth(footer) {
		footer = " Enter Esc"
	}
	view, err := dialogPane(g, librarySortView, "[Sort by]", footer,
		x, y, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	if frame, frameErr := g.View(librarySortView + "-frame"); frameErr == nil {
		frame.ClipWideUnderlay = true
	}
	view.Editable = false
	columns, rows := view.Size()
	selected := int(s.sortMenu.selected) - int(library.BookOrderAuthor)
	if selected < 0 || selected >= len(librarySortOptions) {
		selected = 0
	}
	for index, option := range librarySortOptions {
		if index >= rows {
			break
		}
		label := runewidth.Truncate(" "+option, max(0, columns), "…")
		if index == selected {
			label = highlightOpenRow(runewidth.FillRight(label, max(0, columns)), view.FgColor)
		}
		fmt.Fprintln(view, paneCells(label))
	}
	if _, err := g.SetCurrentView(librarySortView); err != nil {
		return err
	}
	g.Cursor = false
	return nil
}
