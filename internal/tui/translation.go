package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"ader/internal/tui/translation"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
)

const translationSelectionLimit = 5_000

type browserTranslationRequest struct {
	ctx     context.Context
	cancel  context.CancelFunc
	address string
}

// TranslateSelectionInBrowser opens the current selection in Google Translate.
func (r *AppPresenter) TranslateSelectionInBrowser() {
	route := r.stack.Top()
	if r.browserTranslationURL == nil || r.browserTranslation != nil ||
		route == nil || route.Name != readerRoute || !r.Selecting() {
		return
	}
	text := r.Reader.SelectionText(r.activeTheme())
	if strings.TrimSpace(text) == "" || !r.checkTranslationLength(text) {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	request := &browserTranslationRequest{ctx: ctx, cancel: cancel}
	r.browserTranslation = request
	r.Reader.SetSelectionDiagnostic("Detecting language…")
	go func() {
		address, err := r.browserTranslationURL(ctx, text)
		r.post(func() {
			if r.browserTranslation != request {
				return
			}
			if err != nil {
				if errors.Is(err, context.DeadlineExceeded) {
					err = errors.New("Translation timed out")
				}
				r.finishBrowserTranslation(err)
				return
			}
			request.address = address
			r.Reader.SetSelectionDiagnostic("Opening Google Translate…")
		})
	}()
}

func (r *AppPresenter) openResolvedBrowserTranslation() {
	request := r.browserTranslation
	if request == nil || request.address == "" {
		return
	}
	address := request.address
	request.address = ""
	go func() {
		if request.ctx.Err() != nil {
			return
		}
		err := r.openBrowser(request.ctx, address)
		if err != nil {
			err = fmt.Errorf("Could not open browser: %w", err)
		}
		r.post(func() {
			if r.browserTranslation == request {
				r.finishBrowserTranslation(err)
			}
		})
	}()
}

func (r *AppPresenter) cancelBrowserTranslation() {
	if request := r.browserTranslation; request != nil {
		request.cancel()
		r.browserTranslation = nil
		r.Reader.SetSelectionDiagnostic("")
	}
}

func (r *AppPresenter) finishBrowserTranslation(err error) {
	r.cancelBrowserTranslation()
	if err != nil {
		r.Reader.SetSelectionDiagnostic(err.Error() + " · Shift+T Retry")
	}
}

func (r *AppPresenter) checkTranslationLength(text string) bool {
	if utf8.RuneCountInString(text) <= translationSelectionLimit {
		return true
	}
	r.Reader.SetSelectionDiagnostic("Shorten selection to 5,000 characters · Esc Cancel")
	return false
}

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
	if !r.checkTranslationLength(text) {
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
