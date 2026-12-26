package tui

import (
	"ader/internal/tts"
	narrationfeature "ader/internal/tui/narration"
)

type NarrationPlayer = narrationfeature.NarrationPlayer
type NarrationAction = narrationfeature.NarrationAction
type NarrationState = narrationfeature.NarrationState

const ToggleNarration = narrationfeature.ToggleNarration
const ToggleNarrationPause = narrationfeature.ToggleNarrationPause
const PreviousNarrationPhrase = narrationfeature.PreviousNarrationPhrase
const NextNarrationPhrase = narrationfeature.NextNarrationPhrase
const AllowNarrationDownload = narrationfeature.AllowNarrationDownload
const DeclineNarrationDownload = narrationfeature.DeclineNarrationDownload
const CancelNarration = narrationfeature.CancelNarration

// NarrationInput applies a playback or download confirmation action.
func (r *AppPresenter) NarrationInput(action NarrationAction) error {
	if r.LinkState().Open {
		return nil
	}
	r.connectNarration()
	switch action {
	case AllowNarrationDownload, DeclineNarrationDownload:
		r.narration.AnswerDownload(action == AllowNarrationDownload)
		return nil
	case CancelNarration:
		r.narration.Stop()
		return nil
	}
	if r.bookSearch() != nil || r.Selecting() || r.navigationMenu() != nil || r.translationModal != nil {
		return nil
	}
	switch action {
	case ToggleNarration:
		if r.narration.Available() && !r.opener.Active && r.bookmarkModal == nil && r.chapterModal == nil &&
			r.libraryScreen == nil && r.themePicker == nil && !r.HelpOpen && !r.narration.Modal() {
			r.narration.Toggle()
		}
	case ToggleNarrationPause:
		return r.togglePlaybackPause(r.post)
	case PreviousNarrationPhrase:
		return r.moveNarrationPhrase(-1)
	case NextNarrationPhrase:
		return r.moveNarrationPhrase(1)
	}
	return nil
}

func (r *AppPresenter) Narration() NarrationState { return r.narration.State() }

func (r *AppPresenter) connectNarration() {
	r.narration.Connect(&r.Reader, r.post, r.narrationPreviewEligible, func(prompt *narrationfeature.NarrationPromptPresenter) {
		if prompt == nil {
			r.popRoute(NarrationDialogView)
		} else {
			r.pushRoute(NarrationDialogView, prompt)
		}
	}, func() bool {
		return r.translationModal == nil
	})
}

func (r *AppPresenter) advanceNarrationPreview() {
	r.connectNarration()
	r.narration.AdvancePreview()
}

func (r *AppPresenter) moveNarrationPhrase(step int) error {
	if r.libraryScreen != nil || r.opener.Active || r.bookmarkModal != nil || r.chapterModal != nil || r.HelpOpen || r.themePicker != nil {
		return nil
	}
	return r.narration.MovePhrase(step)
}

func (r *AppPresenter) narrationOptions() tts.Options {
	return r.narration.SpeechOptions()
}

func (r *AppPresenter) updateNarrationHighlight(span tts.Span) {
	r.connectNarration()
	r.narration.UpdateHighlight(span)
}
