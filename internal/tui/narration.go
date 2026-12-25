package tui

import (
	narr "ader/internal/tui/narration"
	"github.com/jroimartin/gocui"
)

type narration = narr.NarrationPresenter
type narrationJob = narr.Job
type narrationDownload = narr.Download

const NarrationDialogView = narr.NarrationDialogView

var NarrationSentences = narr.NarrationSentences
var NarrationPhrase = narr.NarrationPhrase

func (r *AppPresenter) togglePlaybackPause(enqueue func(func())) error {
	if r.libraryScreen != nil || r.opener.LibraryAdd != nil {
		return r.libraryInput(EditLibraryText, ' ', enqueue)
	}
	if r.bookmarkModal != nil {
		return nil
	}
	if r.chapterModal != nil {
		if !r.HelpOpen && !r.narration.Modal() {
			return r.Chapter(EditChapterQuery, ' ')
		}
		return nil
	}
	if r.opener.Active {
		return nil
	}
	if !r.HelpOpen && r.themePicker == nil {
		r.narration.TogglePause()
	}
	return nil
}

func (r *AppPresenter) narrationPreviewEligible() bool {
	return r.bookSearch() == nil && r.navigationMenu() == nil && r.bookmarkModal == nil && r.chapterModal == nil && !r.opener.Active && r.opener.LibraryAdd == nil &&
		r.libraryScreen == nil && r.themePicker == nil && r.translationModal == nil && !r.HelpOpen && !r.narration.Modal()
}

func (r *terminalView) bindNarrationDialog(g *gocui.Gui) error {
	return (narr.NarrationView{}).Bind(r.routeBinder(g, NarrationDialogView), r.NarrationInput)
}

func (r *terminalView) drawNarrationDialog(g *gocui.Gui, theme Theme) error {
	return (narr.NarrationView{}).Draw(g, theme, &r.narration)
}
