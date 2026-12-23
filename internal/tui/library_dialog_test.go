package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"ader/internal/history"
	"ader/internal/library"
	"ader/internal/tui/bookdialog"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

type libraryRegistryStub struct {
	add  func(context.Context, string, string) error
	list func(context.Context) ([]library.RegistryEntry, error)
}

func (s libraryRegistryStub) Add(ctx context.Context, path, name string) error {
	return s.add(ctx, path, name)
}

func (s libraryRegistryStub) List(ctx context.Context) ([]library.RegistryEntry, error) {
	return s.list(ctx)
}

func TestTC01_LoadLibrariesSortsDisplayedLabels(t *testing.T) {
	root := t.TempDir()
	alpha := library.RegistryEntry{Name: "A", Path: filepath.Join(root, "first")}
	unnamed := library.RegistryEntry{Path: filepath.Join(root, "unnamed")}
	space := library.RegistryEntry{Name: "Same name", Path: filepath.Join(root, "a")}
	tab := library.RegistryEntry{Name: "Same\tname", Path: filepath.Join(root, "z")}
	lower := library.RegistryEntry{Name: "a", Path: filepath.Join(root, "last")}
	var entries []library.RegistryEntry
	d := bookDialog{BookLibrariesPresenter: LibrariesPresenter{Libraries: []library.RegistryEntry{{Name: "Stale", Path: root}}, LibrariesList: OpenList{Selected: 2, Top: 1}, Registry: libraryRegistryStub{list: func(ctx context.Context) ([]library.RegistryEntry, error) {
		if ctx != context.Background() {
			t.Errorf("List context = %v, want background context", ctx)
		}
		return entries, nil
	}}},
	}
	if err := d.LoadLibraries(); err != nil {
		t.Fatal(err)
	}
	if len(d.Libraries) != 0 || d.LibrariesList != (OpenList{}) {
		t.Fatalf("empty registry left entries %v and list position %+v", d.Libraries, d.LibrariesList)
	}
	entries = []library.RegistryEntry{tab, lower, unnamed, space, alpha}
	if err := d.LoadLibraries(); err != nil {
		t.Fatal(err)
	}
	want := []library.RegistryEntry{alpha, unnamed, space, tab, lower}
	if !slices.Equal(d.Libraries, want) {
		t.Fatalf("registry order = %v, want %v", d.Libraries, want)
	}
	for i, label := range []string{"A", "DIR: " + unnamed.Path, "Same name", "Same name", "a"} {
		if got := LibraryLabel(d.Libraries[i]); got != label {
			t.Errorf("library label %d = %q, want %q", i, got, label)
		}
	}
}

func TestTC02_SaveCapturesCurrentDirectoryAndAddsSortedEntry(t *testing.T) {
	dir := t.TempDir()
	subfolder := filepath.Join(dir, "subfolder")
	old := library.RegistryEntry{Name: "Zulu", Path: filepath.Dir(dir)}
	want := library.RegistryEntry{Name: " Русский 界 ", Path: dir}
	list := OpenList{Selected: 1, Top: 1}
	d := bookDialog{BookLibrariesPresenter: LibrariesPresenter{Libraries: []library.RegistryEntry{old}, Registry: libraryRegistryStub{add: func(ctx context.Context, path, name string) error {
		if ctx != context.Background() {
			t.Errorf("Add context = %v, want background context", ctx)
		}
		if got := (library.RegistryEntry{Name: name, Path: path}); got != want {
			t.Errorf("Add entry = %+v, want %+v", got, want)
		}
		return nil
	}}}, BookFilesPresenter: BookFilesPresenter{Dir: dir, Files: []FileEntry{{Name: ".."}, {Name: "subfolder", Path: subfolder, Directory: true}}, FilesList: list},
		Active: true,
		Tab:    FilesTab,
		Tabs:   []BookTab{FilesTab, LibrariesTab},
	}
	d.BeginLibraryAdd()
	m := d.LibraryAdd
	if m == nil || m.Path != dir || m.Name != "" {
		t.Fatalf("new modal = %+v, want current directory %q and empty name", m, dir)
	}
	m.Edit(gocui.KeySpace, 0)
	for _, ch := range "Русский 界 文" {
		if ch == ' ' {
			m.Edit(gocui.KeySpace, 0)
		} else {
			m.Edit(0, ch)
		}
	}
	m.Edit(gocui.KeyBackspace, 0)
	if !d.SaveLibraryAdd() || d.LibraryAdd != nil {
		t.Fatalf("successful write left modal %+v", d.LibraryAdd)
	}
	if got := d.Libraries; !slices.Equal(got, []library.RegistryEntry{want, old}) {
		t.Fatalf("registry entries = %+v, want %+v followed by %+v", got, want, old)
	}
	if d.Tab != FilesTab || d.Dir != dir || d.FilesList != list {
		t.Fatalf("File System changed to tab %v, directory %q, list %+v", d.Tab, d.Dir, d.FilesList)
	}
}

func TestTC03_SaveUnnamedAndCancelDraft(t *testing.T) {
	dir := t.TempDir()
	var added []library.RegistryEntry
	d := bookDialog{BookLibrariesPresenter: LibrariesPresenter{Registry: libraryRegistryStub{add: func(_ context.Context, path, name string) error {
		added = append(added, library.RegistryEntry{Name: name, Path: path})
		return nil
	}}}, BookFilesPresenter: BookFilesPresenter{Dir: dir},
		Active: true,
		Tab:    FilesTab,
		Tabs:   []BookTab{FilesTab},
	}
	d.BeginLibraryAdd()
	if !d.SaveLibraryAdd() || d.LibraryAdd != nil {
		t.Fatal("saving the empty name did not close the modal")
	}
	if !slices.Equal(d.Tabs, []BookTab{FilesTab, LibrariesTab}) || d.Tab != FilesTab {
		t.Fatalf("tabs after first write = %v, selected %v", d.Tabs, d.Tab)
	}
	want := []library.RegistryEntry{{Path: dir}}
	if !slices.Equal(d.Libraries, want) {
		t.Fatalf("in-memory libraries = %+v, want %+v", d.Libraries, want)
	}
	if got := LibraryLabel(d.Libraries[0]); got != "DIR: "+dir {
		t.Fatalf("unnamed entry label = %q, want %q", got, "DIR: "+dir)
	}

	d.BeginLibraryAdd()
	if d.LibraryAdd == nil {
		t.Fatal("second registration did not open")
	}
	d.LibraryAdd.Edit(0, 'x')
	d.CancelLibraryAdd()
	if d.LibraryAdd != nil || !slices.Equal(d.Libraries, want) || !slices.Equal(added, want) {
		t.Fatalf("after cancellation modal = %+v, libraries = %+v, writes = %+v, want one unnamed registration", d.LibraryAdd, d.Libraries, added)
	}
}

func TestTC04_FailedWriteCanRetryAndFailedLoadClearsOldEntries(t *testing.T) {
	writeErr := errors.New("registry write failed")
	readErr := errors.New("registry read failed")
	dir := t.TempDir()
	state := t.TempDir()
	for _, key := range []string{"XDG_STATE_HOME", "LOCALAPPDATA", "HOME", "USERPROFILE"} {
		t.Setenv(key, state)
	}
	var listErr error = readErr
	var adds []library.RegistryEntry
	d := bookDialog{BookLibrariesPresenter: LibrariesPresenter{Registry: libraryRegistryStub{
		add: func(_ context.Context, path, name string) error {
			adds = append(adds, library.RegistryEntry{Name: name, Path: path})
			if len(adds) == 1 {
				return writeErr
			}
			return nil
		},
		list: func(context.Context) ([]library.RegistryEntry, error) {
			if listErr != nil {
				return nil, listErr
			}
			return adds[1:], nil
		},
	}}, BookFilesPresenter: BookFilesPresenter{Dir: dir},
		Active: true,
		Tab:    FilesTab,
		Tabs:   []BookTab{FilesTab},
	}
	d.BeginLibraryAdd()
	m := d.LibraryAdd
	if m == nil {
		t.Fatal("registration did not open")
	}
	m.Edit(0, '界')
	if d.SaveLibraryAdd() || d.LibraryAdd != m || m.Name != "界" || m.Path != dir || m.Message != writeErr.Error() {
		t.Fatalf("failed write left modal %+v, want captured directory, original name and %q", d.LibraryAdd, writeErr)
	}
	if len(d.Libraries) != 0 || !slices.Equal(d.Tabs, []BookTab{FilesTab}) {
		t.Fatalf("failed write changed libraries %v or tabs %v", d.Libraries, d.Tabs)
	}
	m.Edit(0, 'x')
	if m.Message != "" {
		t.Fatalf("editing left error %q", m.Message)
	}
	d.Dir = filepath.Join(dir, "other")
	if !d.SaveLibraryAdd() || d.LibraryAdd != nil {
		t.Fatal("successful retry did not close the modal")
	}
	want := []library.RegistryEntry{{Name: "界", Path: dir}, {Name: "界x", Path: dir}}
	if !slices.Equal(adds, want) {
		t.Fatalf("write attempts = %+v, want %+v", adds, want)
	}
	if err := d.LoadLibraries(); !errors.Is(err, readErr) {
		t.Fatalf("failed load returned %v, want %v", err, readErr)
	}
	if len(d.Libraries) != 0 || d.LibrariesList != (OpenList{}) {
		t.Fatalf("failed load left entries %v and list position %+v", d.Libraries, d.LibrariesList)
	}

	r := AppPresenter{workingDir: dir, opener: d}
	r.opener.Dir = dir
	if err := terminalForTest(&r).showBookDialog(nil, nil); err != nil {
		t.Fatal(err)
	}
	if !r.opener.Active || r.opener.Message() != readErr.Error() || !slices.Equal(r.opener.Tabs, []BookTab{FilesTab}) {
		t.Fatalf("opening with unreadable registry left dialog activity %t, message %q and tabs %v",
			r.opener.Active, r.opener.Message(), r.opener.Tabs)
	}
	r.opener.Dir = filepath.Join(dir, "missing")
	if err := terminalForTest(&r).showBookDialog(nil, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.opener.Message(), r.opener.Dir) {
		t.Fatalf("directory error was not shown in message %q", r.opener.Message())
	}
	r.opener.Dir = dir
	r.opener.LibrariesList = OpenList{Selected: 2, Top: 1}
	listErr = nil
	if err := terminalForTest(&r).showBookDialog(nil, nil); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.opener.Libraries, want[1:]) || r.opener.LibrariesList != (OpenList{}) ||
		!slices.Equal(r.opener.Tabs, []BookTab{FilesTab, LibrariesTab}) || r.opener.Message() != "" {
		t.Fatalf("reopened dialog has entries %v, position %+v, tabs %v and message %q",
			r.opener.Libraries, r.opener.LibrariesList, r.opener.Tabs, r.opener.Message())
	}
}

func TestTC05_IndependentLibraryNavigation(t *testing.T) {
	r := AppPresenter{}
	d := &r.opener
	d.Active, d.Tab = true, FilesTab
	d.BeginLibraryAdd()
	if d.LibraryAdd != nil || d.Message() != "No current directory" {
		t.Fatalf("missing directory left modal %+v and message %q", d.LibraryAdd, d.Message())
	}

	d.Recents = []history.RecentBook{{Path: "/book/recent.txt"}}
	d.Files = []FileEntry{{Name: "current.txt"}}
	d.Libraries = []library.RegistryEntry{
		{Name: "Alpha", Path: "/library/alpha"},
		{Name: "界面測試", Path: "/library/beta"},
	}
	d.Dir = t.TempDir()
	d.SetMessage("")
	for _, tab := range []BookTab{RecentsTab, LibrariesTab} {
		d.Tab = tab
		d.BeginLibraryAdd()
		if d.LibraryAdd != nil || d.Message() != "" || d.Tab != tab {
			t.Fatalf("add action on tab %v left modal %+v, message %q and tab %v", tab, d.LibraryAdd, d.Message(), d.Tab)
		}
	}

	d.Tab = LibrariesTab
	d.Move(1)
	if d.LibrariesList.Selected != 1 || d.FilesList.Selected != 0 || d.RecentsList.Selected != 0 {
		t.Fatalf("moving in Libraries left selections: libraries %+v, files %+v, recents %+v", d.LibrariesList, d.FilesList, d.RecentsList)
	}

	g := &gocui.Gui{}
	view, err := g.SetView(OpenView, 0, 0, 8, 3)
	if err != gocui.ErrUnknownView {
		t.Fatalf("creating in-memory view returned %v", err)
	}
	d.DrawBookList(g, view, 1, gocui.ColorDefault)
	rows := view.BufferLines()
	if len(rows) != 2 || !strings.HasPrefix(rows[0], " "+PaneCells("界")) || strings.Contains(rows[0], "測") {
		t.Fatalf("narrow Libraries view rows = %q, want one clipped wide-character label and the bottom margin", rows)
	}
	if d.LibrariesList.Top != 1 || d.FilesList.Top != 0 || d.RecentsList.Top != 0 {
		t.Fatalf("rendering Libraries left scroll origins: libraries %+v, files %+v, recents %+v", d.LibrariesList, d.FilesList, d.RecentsList)
	}
}

func TestTC07_ModalEditorConsumesPrintableShortcuts(t *testing.T) {
	m := &LibraryAddDialog{}
	r := AppPresenter{opener: bookDialog{Active: true, Tab: FilesTab, LibraryAdd: m}}
	const readerShortcuts = "oqltsjk"
	for _, ch := range readerShortcuts {
		handler := terminalForTest(&r).readerKey(ch, func(*gocui.Gui, *gocui.View) error {
			t.Fatalf("shortcut %q ran its reader action with the add modal active", ch)
			return nil
		})
		if err := terminalForTest(&r).withoutNarrationModal(handler)(nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := terminalForTest(&r).withoutNarrationModal(terminalForTest(&r).toggleHelp)(nil, nil); err != nil {
		t.Fatal(err)
	}
	if r.HelpOpen {
		t.Fatal("help opened while editing the library name")
	}
	for _, ch := range "chma" {
		m.Edit(0, ch)
	}
	if err := terminalForTest(&r).toggleNarrationPause(nil, nil); err != nil {
		t.Fatal(err)
	}
	m.Edit(0, '界')
	m.Edit(0, '文')
	m.Edit(gocui.KeyBackspace2, 0)
	for _, key := range []gocui.Key{
		gocui.KeyArrowUp, gocui.KeyArrowDown, gocui.KeyArrowLeft, gocui.KeyArrowRight,
		gocui.KeyPgup, gocui.KeyPgdn, gocui.KeyTab,
	} {
		m.Edit(key, 0)
	}
	m.Edit(0, '\n')
	if want := readerShortcuts + "?chma 界"; m.Name != want {
		t.Fatalf("name = %q, want %q", m.Name, want)
	}
}

func TestTC08_LibraryFormRowsAndNameCursor(t *testing.T) {
	const columns = 30
	const namePrefix = " Name:      "
	const pathPrefix = " Directory: "
	const fieldWidth = columns - len(namePrefix) - 1
	m := LibraryAddDialog{Path: "/books"}
	g := &gocui.Gui{}
	view, err := g.SetView(libraryAddView, 0, 0, columns+1, 6)
	if err != gocui.ErrUnknownView {
		t.Fatalf("creating in-memory view returned %v", err)
	}

	check := func(nameField, message string, cursorX int) {
		t.Helper()
		view.Clear()
		if err := m.DrawForm(view); err != nil {
			t.Fatal(err)
		}
		want := []string{"", namePrefix + nameField, "", pathPrefix + m.Path, message}
		for row, expected := range want {
			got := libraryFormRow(view, row)
			if row != 1 {
				got = strings.TrimRight(got, " ")
			}
			if got != expected {
				t.Errorf("row %d = %q, want %q", row, got, expected)
			}
		}
		if x, y := view.Cursor(); x != cursorX || y != 1 {
			t.Errorf("cursor = (%d, %d), want (%d, 1)", x, y, cursorX)
		}
	}

	check(strings.Repeat(" ", fieldWidth), "", len(namePrefix))
	m.Edit(0, '界')
	m.Message = "registry write failed"
	check(PaneCells("界")+strings.Repeat(" ", fieldWidth-2), " "+m.Message, len(namePrefix)+2)
}

func TestTC09_CompactLibraryFormKeepsLabelsAndRestartsPathScroll(t *testing.T) {
	const compactWidth = 15
	const namePrefix = " N: "
	const pathPrefix = " D: "
	g := &gocui.Gui{}
	m := LibraryAddDialog{Path: "/abcdefghijklmnop/界面", Name: "界0123456789"}

	draw := func(columns int) *gocui.View {
		t.Helper()
		view, err := g.SetView(libraryAddView, 0, 0, columns+1, 6)
		if err != nil && err != gocui.ErrUnknownView {
			t.Fatal(err)
		}
		view.Clear()
		if err := m.DrawForm(view); err != nil {
			t.Fatal(err)
		}
		return view
	}
	check := func(view *gocui.View, name, path string) {
		t.Helper()
		if got := libraryFormRow(view, 1); got != namePrefix+name {
			t.Errorf("name row = %q, want %q", got, namePrefix+name)
		}
		if got := strings.TrimRight(libraryFormRow(view, 3), " "); got != pathPrefix+path {
			t.Errorf("directory row = %q, want %q", got, pathPrefix+path)
		}
		cols, _ := view.Size()
		if x, y := view.Cursor(); x != cols-1 || y != 1 {
			t.Errorf("cursor = (%d, %d), want (%d, 1)", x, y, cols-1)
		}
	}

	view := draw(compactWidth)
	check(view, "0123456789", "/abcdefghi")
	scroll := m.PathScroll
	if scroll == nil {
		t.Fatal("overlong path has no scroll state")
	}
	scroll.Advance()
	check(draw(compactWidth), "0123456789", "abcdefghij")
	check(draw(BookDialogMinWidth-2), "9", "/")
	if m.PathScroll == nil || m.PathScroll == scroll || m.PathScroll.Offset != 0 {
		t.Errorf("resized path scroll = %+v, want fresh state at the start", m.PathScroll)
	}
	if m.Name != "界0123456789" || m.Path != "/abcdefghijklmnop/界面" {
		t.Errorf("rendering changed stored name to %q or path to %q", m.Name, m.Path)
	}

	const minimumColumns = BookDialogMinWidth - 2
	m.Name = ""
	view = draw(minimumColumns)
	emptyRow := libraryFormRow(view, 1)
	if emptyRow != namePrefix+" " {
		t.Errorf("empty name row = %q, want %q", emptyRow, namePrefix+" ")
	}
	if x, y := view.Cursor(); x != len(namePrefix) || y != 1 {
		t.Errorf("empty name cursor = (%d, %d), want (%d, 1)", x, y, len(namePrefix))
	}

	m.Edit(0, '界')
	view = draw(minimumColumns)
	wideRow := strings.TrimRight(libraryFormRow(view, 1), " ")
	value, hasLabel := strings.CutPrefix(wideRow, namePrefix)
	if !hasLabel || wideRow == emptyRow || runewidth.StringWidth(value) != 1 {
		t.Errorf("name row with wide rune = %q, want label and visible one-cell value distinct from %q", wideRow, emptyRow)
	}
	if x, y := view.Cursor(); x != minimumColumns-1 || y != 1 {
		t.Errorf("wide name cursor = (%d, %d), want (%d, 1)", x, y, minimumColumns-1)
	}
	if m.Name != "界" {
		t.Errorf("rendered name changed stored name to %q, want %q", m.Name, "界")
	}

	const decomposedPath = "/a\u0338\u0338\u0338\u0338\u0338\u0338\u0338\u0338\u0338bcdefghijklmnop"
	m.Path = decomposedPath
	view = draw(compactWidth)
	pathRow := strings.TrimRight(libraryFormRow(view, 3), " ")
	// Each rune in the gocui buffer occupies a position before termbox paints it.
	if !strings.HasPrefix(pathRow, pathPrefix+"/") || utf8.RuneCountInString(pathRow) > compactWidth-1 {
		t.Errorf("directory row with combining marks = %q, want label and path within %d buffer columns", pathRow, compactWidth-1)
	}
	if m.Path != decomposedPath {
		t.Errorf("rendered path changed stored path to %q, want %q", m.Path, decomposedPath)
	}
}

func libraryFormRow(view *gocui.View, row int) string {
	rows := view.BufferLines()
	if row >= len(rows) {
		return ""
	}
	return rows[row]
}

func TestRegisteringLibraryPreservesSelectionOnInactiveTab(t *testing.T) {
	dir := t.TempDir()
	delta := library.RegistryEntry{Name: "Delta", Path: filepath.Join(dir, "delta")}
	beta := library.RegistryEntry{Name: "Beta", Path: filepath.Join(dir, "beta")}
	alpha := filepath.Join(dir, "alpha")
	if err := os.Mkdir(alpha, 0700); err != nil {
		t.Fatal(err)
	}
	dialog := bookDialog{
		Active: true, Tab: LibrariesTab, Tabs: []BookTab{FilesTab, LibrariesTab},
		BookFilesPresenter: BookFilesPresenter{Dir: alpha},
		BookLibrariesPresenter: LibrariesPresenter{
			Libraries: []library.RegistryEntry{beta, delta},
			Registry: libraryRegistryStub{add: func(_ context.Context, path, name string) error {
				if path != alpha || name != "Alpha" {
					t.Fatalf("registered %q as %q, want %q as Alpha", path, name, alpha)
				}
				return nil
			}},
		},
	}
	var opened library.RegistryEntry
	actions := bookdialog.Actions{
		InitialDirectory: alpha,
		SwitchTab:        func(BookTab) {},
		OpenLibrary: func(entry library.RegistryEntry) error {
			opened = entry
			return nil
		},
	}
	input := func(action BookDialogAction) {
		t.Helper()
		if err := dialog.Input(action, actions); err != nil {
			t.Fatal(err)
		}
	}
	input(NextBook)
	if got := dialog.Books().Selected; got != delta.Name {
		t.Fatalf("initial selected library = %q, want Delta", got)
	}
	input(NextBookTab)
	dialog.BeginLibraryAdd()
	for _, ch := range "Alpha" {
		dialog.LibraryAdd.EditText(ch, false)
	}
	if !dialog.SaveLibraryAdd() {
		t.Fatal("Alpha was not registered")
	}
	input(PreviousBookTab)
	if got := dialog.Books().Selected; got != delta.Name {
		t.Errorf("selected library after returning = %q, want Delta", got)
	}
	input(SelectBook)
	if opened.Path != delta.Path {
		t.Errorf("opened library path = %q, want %q", opened.Path, delta.Path)
	}
}
