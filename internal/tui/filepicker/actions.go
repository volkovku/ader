package filepicker

import (
	"os"
	"path/filepath"
)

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
	AddFavorite
	ShowFavorites
	NewDirectory
)

// FavoriteActions lets a host persist selections, show feedback and open its list.
type FavoriteActions struct {
	Add    func(path string) (bool, error)
	Notify func(lines ...string)
	Open   func(current string, browse func(string) error) error
}

// Actions are supplied by the host. Nil callbacks leave the host in control.
type Actions struct {
	NewDirectory    func(*NewDirectoryPresenter)
	Favorites       *FavoriteActions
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
	case AddFavorite:
		if p.policy.Favorites && host.Favorites != nil && host.Favorites.Add != nil && p.FilesList.Selected >= 0 && p.FilesList.Selected < len(p.Files) {
			entry := p.Files[p.FilesList.Selected]
			if !entry.Directory {
				if host.Favorites.Notify != nil {
					host.Favorites.Notify("Files cannot be added to favorites")
				}
				return
			}
			added, err := host.Favorites.Add(entry.Path)
			if err != nil {
				p.Diagnostic = "Could not save favorite · b Retry"
				return
			}
			p.Diagnostic = ""
			if added && host.Favorites.Notify != nil {
				host.Favorites.Notify("Directory added to favorites", entry.Path)
			}
		}
	case ShowFavorites:
		if p.policy.Favorites && host.Favorites != nil && host.Favorites.Open != nil {
			if err := host.Favorites.Open(p.Dir, p.browseFavorite); err != nil {
				p.Diagnostic = "Could not read favorites · B Retry"
			} else if p.Diagnostic == "Could not read favorites · B Retry" {
				p.Diagnostic = ""
			}
		}
	case NewDirectory:
		if p.Active && host.NewDirectory != nil {
			if p.Dir == "" {
				p.Diagnostic = "No current directory"
				return
			}
			parent := p.Dir
			host.NewDirectory(&NewDirectoryPresenter{create: func(name string) error {
				path := filepath.Join(parent, name)
				if err := os.Mkdir(path, 0777); err != nil {
					return err
				}
				if err := p.Browse(parent); err != nil {
					p.Diagnostic = "Directory created, could not refresh listing"
				} else {
					p.restoreSelection(path)
				}
				return nil
			}})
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

// A failed favorite stays in the list. Its retry message belongs there.
func (p *FilePickerPresenter[T]) browseFavorite(path string) error {
	previous := p.Diagnostic
	err := p.Browse(path)
	if err != nil {
		p.Diagnostic = previous
	}
	return err
}
