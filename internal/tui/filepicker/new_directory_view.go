package filepicker

import (
	"fmt"
	"strings"

	"ader/internal/tui/navigation"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
)

const NewDirectoryPane = "new-directory"

type NewDirectoryView struct {
	navigation.View
	Presenter *NewDirectoryPresenter
}

func (v NewDirectoryView) Bind(bind ui.Bind, input func(*gocui.Gui, DirectoryAction) error) error {
	return ui.BindActions(bind, NewDirectoryPane, input, []ui.KeyAction[DirectoryAction]{
		{Key: gocui.KeyEsc, Action: CancelDirectory},
		{Key: gocui.KeyEnter, Action: ConfirmDirectory},
		{Key: gocui.KeyArrowLeft, Action: DirectoryLeft},
		{Key: gocui.KeyArrowRight, Action: DirectoryRight},
		{Key: gocui.KeyHome, Action: DirectoryStart},
		{Key: gocui.KeyEnd, Action: DirectoryEnd},
		{Key: gocui.KeyBackspace, Action: DirectoryBackspace},
		{Key: gocui.KeyBackspace2, Action: DirectoryBackspace},
		{Key: gocui.KeyDelete, Action: DirectoryDelete},
	})
}

func (v NewDirectoryView) Draw(g *gocui.Gui, theme ui.Theme) error {
	w, h := g.Size()
	width := min(w, 48)
	title, footer := "[New directory]", " Enter Create  Esc Cancel "
	if width < len(footer)+2 {
		footer = "Enter Esc"
	}
	if width < len(title)+2 {
		title = "[New dir]"
	}
	if width < 11 {
		title, footer = "[New]", " ↵ Esc"
		if ui.PaneTextWidth(footer) > width-2 {
			footer = "↵ Esc"
		}
	}
	pane, err := ui.DialogPane(g, NewDirectoryPane, title, footer,
		(w-width)/2, (h-5)/2, width, 5, theme.FooterText, theme.FooterBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	if frame, err := g.View(NewDirectoryPane + "-frame"); err == nil {
		frame.ClipWideUnderlay = true
	}
	if _, err := g.SetCurrentView(NewDirectoryPane); err != nil {
		return err
	}
	pane.Editable = true
	pane.Editor = gocui.EditorFunc(func(_ *gocui.View, key gocui.Key, ch rune, mod gocui.Modifier) {
		if key == gocui.KeySpace {
			ch = ' '
		}
		if mod == gocui.ModNone && ch != 0 {
			v.Presenter.Input(EditDirectory, ch)
		}
	})
	value, cursor := ui.VisibleField(v.Presenter.Name, v.Presenter.Caret, width-4)
	padding := strings.Repeat(" ", width-4-ui.PaneTextWidth(value))
	bg := ui.InputBackground(theme.FooterText, theme.FooterBackground)
	fmt.Fprintf(pane, " \n \x1b[48;5;%dm%s%s\x1b[0m ", bg-1, ui.PaneCells(value), padding)
	if message := v.Presenter.Error; message != "" && ui.PaneTextWidth(message)+6 > w {
		hint := compactDirectoryError(message)
		if len(hint) < width-2 {
			hint = " " + hint
		}
		fmt.Fprint(pane, "\n", hint)
	}
	g.Cursor = true
	return pane.SetCursor(cursor+1, 1)
}

func compactDirectoryError(message string) string {
	switch message {
	case "Directory already exists":
		return "Exists"
	case "Name already in use":
		return "In use"
	case "Invalid directory name":
		return "Name?"
	case "Directory name too long":
		return "Long"
	case "Parent directory missing":
		return "Gone"
	case "Permission denied", "Read-only filesystem":
		return "Denied"
	case "No space left":
		return "Full"
	default:
		return "Failed"
	}
}
