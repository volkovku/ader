package favorites

import (
	"regexp"
	"slices"
	"unicode"
	"unicode/utf8"

	"ader/internal/tui/ui"
)

const RemovePane = "favorite-remove"
const Pane = "favorites"

type Action uint8

const (
	Close Action = iota
	Previous
	Next
	PageUp
	PageDown
	Open
	Remove
	RemoveCharacter
	ConfirmRemove
	CancelRemove
	Edit
	Backspace
)

type State struct {
	Top               int
	Active            bool
	Paths             []string
	Selected, Message string
	Confirming        string
	Searching         bool
	Query             string
}

type FavoritesPresenter struct {
	ui.OpenList
	paths      []string
	browse     func(string) error
	RemovePath func(string) error
	Searching  bool
	Query      string
	pattern    *regexp.Regexp
	Message    string
}

func New(paths []string, current string, browse func(string) error) *FavoritesPresenter {
	p := &FavoritesPresenter{paths: paths, browse: browse}
	p.Selected = max(0, slices.Index(paths, current))
	return p
}

func (p *FavoritesPresenter) Enter()   {}
func (p *FavoritesPresenter) Suspend() {}
func (p *FavoritesPresenter) Resume()  {}
func (p *FavoritesPresenter) Exit()    {}

func (p *FavoritesPresenter) State() State {
	s := State{Active: true, Top: p.Top, Paths: slices.Clone(p.paths), Message: p.Message, Searching: p.Searching, Query: p.Query}
	s.Selected = p.SelectedPath()
	return s
}

func (p *FavoritesPresenter) SelectedPath() string {
	if p.Selected < 0 || p.Selected >= len(p.paths) {
		return ""
	}
	return p.paths[p.Selected]
}

func (p *FavoritesPresenter) Input(action Action, ch rune, rows int) bool {
	if p.Searching && action != Close {
		switch action {
		case Open:
			p.Searching = false
			if p.Query != "" || p.pattern == nil {
				pattern, err := regexp.Compile("(?i)" + p.Query)
				if err != nil {
					p.Message = "Invalid search pattern"
					return false
				}
				p.pattern = pattern
			}
			p.find(1)
		case RemoveCharacter:
			p.Query += "d"
		case Backspace:
			_, size := utf8.DecodeLastRuneInString(p.Query)
			p.Query = p.Query[:len(p.Query)-size]
		case Edit:
			if unicode.IsPrint(ch) {
				p.Query += string(ch)
			}
		}
		p.Fit(len(p.paths), rows)
		return false
	}
	switch action {
	case Edit:
		switch ch {
		case '/':
			p.Searching, p.Query, p.Message = true, "", ""
		case 'n':
			p.find(1)
		case 'N':
			p.find(-1)
		}
	case Close:
		return true
	case Open:
		if path := p.SelectedPath(); path != "" && p.browse != nil {
			if err := p.browse(path); err != nil {
				p.Message = "Could not open folder · Enter Retry"
				return false
			}
			return true
		}
	case Previous, Next, PageUp, PageDown:
		p.Message = ""
		step := 1
		if action == Previous || action == PageUp {
			step = -1
		}
		if action == PageUp || action == PageDown {
			p.MovePage(len(p.paths), rows, step)
		} else {
			p.Selected += step
		}
	}
	p.Fit(len(p.paths), rows)
	return false
}

func (p *FavoritesPresenter) RemoveSelected(path string, rows int) {
	i := slices.Index(p.paths, path)
	if i < 0 || p.RemovePath == nil {
		return
	}
	if err := p.RemovePath(path); err != nil {
		p.Message = "Could not remove favorite · d Retry"
		return
	}
	p.Message = ""
	p.paths = slices.Delete(p.paths, i, i+1)
	p.Selected = i
	p.Fit(len(p.paths), rows)
}

func (p *FavoritesPresenter) find(direction int) {
	if p.pattern == nil {
		return
	}
	count := len(p.paths)
	for step := 1; step <= count; step++ {
		i := (p.Selected + direction*step + count) % count
		if p.pattern.MatchString(p.paths[i]) {
			p.Selected, p.Message = i, ""
			return
		}
	}
	p.Message = "Pattern not found"
}
