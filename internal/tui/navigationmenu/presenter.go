package navigationmenu

const (
	Pane      = "navigation-menu"
	MinWidth  = 16
	MinHeight = 7
)

type Destination uint8

const (
	Chapters Destination = iota
	RecentBooks
	FileSystem
	Library
	Exit
)

type Action uint8

const (
	Previous Action = iota
	Next
	Choose
	Dismiss
)

type NavigationMenuPresenter struct {
	first, selected Destination
	message         string
}

func New(hasBook bool) *NavigationMenuPresenter {
	first := Chapters
	if !hasBook {
		first = RecentBooks
	}
	return &NavigationMenuPresenter{first: first, selected: first}
}

func (*NavigationMenuPresenter) Enter()   {}
func (*NavigationMenuPresenter) Suspend() {}
func (*NavigationMenuPresenter) Resume()  {}
func (*NavigationMenuPresenter) Exit()    {}

func Fits(width, height int) bool { return width >= MinWidth && height >= MinHeight }

func (p *NavigationMenuPresenter) Move(action Action) {
	switch action {
	case Previous:
		if p.selected > p.first {
			p.selected--
		}
	case Next:
		p.selected = min(Exit, p.selected+1)
	}
	p.message = ""
}

func (p *NavigationMenuPresenter) Selected() Destination { return p.selected }

func (p *NavigationMenuPresenter) DestinationTooLarge() { p.message = " Does not fit " }
