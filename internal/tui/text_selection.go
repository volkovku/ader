package tui

import (
	"github.com/jroimartin/gocui"
)

func (r *terminalView) startOrToggleTextSelection(g *gocui.Gui, _ *gocui.View) error {
	if r.Selecting() {
		r.SelectionInput(ToggleSelectionShift, false)
		return nil
	}
	r.notice.Dismiss()
	// A layout toggle can arrive in the same event batch as the selection key.
	// Prepare focus now, but leave overlay and native image composition to the flush.
	if err := r.layoutScreen(g, false); err != nil {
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

func (r *terminalView) copyTextSelection(g *gocui.Gui, _ *gocui.View) error {
	theme := r.activeTheme()
	if r.Reader.CopySelection(writeSystemClipboard, theme) {
		r.cancelBrowserTranslation()
		if err := clearTextCaret(g); err != nil {
			return err
		}
		r.notice.Show(theme, r.post, "Text copied to clipboard")
	}
	return nil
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
	if err := r.routeBinder(g, readerRoute)("", 'b', gocui.ModNone, func(g *gocui.Gui, _ *gocui.View) error {
		if r.BookmarkSelection() {
			return r.drawTextCaret(g)
		}
		return nil
	}); err != nil {
		return err
	}
	return r.readerView.BindSelection(
		r.routeBinder(g, readerRoute),
		r.startOrToggleTextSelection,
		r.SelectionInput,
	)
}
