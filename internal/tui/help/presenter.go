package help

type HelpPresenter struct {
	HelpOpen bool
	HelpTop  int
}

// HelpAction describes opening, closing, and scrolling the shortcut list.
type HelpAction uint8

const (
	ToggleHelp HelpAction = iota
	DismissHelp
	ScrollHelpUp
	ScrollHelpDown
)

func (r *HelpPresenter) Input(action HelpAction, fits bool) {
	switch action {
	case ToggleHelp:
		if r.HelpOpen {
			r.HelpOpen = false
		} else if fits {
			r.HelpOpen, r.HelpTop = true, 0
		}
	case DismissHelp:
		r.HelpOpen = false
	case ScrollHelpUp:
		if r.HelpOpen {
			r.HelpTop--
		}
	case ScrollHelpDown:
		if r.HelpOpen {
			r.HelpTop++
		}
	}
}

func (r *HelpPresenter) Enter()   {}
func (r *HelpPresenter) Suspend() {}
func (r *HelpPresenter) Resume()  {}

func (r *HelpPresenter) Exit() {
	r.HelpOpen = false
	r.HelpTop = 0
}
