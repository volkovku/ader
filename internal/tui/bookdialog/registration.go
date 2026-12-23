package bookdialog

import (
	"ader/internal/library"
	"ader/internal/tui/libraryui/registration"
	"ader/internal/tui/ui"
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

type LibraryRegistry interface {
	Add(ctx context.Context, path, name string) error
	List(ctx context.Context) ([]library.RegistryEntry, error)
}

type LibraryAddDialog = registration.LibraryRegistrationPresenter

func (d *BookDialogPresenter) LoadLibraries() error {
	d.Libraries, d.LibrariesList = nil, ui.OpenList{}
	if err := d.EnsureRegistry(); err != nil {
		return err
	}
	entries, err := d.Registry.List(context.Background())
	if err != nil {
		return err
	}
	d.Libraries = slices.Clone(entries)
	d.SortLibraries()
	return nil
}

func (d *BookDialogPresenter) EnsureRegistry() error {
	if d.Registry == nil {
		registry, err := library.NewRegistry()
		if err != nil {
			return err
		}
		d.Registry = registry
	}
	return nil
}

func (d *BookDialogPresenter) SortLibraries() {
	slices.SortFunc(d.Libraries, func(a, b library.RegistryEntry) int {
		if byLabel := strings.Compare(LibraryLabel(a), LibraryLabel(b)); byLabel != 0 {
			return byLabel
		}
		return strings.Compare(a.Path, b.Path)
	})
}

func (d *BookDialogPresenter) BeginLibraryAdd() {
	if d.Tab != FilesTab || d.LibraryAdd != nil {
		return
	}
	if d.Dir == "" {
		d.BookFilesPresenter.message = "No current directory"
		return
	}
	path, err := filepath.Abs(d.Dir)
	if err != nil {
		d.BookFilesPresenter.message = fmt.Sprintf("Resolve current directory: %v", err)
		return
	}
	d.BookFilesPresenter.message = ""
	d.LibraryAdd = &LibraryAddDialog{Path: path}
}

func (d *BookDialogPresenter) CancelLibraryAdd() {
	if d.LibraryAdd != nil {
		ui.StopFileScroll(&d.LibraryAdd.PathScroll)
		d.LibraryAdd = nil
	}
}

func (d *BookDialogPresenter) SaveLibraryAdd() bool {
	m := d.LibraryAdd
	if m == nil {
		return false
	}
	if err := d.EnsureRegistry(); err != nil {
		m.Message = err.Error()
		return false
	}
	if err := d.Registry.Add(context.Background(), m.Path, m.Name); err != nil {
		m.Message = err.Error()
		return false
	}
	previous := d.LibrariesList.Selected
	var selectedPath string
	if previous >= 0 && previous < len(d.Libraries) {
		selectedPath = d.Libraries[previous].Path
	}
	d.Libraries = append(d.Libraries, library.RegistryEntry{Path: m.Path, Name: m.Name})
	d.SortLibraries()
	if selectedPath != "" {
		selected := slices.IndexFunc(d.Libraries, func(entry library.RegistryEntry) bool {
			return entry.Path == selectedPath
		})
		if selected >= 0 {
			d.LibrariesList.Top = max(0, min(selected, d.LibrariesList.Top+selected-previous))
			d.LibrariesList.Selected = selected
		}
	}
	if !slices.Contains(d.Tabs, LibrariesTab) {
		d.Tabs = append(d.Tabs, LibrariesTab)
	}
	d.CancelLibraryAdd()
	return true
}

func LibraryLabel(entry library.RegistryEntry) string {
	if entry.Name != "" {
		return DisplayOpenText(entry.Name)
	}
	return "DIR: " + DisplayOpenText(entry.Path)
}
