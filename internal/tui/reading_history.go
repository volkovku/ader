package tui

import "ader/internal/history"

// HistoryAction traverses successful link and chapter jumps.
type HistoryAction uint8

const (
	Back HistoryAction = iota
	Forward
)

func (r *AppPresenter) canJump() bool {
	top := r.stack.Top()
	return top != nil && top.Name == readerRoute && r.Loaded && r.CurrentPage > 0 &&
		!r.Selecting() && !r.Narration().Active
}

func (r *AppPresenter) jump(destination history.Position) error {
	origin := r.Position
	if origin == destination {
		return nil
	}
	if err := r.goToPage(r.PageAtPosition(destination), destination); err != nil {
		return err
	}
	r.back = append(r.back, origin)
	r.forward = nil
	return nil
}

// NavigateHistory restores a saved position in the current layout.
func (r *AppPresenter) NavigateHistory(action HistoryAction) {
	if !r.canJump() {
		return
	}
	from, to := &r.back, &r.forward
	if action == Forward {
		from, to = to, from
	}
	if len(*from) == 0 {
		return
	}
	origin := r.Position
	last := len(*from) - 1
	destination := (*from)[last]
	if err := r.goToPage(r.PageAtPosition(destination), destination); err != nil {
		if r.notify != nil {
			r.notify("Could not save position")
		}
		return
	}
	*from = (*from)[:last]
	*to = append(*to, origin)
}
