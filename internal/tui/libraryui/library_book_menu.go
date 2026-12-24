package libraryui

import (
	"ader/internal/library"
	"ader/internal/tui/bookdialog"
	"ader/internal/tui/libraryui/registration"
	"ader/internal/tui/navigation"
	"ader/internal/tui/ui"
	"errors"
	"fmt"
	"github.com/jroimartin/gocui"
	"os"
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
	entry        library.Entry
	source       LibraryScreenSource
	Destinations []LibraryBookDestination
	ui.Menu
}

func NewLibraryBookMenu(entry library.Entry) *LibraryBookMenuPresenter {
	menu := &LibraryBookMenuPresenter{EntryID: entry.ID, entry: entry}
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
	menu.Fixed = 2
	menu.Items = append(menu.Items, ui.MenuItem{Label: menu.ActionLabel(0)}, ui.MenuItem{Label: menu.ActionLabel(1)})
	for i := range menu.Destinations {
		label := registration.LibraryDisplayText(bookdialog.DisplayOpenText(menu.ActionLabel(i + 2)))
		menu.Items = append(menu.Items, ui.MenuItem{Label: label})
	}
	return menu
}

func (m *LibraryBookMenuPresenter) ActionLabel(index int) string {
	if index == 0 {
		return "Open book"
	}
	if index == 1 {
		return "Export"
	}
	if index >= 2 && index < 2+len(m.Destinations) {
		return "Go to " + m.Destinations[index-2].Name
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
	height := 5
	if len(menu.Destinations) > 0 {
		height = min(h, 6+len(menu.Destinations))
	}
	title := "[Book actions]"
	diagnostic := ""
	if menu.OpenErr != nil {
		diagnostic = bookdialog.DisplayOpenText(menu.OpenErr.Error())
		if height == h && len(menu.Destinations) > 0 {
			title = "[Open err]"
			if errors.Is(menu.OpenErr, os.ErrNotExist) {
				title = "[Missing]"
			}
			diagnostic = ""
		}
		if diagnostic != "" {
			height = min(h, height+1)
		}
	}
	x, y := (w-width)/2, (h-height)/2
	columns, rows := width-2, height-2
	if diagnostic != "" {
		rows--
	}
	layout := ui.MenuLayout{Left: 1, DividerAfter: 1, DividerPadding: 1}
	if len(menu.Destinations) > 0 {
		layout.SecondDividerAfter = 2
	}
	viewport := menu.Fit(max(0, rows-4))
	footer := " Enter Select  Esc Cancel "
	if columns < 26 {
		footer = "Enter Esc"
	}
	view, err := ui.DialogPane(g, LibraryBookMenuPane, title, viewport.Footer(footer, columns),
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
