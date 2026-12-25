package filepicker

import (
	"os"
	"path/filepath"
	"slices"

	"ader/internal/tui/ui"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

// Entry retains the original path and optional host data for a regular file.
type Entry[T any] struct {
	Name, Path string
	Directory  bool
	Data       T
}

// Policy can filter and order regular files. Nil callbacks accept all files
// and sort by name. Directory ordering is always handled by the picker.
type Policy[T any] struct {
	FoldersOnly bool
	// Favorites enables the current directory row and favorite actions.
	Favorites bool
	File      func(path string) (T, bool)
	Compare   func(a, b Entry[T], alphabet *collate.Collator) int
}

type FilePickerPresenter[T any] struct {
	Dir        string
	Files      []Entry[T]
	FilesList  ui.OpenList
	Diagnostic string
	FileScroll *ui.FileScroll
	Active     bool
	policy     Policy[T]
}

// New opens a plain file picker. An initial read failure leaves Dir empty.
func New(start string) *FilePickerPresenter[struct{}] {
	p := &FilePickerPresenter[struct{}]{}
	p.Open(start, Policy[struct{}]{})
	return p
}

// Open starts a fresh listing with the supplied file policy.
func (p *FilePickerPresenter[T]) Open(start string, policy Policy[T]) {
	p.StopFileScroll()
	p.policy = policy
	p.Dir, p.Files, p.FilesList = "", nil, ui.OpenList{}
	p.Browse(start)
}

// Browse retains the last successful listing on failure.
func (p *FilePickerPresenter[T]) Browse(path string) error {
	if path != "" {
		absolute, err := filepath.Abs(path)
		if err != nil {
			p.Diagnostic = err.Error()
			return err
		}
		path = absolute
	}
	files, err := readDirectory(path, p.policy)
	if err != nil {
		p.Diagnostic = err.Error()
		return err
	}
	selected := p.selectedPath()
	if path != p.Dir {
		p.FilesList = ui.OpenList{}
		if p.policy.Favorites && path != filepath.Dir(path) {
			p.FilesList.Selected = 1
		}
		selected = ""
	}
	p.Dir, p.Files, p.Diagnostic = path, files, ""
	p.restoreSelection(selected)
	return nil
}

// ReadDirectory returns a snapshot using the same policy as Browse.
func ReadDirectory[T any](path string, policy Policy[T]) ([]Entry[T], error) {
	picker := FilePickerPresenter[T]{policy: policy}
	err := picker.Browse(path)
	return picker.Files, err
}

func readDirectory[T any](path string, policy Policy[T]) ([]Entry[T], error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	var directories, files []Entry[T]
	if policy.Favorites {
		directories = append(directories, Entry[T]{Name: ".", Path: path, Directory: true})
	}
	if parent := filepath.Dir(path); parent != path {
		directories = append(directories, Entry[T]{Name: "..", Path: parent, Directory: true})
	}
	first := len(directories)
	for _, entry := range entries {
		item := Entry[T]{Name: entry.Name(), Path: filepath.Join(path, entry.Name())}
		mode := entry.Type()
		if mode&os.ModeSymlink != 0 {
			info, err := os.Stat(item.Path)
			if err != nil {
				continue
			}
			mode = info.Mode()
		}
		if mode.IsDir() {
			item.Directory = true
			directories = append(directories, item)
			continue
		}
		if policy.FoldersOnly || !mode.IsRegular() {
			continue
		}
		if policy.File != nil {
			data, include := policy.File(item.Path)
			if !include {
				continue
			}
			item.Data = data
		}
		files = append(files, item)
	}
	alphabet := collate.New(language.Und, collate.IgnoreCase)
	slices.SortStableFunc(directories[first:], func(a, b Entry[T]) int {
		return alphabet.CompareString(a.Name, b.Name)
	})
	sortFiles(files, alphabet, policy)
	return append(directories, files...), nil
}

func sortFiles[T any](files []Entry[T], alphabet *collate.Collator, policy Policy[T]) {
	slices.SortStableFunc(files, func(a, b Entry[T]) int {
		if policy.Compare != nil {
			return policy.Compare(a, b, alphabet)
		}
		return alphabet.CompareString(a.Name, b.Name)
	})
}

// Resort applies the current file ordering without rereading the directory.
func (p *FilePickerPresenter[T]) Resort(compare func(a, b Entry[T], alphabet *collate.Collator) int) {
	p.policy.Compare = compare
	p.StopFileScroll()
	p.Diagnostic = ""
	selected := p.selectedPath()
	first := 0
	for first < len(p.Files) && p.Files[first].Directory {
		first++
	}
	sortFiles(p.Files[first:], collate.New(language.Und, collate.IgnoreCase), p.policy)
	p.restoreSelection(selected)
}

func (p *FilePickerPresenter[T]) selectedPath() string {
	if i := p.FilesList.Selected; i >= 0 && i < len(p.Files) {
		return p.Files[i].Path
	}
	return ""
}

func (p *FilePickerPresenter[T]) restoreSelection(path string) {
	if path != "" {
		if i := slices.IndexFunc(p.Files, func(item Entry[T]) bool { return item.Path == path }); i >= 0 {
			p.FilesList.Selected = i
		}
	}
	p.FilesList.Fit(len(p.Files), 0)
	p.FilesList.Top = max(0, min(p.FilesList.Top, p.FilesList.Selected))
	p.stopStaleScroll()
}

func (p *FilePickerPresenter[T]) stopStaleScroll() {
	if p.FileScroll != nil && p.FileScroll.Path != p.selectedPath() {
		p.StopFileScroll()
	}
}

func (p *FilePickerPresenter[T]) Move(step int) {
	p.FilesList.Selected += step
	p.FilesList.Fit(len(p.Files), 0)
	p.stopStaleScroll()
	p.Diagnostic = ""
}

func (p *FilePickerPresenter[T]) Page(rows, step int) {
	p.FilesList.MovePage(len(p.Files), rows, step)
	p.stopStaleScroll()
	p.Diagnostic = ""
}

// Select descends into a directory or returns a selected regular file path.
func (p *FilePickerPresenter[T]) Select() string {
	if p.FilesList.Selected < 0 || p.FilesList.Selected >= len(p.Files) {
		return ""
	}
	item := p.Files[p.FilesList.Selected]
	if item.Directory {
		p.Browse(item.Path)
		return ""
	}
	return item.Path
}

func (p *FilePickerPresenter[T]) Parent() {
	if parent := filepath.Dir(p.Dir); p.Dir != "" && parent != p.Dir {
		p.Browse(parent)
	}
}

func (p *FilePickerPresenter[T]) Home() {
	home, err := os.UserHomeDir()
	if err != nil {
		p.Diagnostic = err.Error()
		return
	}
	p.Browse(home)
}

func (p *FilePickerPresenter[T]) Enter()  { p.Active = true }
func (p *FilePickerPresenter[T]) Resume() { p.Active = true }

func (p *FilePickerPresenter[T]) Suspend() {
	p.Active = false
	ui.PauseFileScroll(p.FileScroll)
}

func (p *FilePickerPresenter[T]) Exit() {
	p.Active = false
	p.Diagnostic = ""
	p.StopFileScroll()
}

func (p *FilePickerPresenter[T]) StopFileScroll() {
	ui.StopFileScroll(&p.FileScroll)
}
