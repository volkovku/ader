package tui

import (
	"github.com/jroimartin/gocui"
)

func (r *terminalView) startTextSelection(g *gocui.Gui, _ *gocui.View) error {
	if r.Selecting() {
		return nil
	}
	// A layout toggle can arrive in the same event batch as the selection key.
	if err := r.layout(g); err != nil {
		return err
	}
	r.SelectionInput(StartSelection, false)
	// Focus now so a Shift-arrow queued in the same event batch reaches the page.
	return r.drawTextCaret(g)
}

func (r *terminalView) stopTextSelection(g *gocui.Gui, _ *gocui.View) error {
	if !r.Selecting() {
		return nil
	}
	r.SelectionInput(EndSelection, false)
	return clearTextCaret(g)
}

func clearTextCaret(g *gocui.Gui) error {
	g.Cursor = false
	_, err := g.SetCurrentView("status")
	return err
}

func (r *terminalView) drawTextCaret(g *gocui.Gui) error {
	return r.readerView.DrawTextCaret(g, &r.Reader)
}

func (r *terminalView) bindTextSelection(g *gocui.Gui) error {
	return r.readerView.BindSelection(
		r.routeBinder(g, readerRoute),
		r.startTextSelection,
		r.stopTextSelection,
		r.SelectionInput,
	)
}
