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
	Selection    ui.OpenList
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
	count := len(m.Destinations) + 1
	m.Selection.Selected = max(0, min(m.Selection.Selected+step, count-1))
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
	visible := max(0, rows-2)
	if len(menu.Destinations) > 0 {
		maxTop := max(0, len(menu.Destinations)-visible)
		top := max(0, min(menu.Selection.Top, maxTop))
		selected := menu.Selection.Selected - 1
		if selected >= 0 && selected < len(menu.Destinations) && visible > 0 {
			if selected < top {
				top = selected
			}
			if selected >= top+visible {
				top = selected - visible + 1
			}
			top = max(0, min(top, maxTop))
		}
		menu.Selection.Top = top
	} else {
		menu.Selection.Top = 0
	}
	viewport := ui.VerticalViewport{Rows: visible, Top: menu.Selection.Top, Count: len(menu.Destinations)}
	view, err := ui.DialogPane(g, LibraryBookMenuPane, "[Book actions]", viewport.Footer(" Enter Select  Esc Cancel ", columns),
		x, y, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	if frame, frameErr := g.View(LibraryBookMenuPane + "-frame"); frameErr == nil {
		frame.ClipWideUnderlay = true
	}
	view.Editable = false
	writeRow := func(text string, selected bool) {
		line := runewidth.Truncate(text, max(0, columns), "…")
		if selected {
			line = bookdialog.HighlightOpenRow(runewidth.FillRight(line, max(0, columns)), view.FgColor)
		}
		fmt.Fprintln(view, ui.PaneCells(line))
	}
	row := 0
	writeRow(" "+menu.ActionLabel(0), menu.Selection.Selected == 0)
	row++
	if len(menu.Destinations) > 0 {
		if row < rows {
			inner := max(0, columns-2)
			fmt.Fprintln(view, ui.PaneCells(" "+strings.Repeat("─", inner)+" "))
			row++
		}
		for index := 0; row < rows && index < visible; index++ {
			destinationIndex := menu.Selection.Top + index
			if destinationIndex >= len(menu.Destinations) {
				break
			}
			label := " " + registration.LibraryDisplayText(bookdialog.DisplayOpenText(menu.ActionLabel(destinationIndex+1)))
			writeRow(label, menu.Selection.Selected == destinationIndex+1)
			row++
		}
	}
	if diagnostic != "" {
		for row < rows {
			fmt.Fprintln(view, " ")
			row++
		}
		writeRow(" "+diagnostic, false)
	}
	if _, err := g.SetCurrentView(LibraryBookMenuPane); err != nil {
		return err
	}
	g.Cursor = false
	return nil
}
