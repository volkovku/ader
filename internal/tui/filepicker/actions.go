package filepicker

type Action uint8

const (
	Cancel Action = iota
	Next
	Previous
	NextPage
	PreviousPage
	Select
	Launch
	Home
	Parent
	CurrentDirectory
)

// Actions are supplied by the host. Nil callbacks leave the host in control.
type Actions struct {
	Rows            int
	LaunchDir       string
	OpenFile        func(path string) error
	ChooseDirectory func(path string) error
	Cancel          func()
}

func (p *FilePickerPresenter[T]) Input(action Action, host Actions) {
	switch action {
	case Cancel:
		if host.Cancel != nil {
			host.Cancel()
		}
	case Next, Previous, NextPage, PreviousPage:
		step := 1
		if action == Previous || action == PreviousPage {
			step = -1
		}
		rows := host.Rows
		if p.Diagnostic != "" {
			rows++
		}
		if action == NextPage || action == PreviousPage {
			p.Page(host.Rows, step)
		} else {
			p.Move(step)
		}
		p.FilesList.Fit(len(p.Files), rows)
	case Select:
		if path := p.Select(); path != "" && host.OpenFile != nil {
			p.Diagnostic = ""
			if err := host.OpenFile(path); err != nil {
				p.Diagnostic = err.Error()
			}
		}
	case CurrentDirectory:
		if host.ChooseDirectory == nil {
			return
		}
		if p.Dir == "" {
			p.Diagnostic = "No current directory"
		} else {
			p.Diagnostic = ""
			if err := host.ChooseDirectory(p.Dir); err != nil {
				p.Diagnostic = err.Error()
			}
		}
	case Launch:
		p.Browse(host.LaunchDir)
	case Home:
		p.Home()
	case Parent:
		p.Parent()
	}
}
