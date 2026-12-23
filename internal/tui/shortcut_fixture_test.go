package tui

import "github.com/jroimartin/gocui"

func (r *terminalView) readerKey(ch rune, handler func(*gocui.Gui, *gocui.View) error) func(*gocui.Gui, *gocui.View) error {
	return func(g *gocui.Gui, v *gocui.View) error {
		if modal := r.opener.LibraryAdd; modal != nil {
			_ = r.LibraryInput(EditLibraryText, ch)
			return nil
		}
		if r.libraryScreen != nil {
			r.editLibraryScreen(0, ch, g)
			return nil
		}
		if r.themePicker != nil || r.HelpOpen {
			return nil
		}
		if r.chapterModal != nil {
			if r.chapterModal.Searching {
				return r.Chapter(EditChapterQuery, ch)
			}
			return nil
		}
		if r.opener.Active {
			return nil
		}
		return handler(g, v)
	}
}

func (r *terminalView) withoutNarrationModal(handler func(*gocui.Gui, *gocui.View) error) func(*gocui.Gui, *gocui.View) error {
	return func(g *gocui.Gui, v *gocui.View) error {
		if r.libraryScreen == nil && r.opener.LibraryAdd == nil && (r.narration.Modal() || (v != nil && v.Name() == NarrationDialogView)) {
			return nil
		}
		return handler(g, v)
	}
}

func (r *terminalView) toggleNarrationPause(g *gocui.Gui, _ *gocui.View) error {
	err := r.togglePlaybackPause(r.libraryEvents(g))
	SetLibraryCursor(g, r.libraryScreen)
	return err
}
