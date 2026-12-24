package libraryui

import (
	"ader/internal/library"
	"ader/internal/tui/bookdialog"
	"ader/internal/tui/libraryui/registration"
	"ader/internal/tui/navigation"
	"ader/internal/tui/ui"
	"fmt"
	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
	"strings"
)

const LibraryBookMenuPane = "library-book-menu"

type LibraryBookDestination struct {
	Name  string
	Scope library.BookScope
}

type LibraryBookMenuPresenter struct {
	OpenErr error
	screenLifecycle
	EntryID      library.EntryID
	Destinations []LibraryBookDestination
	ui.Menu
}

func NewLibraryBookMenu(entry library.Entry) *LibraryBookMenuPresenter {
	menu := &LibraryBookMenuPresenter{EntryID: entry.ID}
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
		menu.Destinations = append(menu.Destinations, LibraryBookDestination{
			Name:  name,
			Scope: library.BookScopeAuthor,
		})
	}
	series := strings.Join(strings.Fields(entry.Metadata.Series), " ")
	if series != "" {
		menu.Destinations = append(menu.Destinations, LibraryBookDestination{
			Name:  series,
			Scope: library.BookScopeSeries,
		})
	}
	menu.Fixed = 1
	menu.Items = append(menu.Items, ui.MenuItem{Label: menu.ActionLabel(0)})
	for i := range menu.Destinations {
		label := registration.LibraryDisplayText(bookdialog.DisplayOpenText(menu.ActionLabel(i + 1)))
		menu.Items = append(menu.Items, ui.MenuItem{Label: label})
	}
	return menu
}

func (m *LibraryBookMenuPresenter) ActionLabel(index int) string {
	if index == 0 {
		return "Open book"
	}
	if index > 0 && index <= len(m.Destinations) {
		return "Go to " + m.Destinations[index-1].Name
	}
	return ""
}

func (m *LibraryBookMenuPresenter) Move(step int) {
	if m == nil {
		return
	}
	m.Menu.Move(step)
}

type LibraryBookMenuView struct {
	navigation.View
}

func (v LibraryBookMenuView) Draw(g *gocui.Gui, theme ui.Theme, s *LibrarySearchPresenter) error {
	if g == nil {
		return nil
	}
	if s == nil || s.BookMenu == nil {
		return ui.DeleteDialogPane(g, LibraryBookMenuPane)
	}
	menu := s.BookMenu
	w, h := g.Size()
	if w < LibraryScreenMinWidth || h < LibraryScreenMinHeight {
		return nil
	}
	width := min(48, w)
	height := 3
	if len(menu.Destinations) > 0 {
		height = min(h, 4+len(menu.Destinations))
	}
	diagnostic := ""
	if menu.OpenErr != nil {
		diagnostic = bookdialog.DisplayOpenText(menu.OpenErr.Error())
		width = min(w, max(width, min(88, runewidth.StringWidth(diagnostic)+3)))
		height = min(h, height+1)
	}
	x, y := (w-width)/2, (h-height)/2
	columns, rows := width-2, height-2
	if diagnostic != "" {
		rows--
	}
	layout := ui.MenuLayout{Left: 1}
	if len(menu.Destinations) > 0 {
		layout.DividerAfter = 1
		layout.DividerPadding = 1
	}
	viewport := menu.Fit(max(0, rows-2))
	view, err := ui.DialogPane(g, LibraryBookMenuPane, "[Book actions]", viewport.Footer(" Enter Select  Esc Cancel ", columns),
		x, y, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	if frame, frameErr := g.View(LibraryBookMenuPane + "-frame"); frameErr == nil {
		frame.ClipWideUnderlay = true
	}
	view.Editable = false
	menu.Draw(view, layout, viewport, theme.FocusColor)
	if diagnostic != "" {
		fmt.Fprintln(view, ui.PaneCells(ui.TruncatePaneText(" "+diagnostic, columns, "…")))
	}
	if _, err := g.SetCurrentView(LibraryBookMenuPane); err != nil {
		return err
	}
	g.Cursor = false
	return nil
}
