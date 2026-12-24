package bookmarks

import (
	"fmt"

	"ader/internal/history"
	"ader/internal/tui/navigation"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
)

const DeletePane = "bookmark-delete"

type DeleteAction uint8

const (
	CancelDelete DeleteAction = iota
	ConfirmDelete
)

type BookmarkDeletePresenter struct {
	Range history.Bookmark
	Label string
}

func (d *BookmarkDeletePresenter) Enter()   {}
func (d *BookmarkDeletePresenter) Suspend() {}
func (d *BookmarkDeletePresenter) Resume()  {}
func (d *BookmarkDeletePresenter) Exit()    {}

type BookmarkDeleteView struct {
	navigation.View
	Presenter *BookmarkDeletePresenter
}

func (v BookmarkDeleteView) Bind(bind ui.Bind, input func(*gocui.Gui, DeleteAction) error) error {
	return ui.BindActions(bind, DeletePane, input, []ui.KeyAction[DeleteAction]{
		{Key: 'y', Action: ConfirmDelete},
		{Key: 'n', Action: CancelDelete},
		{Key: gocui.KeyEsc, Action: CancelDelete},
	})
}

func (v BookmarkDeleteView) Draw(g *gocui.Gui, theme ui.Theme) error {
	w, h := g.Size()
	width, height := min(w, 54), 5
	columns := width - 2
	title, footer := "[Delete bookmark?]", " y Delete  n / Esc Cancel "
	if columns < len(footer) {
		footer = " y / n / Esc "
	}
	if columns < len(title) {
		title = ""
		if columns < len(footer) {
			footer, height = " Esc ", 6
		}
		if columns < len("bookmark?") {
			height = 7
		}
	}
	view, err := ui.DialogPane(g, DeletePane, title, footer,
		(w-width)/2, (h-height)/2, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	if frame, err := g.View(DeletePane + "-frame"); err == nil {
		frame.ClipWideUnderlay = true
	}
	view.Editable = false
	if title == "" {
		fmt.Fprintln(view, "Delete")
		if height == 7 {
			fmt.Fprintln(view, "book-\nmark?")
		} else {
			fmt.Fprintln(view, "bookmark?")
		}
	} else {
		fmt.Fprintln(view, " ")
	}
	margin := ""
	if columns >= len("bookmark?") {
		margin = " "
	}
	label := ui.TruncatePaneText(v.Presenter.Label, columns-2*len(margin), "…")
	fmt.Fprintln(view, margin+ui.PaneCells(label))
	if height > 5 {
		fmt.Fprint(view, "y / n")
	}
	g.Cursor = false
	_, err = g.SetCurrentView(DeletePane)
	return err
}

func (v BookmarkDeleteView) Clear(g *gocui.Gui) error {
	return ui.DeleteDialogPane(g, DeletePane)
}
