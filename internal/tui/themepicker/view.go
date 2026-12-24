package themepicker

import (
	"fmt"

	"ader/internal/tui/bookdialog"
	"ader/internal/tui/navigation"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

type ThemePickerView struct {
	navigation.View
}

func (v ThemePickerView) Draw(g *gocui.Gui, theme ui.Theme, list *ThemePickerPresenter) error {
	if list == nil {
		return nil
	}
	w, h := g.Size()
	width, height := min(38, w), min(len(ui.Themes)+4, h)
	x, y := (w-width)/2, (h-height)/2
	title := "[Themes]"
	if list.SaveFailed {
		title += " Unable to save theme"
	}
	rows, labelWidth := height-4, width-4
	list.Top = min(list.Top, list.Selected, len(ui.Themes)-rows)
	list.Top = max(list.Top, list.Selected-rows+1)
	viewport := ui.VerticalViewport{Rows: rows, Top: list.Top, Count: len(ui.Themes)}
	view, err := ui.DialogPane(g, ThemePickerPane, title, viewport.Footer(" Enter Apply  Esc Cancel ", width-2),
		x, y, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	if _, err := g.SetCurrentView(ThemePickerPane); err != nil {
		return err
	}

	fmt.Fprintln(view, " ")
	for i := list.Top; i < list.Top+rows; i++ {
		label := runewidth.Truncate(ui.Themes[i].Name, labelWidth, "…")
		if i == list.Selected {
			label = bookdialog.HighlightOpenRow(runewidth.FillRight(label, labelWidth), view.FgColor)
		}
		fmt.Fprintln(view, " "+label)
	}
	return nil
}

func (v ThemePickerView) Bind(bind ui.Bind, input func(*gocui.Gui, ThemeAction) error) error {
	return ui.BindActions(bind, ThemePickerPane, input, []ui.KeyAction[ThemeAction]{
		{Key: gocui.KeyArrowUp, Action: PreviousTheme},
		{Key: gocui.KeyArrowDown, Action: NextTheme},
		{Key: gocui.KeyEnter, Action: ConfirmTheme},
		{Key: gocui.KeyEsc, Action: DismissThemes},
	})
}
