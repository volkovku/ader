package navigationmenu

import "ader/internal/tui/ui"

const (
	Pane      = "navigation-menu"
	MinWidth  = 16
	MinHeight = 8
)

type Destination uint8

const (
	Chapters Destination = iota
	Bookmarks
	RecentBooks
	FileSystem
	Library
	Themes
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
	menu    ui.Menu
	message string
}

func New(hasBook bool) *NavigationMenuPresenter {
	items := append([]ui.MenuItem(nil), entries[:]...)
	items[Chapters].Disabled = !hasBook
	items[Bookmarks].Disabled = !hasBook
	p := &NavigationMenuPresenter{menu: ui.Menu{Items: items}}
	if !hasBook {
		p.menu.Move(1)
	}
	return p
}

func (*NavigationMenuPresenter) Enter()   {}
func (*NavigationMenuPresenter) Suspend() {}
func (*NavigationMenuPresenter) Resume()  {}
func (*NavigationMenuPresenter) Exit()    {}

func Fits(width, height int) bool { return width >= MinWidth && height >= MinHeight }

func (p *NavigationMenuPresenter) Move(action Action) {
	switch action {
	case Previous:
		p.menu.Move(-1)
	case Next:
		p.menu.Move(1)
	}
	p.message = ""
}

func (p *NavigationMenuPresenter) Selected() Destination {
	return Destination(p.menu.Selection.Selected)
}

func (p *NavigationMenuPresenter) DestinationTooLarge() { p.message = " Does not fit " }
