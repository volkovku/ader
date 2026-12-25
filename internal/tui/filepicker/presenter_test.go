package filepicker_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ader/internal/tui/filepicker"

	"github.com/jroimartin/gocui"
	"golang.org/x/text/collate"
)

func TestPlainPickerChildRoundTrip(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "child")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	notes := filepath.Join(child, "notes.txt")
	if err := os.WriteFile(notes, nil, 0600); err != nil {
		t.Fatal(err)
	}

	p := filepicker.New(root)
	check := func(dir, selected string) {
		t.Helper()
		if p.Dir != dir || p.Diagnostic != "" || len(p.Files) != 2 || p.Files[p.FilesList.Selected].Name != selected {
			t.Fatalf("want %q with %q selected, got %q, entries %+v, position %+v, diagnostic %q", dir, selected, p.Dir, p.Files, p.FilesList, p.Diagnostic)
		}
	}
	check(root, "..")
	p.Move(1)
	check(root, "child")
	if path := p.Select(); path != "" {
		t.Fatalf("selecting a directory returned %q", path)
	}
	check(child, "..")
	p.Move(1)
	check(child, "notes.txt")
	if path := p.Select(); path != notes {
		t.Fatalf("selected %q, want %q", path, notes)
	}
	p.Parent()
	check(root, "..")
}

func TestRelativeDirectoryParent(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "child")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(child, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(previous); err != nil {
			t.Error(err)
		}
	})

	snapshot, err := filepicker.ReadDirectory(".", filepicker.Policy[struct{}]{})
	if err != nil || len(snapshot) != 3 || snapshot[0].Path != filepath.Dir(root) {
		t.Fatalf("relative directory snapshot = %+v, %v", snapshot, err)
	}
	p := filepicker.New(".")
	if p.Dir != root || len(p.Files) != 3 || p.Files[0].Name != ".." || p.Files[0].Path != filepath.Dir(root) {
		t.Fatalf("current directory %q has entries %+v", p.Dir, p.Files)
	}
	p.Move(1)
	p.Select()
	if p.Dir != child || p.Files[p.FilesList.Selected].Name != ".." {
		t.Fatalf("child directory %q has entries %+v", p.Dir, p.Files)
	}
	p.Select()
	if p.Dir != root {
		t.Fatalf("parent row returned %q, want %q", p.Dir, root)
	}
	p = filepicker.New("link")
	if p.Dir != filepath.Join(root, "link") {
		t.Fatalf("relative link opened %q", p.Dir)
	}
	p.Parent()
	if p.Dir != root {
		t.Fatalf("Backspace returned %q, want %q", p.Dir, root)
	}
	p.Parent()
	if p.Dir != filepath.Dir(root) {
		t.Fatalf("Backspace from current directory returned %q", p.Dir)
	}
	for _, path := range []string{"", "missing"} {
		p := filepicker.New(path)
		if p.Dir != "" || p.Diagnostic == "" || len(p.Files) != 0 || p.Select() != "" {
			t.Fatalf("invalid start %q yielded %+v", path, p)
		}
	}
}

func TestFilesActions(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	for _, name := range []string{"alpha", "Beta"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"notes.txt", "Z.txt", ".hidden"} {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{"folder": "alpha", "a.txt": "notes.txt", "broken": "missing"} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	p := filepicker.New(root)
	names := func() []string {
		var names []string
		for _, entry := range p.Files {
			names = append(names, entry.Name)
		}
		return names
	}
	if got := names(); !slices.Equal(got, []string{"..", "alpha", "Beta", "folder", ".hidden", "a.txt", "notes.txt", "Z.txt"}) {
		t.Fatalf("unexpected listing %q", got)
	}
	other := filepicker.New(home)
	var opened string
	cancelled := false
	host := filepicker.Actions{
		LaunchDir: root, Rows: 3,
		OpenFile: func(path string) error {
			opened = path
			return errors.New("retry")
		},
		Cancel: func() { cancelled = true },
	}
	p.Input(filepicker.NextPage, host)
	if p.FilesList.Selected != 3 || p.FilesList.Top != 3 {
		t.Fatalf("first page %+v", p.FilesList)
	}
	p.Input(filepicker.Select, host)
	if p.Dir != filepath.Join(root, "folder") || p.FilesList.Selected != 0 || opened != "" {
		t.Fatalf("directory link left %+v, opened %q", p, opened)
	}
	p.Input(filepicker.Parent, host)
	p.Input(filepicker.NextPage, host)
	p.Input(filepicker.NextPage, host)
	p.Input(filepicker.Previous, host)
	p.Input(filepicker.Select, host)
	if opened != filepath.Join(root, "a.txt") || p.Diagnostic != "retry" || cancelled {
		t.Fatalf("file selection %q, diagnostic %q, cancelled %t", opened, p.Diagnostic, cancelled)
	}
	if err := os.Remove(filepath.Join(root, "Beta")); err != nil {
		t.Fatal(err)
	}
	if err := p.Browse(root); err != nil || p.FilesList.Selected != 4 || p.Diagnostic != "" {
		t.Fatalf("refresh = %+v, %v", p, err)
	}
	t.Setenv("HOME", "")
	p.Input(filepicker.Home, host)
	if p.Dir != root || p.FilesList.Selected != 4 || p.Diagnostic == "" {
		t.Fatalf("failed home lookup = %+v", p)
	}
	t.Setenv("HOME", home)
	p.Input(filepicker.Home, host)
	if p.Dir != home || p.Diagnostic != "" {
		t.Fatalf("home = %+v", p)
	}
	p.Input(filepicker.Launch, host)
	if p.Dir != root || p.FilesList.Selected != 0 || p.FilesList.Top != 0 {
		t.Fatalf("launch = %+v", p)
	}
	p.Input(filepicker.Next, host)
	if err := os.Remove(filepath.Join(root, "alpha")); err != nil {
		t.Fatal(err)
	}
	p.Input(filepicker.Select, host)
	if p.Diagnostic == "" || p.Dir != root || p.FilesList.Selected != 1 {
		t.Fatalf("failed descent = %+v", p)
	}
	if err := os.Mkdir(filepath.Join(root, "alpha"), 0700); err != nil {
		t.Fatal(err)
	}
	p.Input(filepicker.Select, host)
	if p.Dir != filepath.Join(root, "alpha") || p.Diagnostic != "" {
		t.Fatalf("retry = %+v", p)
	}
	opened = ""
	p.Input(filepicker.Cancel, host)
	if !cancelled || opened != "" || other.Dir != home || other.FilesList.Selected != 0 || other.Diagnostic != "" {
		t.Fatalf("cancelled %t, opened %q, other picker %+v", cancelled, opened, other)
	}
}

func TestFilesCustomPolicy(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"a.txt", "notes.txt", "book.fb2"} {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	var p filepicker.FilePickerPresenter[string]
	p.Open(root, filepicker.Policy[string]{
		File: func(path string) (string, bool) {
			return strings.ToUpper(filepath.Base(path)), filepath.Ext(path) == ".txt"
		},
		Compare: func(a, b filepicker.Entry[string], alphabet *collate.Collator) int {
			return alphabet.CompareString(b.Name, a.Name)
		},
	})
	v := filepicker.FilePickerView[string]{
		Picker: &p,
		Label: func(entry filepicker.Entry[string]) (string, string) {
			return entry.Data, "TXT"
		},
	}
	if len(p.Files) != 3 || p.Files[1].Name != "notes.txt" || p.Files[2].Name != "a.txt" {
		t.Fatalf("filtered files = %+v", p.Files)
	}
	if got := v.FileLine(1, 15); got != "NOTES.TXT   TXT" {
		t.Fatalf("custom row = %q", got)
	}
}

func TestFoldersOnlyActions(t *testing.T) {
	root := t.TempDir()
	empty := filepath.Join(root, "empty")
	if err := os.Mkdir(empty, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "linked")
	if err := os.Symlink(empty, link); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	policy := filepicker.Policy[struct{}]{
		FoldersOnly: true,
		File: func(path string) (struct{}, bool) {
			t.Fatalf("folders mode processed file %q", path)
			return struct{}{}, false
		},
	}
	var p filepicker.FilePickerPresenter[struct{}]
	var selected []string
	cancelled := false
	host := filepicker.Actions{
		LaunchDir: root,
		ChooseDirectory: func(path string) error {
			selected = append(selected, path)
			return nil
		},
		Cancel: func() { cancelled = true },
	}
	p.Open(filepath.Join(root, "absent"), policy)
	p.Input(filepicker.CurrentDirectory, host)
	if len(selected) != 0 || p.Diagnostic == "" || p.Dir != "" {
		t.Fatalf("missing folder yielded %q and state %+v", selected, p)
	}
	p.Input(filepicker.Launch, host)
	if len(p.Files) != 3 || p.Files[0].Name != ".." || p.Files[1].Name != "empty" || p.Files[2].Name != "linked" {
		t.Fatalf("unexpected folders %+v", p.Files)
	}
	p.Input(filepicker.Next, host)
	p.Input(filepicker.CurrentDirectory, host)
	p.Input(filepicker.Select, host)
	if p.Dir != empty || len(p.Files) != 1 || p.Files[0].Name != ".." {
		t.Fatalf("empty folder = %+v", p)
	}
	p.Input(filepicker.CurrentDirectory, host)
	p.Input(filepicker.Parent, host)
	p.Input(filepicker.Next, host)
	p.Input(filepicker.Next, host)
	p.Input(filepicker.Select, host)
	p.Input(filepicker.CurrentDirectory, host)
	p.Open(string(filepath.Separator), policy)
	p.Input(filepicker.Parent, host)
	p.Input(filepicker.CurrentDirectory, host)
	p.Input(filepicker.Cancel, host)
	if !cancelled || !slices.Equal(selected, []string{root, empty, link, string(filepath.Separator)}) {
		t.Fatalf("chosen folders = %q, cancelled = %t", selected, cancelled)
	}
	for _, entry := range p.Files {
		if entry.Name == ".." || !entry.Directory {
			t.Fatalf("unexpected root entry %+v", entry)
		}
	}
}

func TestFilesAbsolutePathWithTrailingSeparator(t *testing.T) {
	root := t.TempDir()
	p := filepicker.New(root + string(filepath.Separator))
	if p.Dir != root || len(p.Files) != 1 || p.Files[0].Path != filepath.Dir(root) {
		t.Fatalf("unexpected start %+v", p)
	}
	p.Parent()
	if p.Dir != filepath.Dir(root) {
		t.Fatalf("Backspace returned %q", p.Dir)
	}
}

func TestFilesOptionalHostCallbacks(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	p := filepicker.New(root)
	host := filepicker.Actions{}
	p.Input(filepicker.Next, host)
	p.Input(filepicker.Select, host)
	p.Input(filepicker.CurrentDirectory, host)
	p.Input(filepicker.Cancel, host)
	if p.Dir != root || p.FilesList.Selected != 1 {
		t.Fatalf("unhandled actions changed the listing %+v", p)
	}
}

func TestFilesOpenRetry(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "notes.txt")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	p := filepicker.New(root)
	p.Move(1)
	var attempts int
	host := filepicker.Actions{
		OpenFile: func(got string) error {
			if got != path {
				t.Fatalf("selected %q, want %q", got, path)
			}
			attempts++
			if attempts == 1 {
				return errors.New("retry")
			}
			return nil
		},
	}
	p.Input(filepicker.Select, host)
	if p.Diagnostic != "retry" || p.FilesList.Selected != 1 {
		t.Fatalf("failed open left %+v", p)
	}
	p.Input(filepicker.Select, host)
	if attempts != 2 || p.Diagnostic != "" || p.FilesList.Selected != 1 {
		t.Fatalf("successful retry left %+v after %d attempts", p, attempts)
	}
	host.OpenFile = func(string) error {
		p.Open(filepath.Join(root, "missing"), filepicker.Policy[struct{}]{})
		return nil
	}
	p.Input(filepicker.Select, host)
	if p.Dir != "" || !strings.Contains(p.Diagnostic, "missing") {
		t.Fatalf("host navigation lost its diagnostic: %+v", p)
	}
}

func TestFilesPickerReservedKeys(t *testing.T) {
	for _, key := range []rune{'c', 'h'} {
		view := filepicker.FilePickerView[struct{}]{
			Picker: filepicker.New(t.TempDir()), Pane: "picker",
			Current: &filepicker.DirectoryBinding{Key: key, Hint: "Choose"},
		}
		var installed []any
		err := view.Bind(func(_ string, key any, _ gocui.Modifier, _ func(*gocui.Gui, *gocui.View) error) error {
			installed = append(installed, key)
			return nil
		})
		if err == nil || len(installed) != 0 {
			t.Errorf("reserved %q returned %v and installed %v", key, err, installed)
		}
	}
}

func TestFavoritePickerRows(t *testing.T) {
	root := t.TempDir()
	link := filepath.Join(root, "link")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	var p filepicker.FilePickerPresenter[struct{}]
	policy := filepicker.Policy[struct{}]{FoldersOnly: true, Favorites: true}
	p.Open(filepath.Join(root, "missing"), policy)
	if len(p.Files) != 0 || p.Diagnostic == "" {
		t.Fatal("failed read created rows")
	}
	p.Open(root, policy)
	if len(p.Files) != 3 || p.Files[0].Name != "." || p.Files[0].Path != root || p.Files[1].Name != ".." || p.FilesList.Selected != 1 {
		t.Fatalf("initial rows = %+v, selection = %+v", p.Files, p.FilesList)
	}
	p.Move(-1)
	p.Select()
	if p.Dir != root || p.FilesList.Selected != 0 {
		t.Fatal("refresh lost current directory selection")
	}
	p.Move(2)
	p.Select()
	if p.Dir != link || p.FilesList.Selected != 1 {
		t.Fatal("navigation lost link spelling or initial parent")
	}
	if err := p.Browse(filepath.Join(link, "missing")); err == nil || p.Dir != link || p.FilesList.Selected != 1 {
		t.Fatal("failed browse changed the previous listing")
	}
	p.Open(string(filepath.Separator), policy)
	if p.Files[0].Name != "." || p.FilesList.Selected != 0 || p.Files[1].Name == ".." {
		t.Fatal("root should start with the current directory only")
	}
}

func TestFavoritePickerBindings(t *testing.T) {
	for _, key := range []rune{'b', 'B'} {
		var p filepicker.FilePickerPresenter[struct{}]
		p.Open(t.TempDir(), filepicker.Policy[struct{}]{Favorites: true})
		view := filepicker.FilePickerView[struct{}]{Picker: &p, Pane: "picker", Current: &filepicker.DirectoryBinding{Key: key, Hint: "Choose"}}
		var installed []any
		bind := func(_ string, key any, _ gocui.Modifier, _ func(*gocui.Gui, *gocui.View) error) error {
			installed = append(installed, key)
			return nil
		}
		if err := view.Bind(bind); err == nil || len(installed) != 0 {
			t.Fatalf("collision for %q installed %v, %v", key, installed, err)
		}
		view.Picker = &filepicker.FilePickerPresenter[struct{}]{}
		view.Favorites = true
		if err := view.Bind(bind); err == nil || len(installed) != 0 {
			t.Fatalf("pre-open collision for %q installed %v, %v", key, installed, err)
		}
		view.Favorites = false
		view.Picker = filepicker.New(t.TempDir())
		if err := view.Bind(bind); err != nil {
			t.Fatalf("plain host %q = %v", key, err)
		}
		p.Input(filepicker.AddFavorite, filepicker.Actions{})
		p.Input(filepicker.ShowFavorites, filepicker.Actions{})
		if p.Diagnostic != "" || p.FilesList.Selected != 1 {
			t.Fatal("omitted callbacks changed picker")
		}
	}
}
