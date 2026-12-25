package filepicker_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ader/internal/tui/filepicker"

	"github.com/jroimartin/gocui"
)

func TestNewDirectoryBinding(t *testing.T) {
	p := filepicker.New(t.TempDir())
	p.Enter()
	var prompt *filepicker.NewDirectoryPresenter
	view := filepicker.FilePickerView[struct{}]{
		Picker: p, Pane: "picker", Current: &filepicker.DirectoryBinding{Key: 'A', Hint: "Choose"},
	}
	var installed []any
	bind := func(_ string, key any, _ gocui.Modifier, _ func(*gocui.Gui, *gocui.View) error) error {
		installed = append(installed, key)
		return nil
	}
	if err := view.Bind(bind); err != nil || !slices.Contains(installed, any('A')) {
		t.Fatalf("plain host shortcut: %v, %v", installed, err)
	}
	p.Input(filepicker.NewDirectory, view.Actions)
	view.Actions.NewDirectory = func(child *filepicker.NewDirectoryPresenter) { prompt = child }
	installed = nil
	if err := view.Bind(bind); err == nil || len(installed) != 0 {
		t.Fatalf("creation collision: %v, %v", installed, err)
	}
	view.Current = nil
	if err := view.Bind(bind); err != nil || !slices.Contains(installed, any('A')) {
		t.Fatalf("creation shortcut: %v, %v", installed, err)
	}
	p.Input(filepicker.NewDirectory, view.Actions)
	if prompt == nil || prompt.Name != "" || !prompt.Input(filepicker.CancelDirectory, 0) {
		t.Fatal("expected a cancellable blank prompt")
	}
	view.Picker = nil
	view.Actions = filepicker.Actions{}
	view.NewDirectory = true
	view.Current = &filepicker.DirectoryBinding{Key: 'A'}
	installed = nil
	if err := view.Bind(bind); err == nil || len(installed) != 0 {
		t.Fatalf("pre-open collision: %v, %v", installed, err)
	}
}

func openDirectoryPrompt(t *testing.T, p *filepicker.FilePickerPresenter[struct{}], name string) *filepicker.NewDirectoryPresenter {
	t.Helper()
	var prompt *filepicker.NewDirectoryPresenter
	p.Input(filepicker.NewDirectory, filepicker.Actions{NewDirectory: func(child *filepicker.NewDirectoryPresenter) { prompt = child }})
	if prompt == nil {
		t.Fatal("expected directory prompt")
	}
	p.Suspend()
	for _, ch := range name {
		prompt.Input(filepicker.EditDirectory, ch)
	}
	return prompt
}

func TestNewDirectoryCreate(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(root, parent); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Alpha", "Zulu"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	p := filepicker.New(parent)
	p.Enter()
	p.Move(1)
	if p.Files[p.FilesList.Selected].Name != "Alpha" {
		t.Fatal("expected highlighted child")
	}
	const name = "Books 漢 "
	prompt := openDirectoryPrompt(t, p, name)
	if !prompt.Input(filepicker.ConfirmDirectory, 0) {
		t.Fatal("confirmation must close the prompt")
	}
	p.Resume()
	got := []string{}
	for _, entry := range p.Files {
		got = append(got, entry.Name)
	}
	if !slices.Equal(got, []string{"..", "Alpha", name, "Zulu"}) || p.Dir != parent || p.FilesList.Selected != 2 || p.Diagnostic != "" {
		t.Fatalf("refreshed picker: %v, %q, %+v, %q", got, p.Dir, p.FilesList, p.Diagnostic)
	}
	if info, err := os.Stat(filepath.Join(root, name)); err != nil || !info.IsDir() {
		t.Fatalf("missing child: %v", err)
	}
	p.Select()
	if p.Dir != filepath.Join(parent, name) {
		t.Fatalf("browsed %q", p.Dir)
	}
}

func TestNewDirectoryRefreshFailure(t *testing.T) {
	root := t.TempDir()
	p := filepicker.New(root)
	p.Enter()
	prompt := openDirectoryPrompt(t, p, "Books")
	if err := os.Chmod(root, 0300); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(root, 0700) })
	if _, err := os.ReadDir(root); err == nil {
		t.Skip("directory remains readable with write and search permissions")
	}
	if !prompt.Input(filepicker.ConfirmDirectory, 0) || !strings.Contains(p.Diagnostic, "refresh") || len(p.Files) != 1 || p.Files[0].Name != ".." {
		t.Fatalf("refresh failure: %+v", p)
	}
	if _, err := os.Stat(filepath.Join(root, "Books")); err != nil {
		t.Fatal(err)
	}
}

func TestNewDirectoryErrors(t *testing.T) {
	root := t.TempDir()
	p := filepicker.New(root)
	p.Enter()
	prompt := openDirectoryPrompt(t, p, "")
	path := filepath.Join(root, "file")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "folder"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{"link": "folder", "dangling": "missing"} {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"", "   ", "\t", ".", "..", "a/b", "a\\b", "/absolute", "C:relative", "a\x00b", "a\x7fb", "a\u0085b"} {
		prompt.Name, prompt.Caret = name, len(name)
		if prompt.Input(filepicker.ConfirmDirectory, 0) || prompt.Error != "Invalid directory name" || prompt.Name != name || prompt.Caret != len(name) {
			t.Errorf("invalid %q: %+v", name, prompt)
		}
	}
	for name, want := range map[string]string{"folder": "Directory already exists", "link": "Directory already exists", "file": "Name already in use", "dangling": "Name already in use", strings.Repeat("x", 300): "Directory name too long"} {
		prompt.Name, prompt.Caret = name, 1
		if prompt.Input(filepicker.ConfirmDirectory, 0) || prompt.Error != want || prompt.Name != name || prompt.Caret != 1 {
			t.Errorf("failure for %q: %+v", name, prompt)
		}
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "original" {
		t.Fatalf("file changed: %q, %v", data, err)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 4 {
		t.Fatalf("unexpected changes: %v, %v", entries, err)
	}
}

func TestNewDirectoryMissingParent(t *testing.T) {
	root := t.TempDir()
	p := filepicker.New(root)
	p.Enter()
	prompt := openDirectoryPrompt(t, p, "Books")
	if err := os.Remove(root); err != nil {
		t.Fatal(err)
	}
	if prompt.Input(filepicker.ConfirmDirectory, 0) || prompt.Error != "Parent directory missing" || !prompt.Input(filepicker.CancelDirectory, 0) {
		t.Fatalf("removed parent: %+v", prompt)
	}
	p.Open(root, filepicker.Policy[struct{}]{})
	p.Resume()
	p.Input(filepicker.NewDirectory, filepicker.Actions{NewDirectory: func(*filepicker.NewDirectoryPresenter) { t.Fatal("prompt opened without a parent") }})
	if p.Dir != "" || p.Diagnostic != "No current directory" {
		t.Fatalf("picker: %+v", p)
	}
}
