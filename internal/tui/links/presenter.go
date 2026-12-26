package links

import (
	"ader/internal/history"
	"ader/internal/tui/reader"
)

const Pane = "links"

// Action controls the visible references in reading order.
type Action uint8

const (
	Show Action = iota
	Next
	Previous
	Dismiss
	Follow
)

func Fits(width, height int) bool { return width >= 20 && height >= 7 }

type LinkPresenter struct {
	failed   bool
	choices  []reader.Link
	selected int
}

func New(choices []reader.Link, previous history.Bookmark, step int) *LinkPresenter {
	p := &LinkPresenter{choices: choices}
	if step < 0 {
		p.selected = len(choices) - 1
	}
	if i := Index(choices, previous); i >= 0 {
		p.selected = i
		p.Move(step)
	}
	return p
}

func Index(choices []reader.Link, occurrence history.Bookmark) int {
	for i, link := range choices {
		if link.Range == occurrence {
			return i
		}
	}
	return -1
}

func (p *LinkPresenter) Reflow(choices []reader.Link) bool {
	selected := Index(choices, p.choices[p.selected].Range)
	if selected < 0 {
		return false
	}
	p.choices, p.selected = choices, selected
	return true
}

func (*LinkPresenter) Enter()   {}
func (*LinkPresenter) Suspend() {}
func (*LinkPresenter) Resume()  {}
func (*LinkPresenter) Exit()    {}

func (p *LinkPresenter) Move(step int) {
	p.failed = false
	p.selected = (p.selected + step + len(p.choices)) % len(p.choices)
}

func (p *LinkPresenter) SaveFailed() { p.failed = true }

func (p *LinkPresenter) Message() string {
	if p.choices[p.selected].Text == "" {
		return "Link not found"
	}
	if p.failed {
		return "Could not save position · Enter Retry"
	}
	return ""
}

func (p *LinkPresenter) Selection() (reader.Link, int, int) {
	return p.choices[p.selected], p.selected + 1, len(p.choices)
}
