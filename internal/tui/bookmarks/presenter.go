package bookmarks

import (
	"regexp"
	"slices"
	"sort"
	"unicode"
	"unicode/utf8"

	"ader/internal/tui/reader"
	"ader/internal/tui/ui"
)

const Pane = "bookmarks"
const Preview = "bookmark-preview"

type BookmarkPresenter struct {
	ui.OpenList
	Entries        []reader.BookmarkPassage
	Searching      bool
	Query, Message string
	pattern        *regexp.Regexp
}

func New(entries []reader.BookmarkPassage, currentPage int) *BookmarkPresenter {
	next := sort.Search(len(entries), func(i int) bool { return entries[i].Page >= currentPage })
	if next == len(entries) || entries[next].Page != currentPage {
		next = max(0, next-1)
	}
	return &BookmarkPresenter{OpenList: ui.OpenList{Selected: next}, Entries: entries}
}

func (d *BookmarkPresenter) Enter()   {}
func (d *BookmarkPresenter) Suspend() {}
func (d *BookmarkPresenter) Resume()  {}
func (d *BookmarkPresenter) Exit()    {}

type Action uint8

const (
	Close Action = iota
	Previous
	Next
	PageUp
	PageDown
	Confirm
	Remove
	RemoveCharacter
	Backspace
	Edit
)

func (d *BookmarkPresenter) Input(action Action, ch rune, rows int) {
	count := len(d.Entries)
	if d.Searching {
		switch action {
		case Confirm:
			d.Searching = false
			if d.Query != "" || d.pattern == nil {
				pattern, err := regexp.Compile("(?i)" + d.Query)
				if err != nil {
					d.Message = "Invalid search pattern"
					return
				}
				d.pattern = pattern
			}
			d.find(1)
		case RemoveCharacter:
			d.Query += "d"
		case Backspace:
			_, size := utf8.DecodeLastRuneInString(d.Query)
			d.Query = d.Query[:len(d.Query)-size]
		case Edit:
			if unicode.IsPrint(ch) {
				d.Query += string(ch)
			}
		}
	} else {
		switch action {
		case Previous, Next:
			d.Message = ""
			if action == Previous {
				d.Selected--
			} else {
				d.Selected++
			}
		case PageUp, PageDown:
			d.Message = ""
			step := 1
			if action == PageUp {
				step = -1
			}
			d.MovePage(count, rows, step)
		case Edit:
			switch ch {
			case '/':
				d.Searching, d.Query, d.Message = true, "", ""
			case 'n':
				d.find(1)
			case 'N':
				d.find(-1)
			}
		}
	}
	d.Fit(count, rows)
}

func (d *BookmarkPresenter) find(direction int) {
	if d.pattern == nil {
		return
	}
	count := len(d.Entries)
	for step := 1; step <= count; step++ {
		i := (d.Selected + direction*step + count) % count
		if d.pattern.MatchString(d.Entries[i].Text) {
			d.Selected, d.Message = i, ""
			return
		}
	}
	d.Message = "Pattern not found"
}

// RemoveSelected advances to the following entry or the previous last entry.
func (d *BookmarkPresenter) RemoveSelected(rows int) {
	d.Entries = slices.Delete(d.Entries, d.Selected, d.Selected+1)
	d.Message = ""
	d.Fit(len(d.Entries), rows)
}
