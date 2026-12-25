package booksearch

import (
	"fmt"
	"strings"

	"ader/internal/tui/navigation"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
)

const Pane = "book-search"

func Fits(width, height int) bool {
	return width >= 8 && height >= 7
}

type SearchView struct {
	navigation.View
	Presenter *SearchPresenter
}

func (v SearchView) Bind(bind ui.Bind, input func(Action, rune)) error {
	return ui.BindActions(bind, Pane, func(_ *gocui.Gui, action Action) error {
		input(action, 0)
		return nil
	}, []ui.KeyAction[Action]{
		{Key: gocui.KeyEsc, Action: DismissSearch},
		{Key: gocui.KeyEnter, Action: SubmitSearch},
		{Key: gocui.KeyBackspace, Action: DeleteSearchCharacter},
		{Key: gocui.KeyBackspace2, Action: DeleteSearchCharacter},
		{Key: gocui.KeyDelete, Action: SearchDelete},
		{Key: gocui.KeyArrowLeft, Action: SearchLeft},
		{Key: gocui.KeyArrowRight, Action: SearchRight},
		{Key: gocui.KeyHome, Action: SearchHome},
		{Key: gocui.KeyEnd, Action: SearchEnd},
	})
}

func (v SearchView) Draw(g *gocui.Gui, theme ui.Theme) error {
	width, height := g.Size()
	status, err := g.View("status")
	if err != nil {
		return err
	}
	field, err := g.SetView(Pane, -1, height-2, width, height)
	if err != nil && err != gocui.ErrUnknownView {
		return err
	}
	field.Frame = false
	field.FgColor, field.BgColor = theme.QuotationColor, theme.Background
	field.Clear()
	field.Editable = true
	field.Editor = gocui.EditorFunc(func(_ *gocui.View, key gocui.Key, ch rune, mod gocui.Modifier) {
		if key == gocui.KeySpace {
			ch = ' '
		}
		if mod == gocui.ModNone && ch != 0 {
			if v.Presenter.State().Preview {
				switch ch {
				case 'n':
					v.Presenter.Input(NextMatch, 0)
				case 'N':
					v.Presenter.Input(PreviousMatch, 0)
				case '/':
					v.Presenter.Input(NewSearch, 0)
				}
				return
			}
			v.Presenter.Input(EditSearchQuery, ch)
		}
	})
	if _, err := g.SetCurrentView(Pane); err != nil {
		return err
	}
	s := v.Presenter
	state := s.State()
	showCounter := state.Preview
	title, hints := "Search book", []string{"Enter Preview  Esc Cancel", "Enter Esc"}
	if state.Submitted {
		title, hints = "Searching…", []string{"Esc Cancel", "Esc"}
	} else if state.Message != "" {
		title = state.Message
		if state.Preview {
			hints = []string{"Esc Cancel", "Esc"}
			if width < ui.PaneTextWidth(title) {
				title = "Enter Retry"
				if width < len(title) {
					title = "Retry"
				}
			}
		}
	} else if state.Preview {
		title, hints = state.Chapter, []string{"n/N Next/Prev  / Search  Enter Jump  Esc Cancel", "n/N  /  Enter  Esc", "n/N"}
		// Keep fixed columns aligned when the terminal combines marks.
		// Prefer the original title if escaped marks would clip it.
		display := ui.DisplayText(ui.SanitizeText(title))
		if ui.PaneTextWidth(display) <= width {
			title = display
		} else {
			// A raw combining mark can shift a fixed suffix in the terminal.
			showCounter = false
			hints = nil
		}
	} else if width < len(title) {
		title = "Search"
	}
	status.Clear()
	title = ui.TruncatePaneText(ui.SanitizeText(title), width, "")
	remaining := width - ui.PaneTextWidth(title)
	counter := ""
	if showCounter {
		count := fmt.Sprintf("[%d/%d]", state.Number, state.Total)
		if remaining > len(count) {
			counter = count
			remaining -= len(counter)
		}
	}
	for _, hint := range hints {
		gap := remaining - len(hint)
		if counter != "" {
			gap--
		}
		if gap > 0 {
			title += strings.Repeat(" ", gap) + hint
			remaining -= gap + len(hint)
			break
		}
	}
	if counter != "" {
		title += strings.Repeat(" ", remaining) + counter
	}
	fmt.Fprint(status, ui.PaneCells(title))
	g.Cursor = !state.Submitted && !state.Preview
	if state.Preview {
		before, selected, after := s.visibleExcerpt(width)
		fmt.Fprint(field, ui.PaneCells(before), ui.AnsiText(ui.PaneCells(selected), theme.QuotationColor|gocui.AttrReverse), ui.PaneCells(after))
		return nil
	}
	value, cursor := ui.VisibleField(state.Query, state.Caret, width-1)
	fmt.Fprint(field, "/", ui.PaneCells(value))
	return field.SetCursor(cursor+1, 0)
}

func (v SearchView) Clear(g *gocui.Gui) error {
	g.Cursor = false
	if err := g.DeleteView(Pane); err != gocui.ErrUnknownView {
		return err
	}
	return nil
}
