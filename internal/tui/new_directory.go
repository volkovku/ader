package tui

import (
	"ader/internal/tui/filepicker"
	"ader/internal/tui/navigation"
)

func (r *AppPresenter) openNewDirectory(p *filepicker.NewDirectoryPresenter) {
	p.Notify = r.notify
	r.pushRoute(filepicker.NewDirectoryPane, p)
}

func (r *AppPresenter) directoryPrompt() *navigation.Route {
	if route := r.stack.Top(); route != nil && route.Name == filepicker.NewDirectoryPane {
		return route
	}
	return nil
}

func (r *AppPresenter) NewDirectoryInput(action filepicker.DirectoryAction, ch rune) {
	if route := r.directoryPrompt(); route != nil && route.Presenter.(*filepicker.NewDirectoryPresenter).Input(action, ch) {
		r.stack.Pop()
	}
}
