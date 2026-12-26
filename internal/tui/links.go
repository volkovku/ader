package tui

import (
	"ader/internal/history"
	"ader/internal/tui/links"
)

// LinkAction controls the visible references in reading order.
type LinkAction = links.Action

const (
	ShowLinks    = links.Show
	NextLink     = links.Next
	PreviousLink = links.Previous
	DismissLinks = links.Dismiss
	FollowLink   = links.Follow
)

// LinkState reports the selected reference, numbered from one, and its excerpt.
type LinkState struct {
	Open                 bool
	Index, Count         int
	Label, Text, Message string
}

func (r *AppPresenter) browseLinks(direction int) error {
	action := NextLink
	if direction < 0 {
		action = PreviousLink
	}
	if r.Narration().Active {
		phrase := NextNarrationPhrase
		if direction < 0 {
			phrase = PreviousNarrationPhrase
		}
		return r.NarrationInput(phrase)
	}
	r.Link(action)
	return nil
}

// Link applies a reader or preview action.
func (r *AppPresenter) Link(action LinkAction) {
	top := r.stack.Top()
	if top == nil {
		return
	}
	if top.Name == readerRoute && (action == ShowLinks || action == NextLink || action == PreviousLink) {
		if !r.canJump() || !links.Fits(r.Width, r.Height) {
			return
		}
		if choices := r.VisibleLinks(); len(choices) > 0 {
			step := 1
			if action == PreviousLink {
				step = -1
			}
			previous := r.RememberedLink
			if action == ShowLinks {
				previous = history.Bookmark{}
			}
			r.pushRoute(links.Pane, links.New(choices, previous, step))
		}
		return
	}
	if top.Name != links.Pane {
		return
	}
	preview := top.Presenter.(*links.LinkPresenter)
	link, _, _ := preview.Selection()
	r.RememberedLink = link.Range
	switch action {
	case FollowLink:
		if link.Text == "" {
			return
		}
		if err := r.jump(r.LinkPosition(link)); err != nil {
			preview.SaveFailed()
			return
		}
		r.popRoute(links.Pane)
	case NextLink:
		preview.Move(1)
	case PreviousLink:
		preview.Move(-1)
	case DismissLinks:
		r.popRoute(links.Pane)
	}
}

func (r *AppPresenter) reflowLinks() {
	if top := r.stack.Top(); top != nil && top.Name == links.Pane {
		if !top.Presenter.(*links.LinkPresenter).Reflow(r.VisibleLinks()) {
			r.Link(DismissLinks)
			r.RememberedLink = history.Bookmark{}
		}
	} else if r.RememberedLink != (history.Bookmark{}) && links.Index(r.VisibleLinks(), r.RememberedLink) < 0 {
		r.RememberedLink = history.Bookmark{}
	}
}

// LinkState returns the current preview or the zero state when closed.
func (r *AppPresenter) LinkState() LinkState {
	if top := r.stack.Top(); top != nil && top.Name == links.Pane {
		preview := top.Presenter.(*links.LinkPresenter)
		link, index, count := preview.Selection()
		return LinkState{Open: true, Index: index, Count: count, Label: link.Label, Text: link.Text, Message: preview.Message()}
	}
	return LinkState{}
}
