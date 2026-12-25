package favorites

import (
	"fmt"

	"ader/internal/tui/navigation"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
)

type FavoriteRemovePresenter struct {
	Path string
}

func (p *FavoriteRemovePresenter) Enter()   {}
func (p *FavoriteRemovePresenter) Suspend() {}
func (p *FavoriteRemovePresenter) Resume()  {}
func (p *FavoriteRemovePresenter) Exit()    {}

type FavoriteRemoveView struct {
	navigation.View
	Presenter *FavoriteRemovePresenter
}

func (v FavoriteRemoveView) Bind(bind ui.Bind, input func(*gocui.Gui, Action) error) error {
	return ui.BindActions(bind, RemovePane, input, []ui.KeyAction[Action]{
		{Key: gocui.KeyEsc, Action: CancelRemove},
		{Key: 'n', Action: CancelRemove},
		{Key: 'y', Action: ConfirmRemove},
	})
}

func (v FavoriteRemoveView) Draw(g *gocui.Gui, theme ui.Theme) error {
	w, h := g.Size()
	width, height := min(w, 54), 5
	title, footer := "[Remove favorite?]", " y Remove  n / Esc Cancel "
	if width < 28 {
		footer = "y n Esc"
	}
	if width < 20 {
		title, footer, height = "", " Esc ", 7
	}
	view, err := ui.DialogPane(g, RemovePane, title, footer, (w-width)/2, (h-height)/2, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	if frame, err := g.View(RemovePane + "-frame"); err == nil {
		frame.ClipWideUnderlay = true
	}
	if title == "" {
		fmt.Fprintln(view, "Remove")
		if width < 11 {
			fmt.Fprintln(view, "fav?")
		} else {
			fmt.Fprintln(view, "favorite?")
		}
	} else {
		fmt.Fprintln(view, " ")
	}
	label := pathLabel(v.Presenter.Path, width-4)
	fmt.Fprintln(view, " "+ui.PaneCells(label))
	if height == 7 {
		fmt.Fprint(view, "\ny / n")
	}
	g.Cursor = false
	_, err = g.SetCurrentView(RemovePane)
	return err
}
