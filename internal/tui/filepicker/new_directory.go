package filepicker

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode"

	"ader/internal/tui/ui"

	"github.com/rivo/uniseg"
)

type DirectoryAction uint8

const (
	CancelDirectory DirectoryAction = iota
	ConfirmDirectory
	EditDirectory
	DirectoryLeft
	DirectoryRight
	DirectoryStart
	DirectoryEnd
	DirectoryBackspace
	DirectoryDelete
)

// NewDirectoryPresenter owns one draft and its byte offset at a grapheme boundary.
type NewDirectoryPresenter struct {
	Name   string
	Error  string
	Notify func(...string)
	Caret  int
	create func(string) error
}

func (p *NewDirectoryPresenter) Enter()   {}
func (p *NewDirectoryPresenter) Suspend() {}
func (p *NewDirectoryPresenter) Resume()  {}
func (p *NewDirectoryPresenter) Exit()    {}

// Input reports whether the prompt should close.
func (p *NewDirectoryPresenter) Input(action DirectoryAction, ch rune) bool {
	if action == CancelDirectory {
		return true
	}
	if action == ConfirmDirectory {
		if p.create == nil || !validDirectoryName(p.Name) {
			p.Error = "Invalid directory name"
		} else if err := p.create(p.Name); err != nil {
			p.Error = directoryError(err)
		} else {
			return true
		}
		if p.Notify != nil {
			p.Notify(p.Error)
		}
		return false
	}
	before := p.Name
	left, right := ui.GraphemeNeighbors(p.Name, p.Caret)
	switch action {
	case DirectoryLeft:
		p.Caret = left
	case DirectoryRight:
		p.Caret = right
	case DirectoryStart:
		p.Caret = 0
	case DirectoryEnd:
		p.Caret = len(p.Name)
	case DirectoryBackspace:
		p.Name = p.Name[:left] + p.Name[p.Caret:]
		p.Caret = left
	case DirectoryDelete:
		p.Name = p.Name[:p.Caret] + p.Name[right:]
	case EditDirectory:
		// Graphic characters include nonbreaking spaces. Keep joiners in composed names.
		if unicode.IsGraphic(ch) || ch == '\u200c' || ch == '\u200d' {
			p.Name = p.Name[:p.Caret] + string(ch) + p.Name[p.Caret:]
			p.Caret += len(string(ch))
		}
	}
	if p.Name != before {
		// Inserting a base character before a combining mark can merge clusters.
		clusters := uniseg.NewGraphemes(p.Name)
		for p.Caret > 0 && clusters.Next() {
			_, end := clusters.Positions()
			if end >= p.Caret {
				p.Caret = end
				break
			}
		}
		if p.Error != "" {
			p.Error = ""
			if p.Notify != nil {
				p.Notify()
			}
		}
	}
	return false
}

func validDirectoryName(name string) bool {
	// Reject drive-relative paths even on systems without native drive letters.
	if len(name) >= 2 && name[1] == ':' && ('a' <= name[0] && name[0] <= 'z' || 'A' <= name[0] && name[0] <= 'Z') {
		return false
	}
	return strings.TrimSpace(name) != "" && name != "." && name != ".." &&
		!strings.ContainsAny(name, "/\\") && filepath.VolumeName(name) == "" &&
		strings.IndexFunc(name, unicode.IsControl) < 0
}

func directoryError(err error) string {
	switch {
	case errors.Is(err, os.ErrExist):
		var pathErr *os.PathError
		if errors.As(err, &pathErr) {
			if info, statErr := os.Stat(pathErr.Path); statErr == nil && info.IsDir() {
				return "Directory already exists"
			}
		}
		return "Name already in use"
	case errors.Is(err, os.ErrNotExist), errors.Is(err, syscall.ENOTDIR):
		return "Parent directory missing"
	case errors.Is(err, os.ErrPermission):
		return "Permission denied"
	case errors.Is(err, syscall.ENAMETOOLONG):
		return "Directory name too long"
	case errors.Is(err, syscall.EROFS):
		return "Read-only filesystem"
	case errors.Is(err, syscall.ENOSPC):
		return "No space left"
	default:
		return "Cannot create directory"
	}
}
