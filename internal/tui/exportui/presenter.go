package exportui

import (
	"context"
	"path/filepath"
	"slices"

	"ader/internal/book"
	"ader/internal/bookexport"
	"ader/internal/library"
	"ader/internal/tui/filepicker"
	"ader/internal/tui/libraryui"
	"ader/internal/tui/ui"
)

const Pane = "library-export"

const (
	formMinWidth  = 24
	formMinHeight = 16
)

// State describes the visible export step. A closed export has an empty state.
type State struct {
	Top               int
	Formats           []string
	Format, Directory string
	// Selected is the highlighted folder name while choosing a directory.
	Selected string
	Loading  bool
	Fields   []bookexport.Field
	Values   []string
	Focused  bookexport.Field
	Caret    int
	Replace  bool
	Error    string
}

type operation struct {
	entry     library.Entry
	source    libraryui.LibraryScreenSource
	location  book.Location
	document  bookexport.Document
	exporter  bookexport.Exporter
	directory string
	fields    []bookexport.Field
	values    []string
}

// ExportPresenter owns one route. Only the UI goroutine changes its state.
type ExportPresenter struct {
	Favorites     *filepicker.FavoriteActions
	NewDirectory  func(*filepicker.NewDirectoryPresenter)
	menu          ui.Menu
	registry      []bookexport.Exporter
	picker        filepicker.FilePickerPresenter[struct{}]
	launch, start string
	op            operation
	focused       int
	caret         int
	diagnostic    string
	loading       bool
	save          *bookexport.Save
	replace       *bookexport.Destination
	ctx           context.Context
	cancel        context.CancelFunc
	post          func(func())
	runWrite      func(func())
	finish        func()
	remember      func(string, string)
}

func New(registry []bookexport.Exporter, entry library.Entry, source libraryui.LibraryScreenSource, launch, start string, post, runWrite func(func()), finish func(), remember func(string, string)) *ExportPresenter {
	p := &ExportPresenter{
		op:       operation{entry: entry, source: source},
		registry: registry,
		launch:   launch, start: start, post: post, runWrite: runWrite, finish: finish, remember: remember,
	}
	if len(p.registry) == 0 {
		p.registry = []bookexport.Exporter{bookexport.FB2{}, bookexport.FB2ZIP{}, bookexport.EPUB{}, bookexport.MOBI{}}
	}
	for _, exporter := range p.registry {
		p.menu.Items = append(p.menu.Items, ui.MenuItem{Label: exporter.Format().Name})
	}
	return p
}

func (p *ExportPresenter) Enter() {
	p.ctx, p.cancel = context.WithCancel(context.Background())
}

func (p *ExportPresenter) Suspend() { p.picker.Suspend() }
func (p *ExportPresenter) Resume() {
	if p.op.exporter != nil && p.op.document.Book == nil {
		p.picker.Resume()
	}
}

func (p *ExportPresenter) Exit() {
	p.cancel()
	p.picker.Exit()
	if p.save != nil && p.save.Cancel() {
		p.remember(p.op.directory, p.op.filename())
	}
}

func (p *ExportPresenter) State() State {
	s := State{Format: p.menu.Items[p.menu.Selection.Selected].Label, Loading: p.loading}
	switch {
	case p.op.exporter == nil:
		for _, item := range p.menu.Items {
			s.Formats = append(s.Formats, item.Label)
		}
	case p.op.document.Book == nil:
		s.Directory, s.Error = p.picker.Dir, p.picker.Diagnostic
		s.Top = p.picker.FilesList.Top
		if len(p.picker.Files) > 0 {
			s.Selected = p.picker.Files[p.picker.FilesList.Selected].Name
		}
	default:
		s.Directory, s.Error = p.op.directory, p.diagnostic
		s.Fields, s.Values = slices.Clone(p.op.fields), slices.Clone(p.op.values)
		s.Focused = s.Fields[p.focused]
		s.Values[0] = p.op.filename()
		s.Caret = p.caret
		s.Replace = p.replace != nil
	}
	return s
}

func formFits(width, height int) bool {
	return width >= formMinWidth && height >= formMinHeight
}

func (p *ExportPresenter) Input(action libraryui.LibraryAction, character rune, width, height int) {
	if action == libraryui.DismissLibrary {
		p.finish()
		return
	}
	if p.loading || p.save != nil || (p.op.document.Book != nil && !formFits(width, height)) {
		return
	}
	if p.replace != nil {
		switch action {
		case libraryui.ExportEdit:
			p.replace = nil
		case libraryui.ExportReplace:
			p.write()
		}
		return
	}
	switch {
	case p.op.exporter == nil:
		switch action {
		case libraryui.NextLibraryResult:
			p.menu.Move(1)
		case libraryui.PreviousLibraryResult:
			p.menu.Move(-1)
		case libraryui.SelectLibraryResult:
			p.op.exporter = p.registry[p.menu.Selection.Selected]
			policy := filepicker.Policy[struct{}]{FoldersOnly: true, Favorites: p.Favorites != nil}
			p.picker.Open(p.start, policy)
			if p.picker.Dir == "" && p.start != p.launch {
				p.picker.Open(p.launch, policy)
			}
			p.picker.Enter()
		}
	case p.op.document.Book == nil:
		switch action {
		case libraryui.NextLibraryResult:
			p.pick(filepicker.Next, height)
		case libraryui.PreviousLibraryResult:
			p.pick(filepicker.Previous, height)
		case libraryui.SelectLibraryResult:
			p.pick(filepicker.Select, height)
		case libraryui.SaveLibraryExport:
			p.pick(filepicker.CurrentDirectory, height)
		case libraryui.ExportNextPage:
			p.pick(filepicker.NextPage, height)
		case libraryui.ExportPreviousPage:
			p.pick(filepicker.PreviousPage, height)
		case libraryui.ExportHome:
			p.pick(filepicker.Home, height)
		case libraryui.ExportLaunch:
			p.pick(filepicker.Launch, height)
		case libraryui.ExportParent:
			p.pick(filepicker.Parent, height)
		case libraryui.ExportAddFavorite:
			p.pick(filepicker.AddFavorite, height)
		case libraryui.ExportShowFavorites:
			p.pick(filepicker.ShowFavorites, height)
		case libraryui.ExportNewDirectory:
			p.pick(filepicker.NewDirectory, height)
		}
	default:
		p.edit(action, character)
	}
}

func (p *ExportPresenter) pick(action filepicker.Action, rows int) {
	p.picker.Input(action, filepicker.Actions{
		NewDirectory: p.NewDirectory,
		Favorites:    p.Favorites,
		Rows:         ui.ListDialogRows(rows, p.picker.Diagnostic), LaunchDir: p.launch, ChooseDirectory: p.load,
	})
}

func (p *ExportPresenter) load(directory string) error {
	if p.Favorites != nil && p.Favorites.Notify != nil {
		p.Favorites.Notify()
	}
	p.loading = true
	source, id := p.op.source, p.op.entry.ID
	go func() {
		opened, location, err := source.OpenWithLocation(p.ctx, id)
		p.post(func() {
			if p.ctx.Err() != nil {
				return
			}
			p.loading = false
			if err != nil {
				p.picker.Diagnostic = err.Error()
				return
			}
			p.picker.Exit()
			p.op.location, p.op.directory = location, directory
			p.op.prepare(opened)
			p.caret = len(p.op.values[0])
		})
	}()
	return nil
}

func (p *ExportPresenter) write() {
	p.diagnostic = ""
	op := p.op
	doc, err := op.draft()
	if err != nil {
		p.diagnostic = err.Error()
		return
	}
	var dest bookexport.Destination
	if p.replace != nil {
		dest = *p.replace
		p.replace = nil
	} else {
		dest, err = bookexport.Inspect(filepath.Join(op.directory, doc.Filename), op.location)
		if err != nil {
			p.diagnostic = err.Error()
			return
		}
		if dest.Exists() {
			p.replace = &dest
			return
		}
	}
	save := bookexport.NewSave()
	p.save = save
	p.runWrite(func() {
		err := save.Write(dest, op.exporter, doc)
		p.post(func() {
			if p.ctx.Err() != nil {
				return
			}
			save.Cancel()
			p.save = nil
			if err != nil {
				p.diagnostic = err.Error()
				return
			}
			p.remember(p.op.directory, p.op.filename())
			p.finish()
		})
	})
}
