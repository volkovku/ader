package navigationmenu

import (
	"fmt"
	"strings"

	"ader/internal/tui/navigation"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
)

var entries = [...]struct {
	label    string
	shortcut rune
}{
	Chapters:    {"Chapters", 'c'},
	RecentBooks: {"Recent books", 'r'},
	FileSystem:  {"File System", 'f'},
	Library:     {"Library", 'L'},
	Themes:      {"Themes", 't'},
	Exit:        {"Exit", 'q'},
}

type NavigationMenuView struct {
	navigation.View
	Presenter *NavigationMenuPresenter
}

func (v NavigationMenuView) Draw(g *gocui.Gui, theme ui.Theme) error {
	w, h := g.Size()
	if !Fits(w, h) {
		return nil
	}
	width, height := min(w, 28), min(h, MinHeight+1)
	view, err := ui.DialogPane(g, Pane, "", v.Presenter.message, (w-width)/2, (h-height)/2,
		width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	// Keep the full label and shortcut visible even in the narrowest menu.
	left := min(1, width-MinWidth)
	right := min(1, width-MinWidth-left)
	rowWidth := width - 2 - left - right
	for i, entry := range entries {
		item := Destination(i)
		if item == Exit && height > MinHeight {
			rule := "─"
			if ui.PaneTextWidth(rule) > 1 {
				rule = "-"
			}
			fmt.Fprintln(view, ui.AnsiText(strings.Repeat(rule, width-2), theme.FocusColor))
		}
		label := strings.Repeat(" ", left) + entry.label + strings.Repeat(" ", rowWidth-len(entry.label)-1)
		row := label + string(entry.shortcut) + strings.Repeat(" ", right)
		if item < v.Presenter.first {
			row = ui.AnsiText(row, view.FgColor|gocui.AttrItalic)
		} else if item == v.Presenter.selected {
			row = ui.AnsiText(row, view.FgColor|gocui.AttrReverse)
		} else {
			row = label + ui.AnsiText(string(entry.shortcut), theme.FocusColor)
		}
		fmt.Fprintln(view, row)
	}
	return nil
}

func (v NavigationMenuView) Focus(g *gocui.Gui, theme ui.Theme) error {
	if err := v.Draw(g, theme); err != nil {
		return err
	}
	_, err := g.SetCurrentView(Pane)
	return err
}

func (v NavigationMenuView) Clear(g *gocui.Gui) error { return ui.DeleteDialogPane(g, Pane) }

// BindShortcuts uses the same keys in the reader and in the open menu.
func BindShortcuts(bind ui.Bind, pane string, open func(*gocui.Gui, Destination) error) error {
	for i, entry := range entries {
		destination := Destination(i)
		// The reader handles t and q separately during text selection.
		if pane == "" && (destination == Themes || destination == Exit) {
			continue
		}
		if err := bind(pane, entry.shortcut, gocui.ModNone, func(g *gocui.Gui, _ *gocui.View) error {
			return open(g, destination)
		}); err != nil {
			return err
		}
	}
	return nil
}

func (v NavigationMenuView) Bind(bind ui.Bind, input func(*gocui.Gui, Action) error) error {
	return ui.BindActions(bind, Pane, input, []ui.KeyAction[Action]{
		{Key: gocui.KeyArrowUp, Action: Previous},
		{Key: gocui.KeyArrowDown, Action: Next},
		{Key: gocui.KeyEnter, Action: Choose},
		{Key: gocui.KeyEsc, Action: Dismiss},
	})
}
