package tui

import (
	"strings"
	"unicode/utf8"

	"ader/internal/tui/translation"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
)

const translationSelectionLimit = 5_000

func (r *terminalView) openTranslation(g *gocui.Gui, _ *gocui.View) error {
	route := r.stack.Top()
	if r.translate == nil || route == nil || route.Name != readerRoute || !r.Selecting() {
		return nil
	}
	text := r.Reader.SelectionText(r.activeTheme())
	if strings.TrimSpace(text) == "" {
		return nil
	}
	w, h := g.Size()
	if w < translation.MinWidth {
		r.Reader.SetSelectionDiagnostic("Widen terminal")
		return nil
	}
	if h < translation.MinHeight {
		r.Reader.SetSelectionDiagnostic("Increase terminal height")
		return nil
	}
	if utf8.RuneCountInString(text) > translationSelectionLimit {
		r.Reader.SetSelectionDiagnostic("Shorten selection to 5,000 characters · Esc Cancel")
		return nil
	}
	r.Reader.SetSelectionDiagnostic("")
	r.translationModal = translation.NewPresenter(text, r.translate, r.post)
	r.pushRoute(translation.TranslationPane, r.translationModal)
	return nil
}

func (r *terminalView) closeTranslation(g *gocui.Gui, _ *gocui.View) error {
	r.dismissTranslation()
	return ui.DeleteDialogPane(g, translation.TranslationPane)
}

func (r *AppPresenter) dismissTranslation() {
	r.translationModal = nil
	r.popRoute(translation.TranslationPane)
}

func (r *terminalView) bindTranslation(g *gocui.Gui) error {
	return (translation.TranslationView{}).Bind(r.routeBinder(g, translation.TranslationPane), r.closeTranslation,
		func(*gocui.Gui, *gocui.View) error {
			r.translationModal.Retry()
			return nil
		})
}

func (r *terminalView) drawTranslation(g *gocui.Gui, theme Theme) error {
	if r.translationModal == nil {
		return nil
	}
	return (translation.TranslationView{}).Draw(g, theme, r.translationModal)
}
