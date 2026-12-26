package tui

import (
	"ader/internal/tui/links"
	"ader/internal/tui/reader"
)

func (r *terminalView) readerPresentation() reader.Presentation {
	if search := r.bookSearch(); search != nil {
		return search.Preview()
	}
	presentation := reader.Presentation{HideArt: r.LinkState().Open || r.opener.Active || r.themePicker != nil || r.translationModal != nil || r.HelpOpen || r.bookmarkModal != nil || r.chapterModal != nil}
	if top := r.stack.Top(); top != nil && top.Name == links.Pane {
		link, _, _ := top.Presenter.(*links.LinkPresenter).Selection()
		presentation.Link = link.Range
	}
	if job := r.narration.Job; job != nil {
		presentation.SpeechActive = true
		presentation.Speech, presentation.SpeechStyle = job.Highlight, job.PreviewStyle
	}
	return presentation
}

func (r *terminalView) pageText(page, width int) string {
	return r.readerView.PageText(&r.Reader, page, width, r.readerPresentation())
}

func (r *terminalView) pageImages(placements []ImagePlacement, page, x, y, width int) []ImagePlacement {
	return r.Reader.PageImages(placements, page, x, y, width)
}
