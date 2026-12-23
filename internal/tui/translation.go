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
	passage := r.Reader.SelectionPassage(r.activeTheme())
	text := passage.Text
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
	r.translationView = translation.TranslationView{Source: passage.Lines}
	r.pushRoute(translation.TranslationPane, r.translationModal)
	return nil
}

func (r *terminalView) closeTranslation(g *gocui.Gui, _ *gocui.View) error {
	r.dismissTranslation()
	r.translationView.Source = nil
	return ui.DeleteDialogPane(g, translation.TranslationPane)
}

func (r *AppPresenter) dismissTranslation() {
	r.translationModal = nil
	r.popRoute(translation.TranslationPane)
}

func (r *terminalView) bindTranslation(g *gocui.Gui) error {
	return r.translationView.Bind(r.routeBinder(g, translation.TranslationPane), r.closeTranslation,
		func(_ *gocui.Gui, view *gocui.View) error {
			if r.translationModal.State().Err == nil {
				return nil
			}
			r.translationModal.Retry()
			return view.SetOrigin(0, 0)
		})
}

func (r *terminalView) drawTranslation(g *gocui.Gui, theme Theme) error {
	if r.translationModal == nil {
		return nil
	}
	return r.translationView.Draw(g, theme, r.translationModal)
}
