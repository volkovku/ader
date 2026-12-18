package tui

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"ader/internal/history"
	"ader/internal/library"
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
	d := bookDialog{
		libraries:     []library.RegistryEntry{{Name: "Stale", Path: root}},
		librariesList: openList{selected: 2, top: 1},
		registry: libraryRegistryStub{list: func(ctx context.Context) ([]library.RegistryEntry, error) {
			if ctx != context.Background() {
				t.Errorf("List context = %v, want background context", ctx)
			}
			return entries, nil
		}},
	}
	if err := d.loadLibraries(); err != nil {
		t.Fatal(err)
	}
	if len(d.libraries) != 0 || d.librariesList != (openList{}) {
		t.Fatalf("empty registry left entries %v and list position %+v", d.libraries, d.librariesList)
	}
	entries = []library.RegistryEntry{tab, lower, unnamed, space, alpha}
	if err := d.loadLibraries(); err != nil {
		t.Fatal(err)
	}
	want := []library.RegistryEntry{alpha, unnamed, space, tab, lower}
	if !slices.Equal(d.libraries, want) {
		t.Fatalf("registry order = %v, want %v", d.libraries, want)
	}
	for i, label := range []string{"A", "DIR: " + unnamed.Path, "Same name", "Same name", "a"} {
		if got := libraryLabel(d.libraries[i]); got != label {
			t.Errorf("library label %d = %q, want %q", i, got, label)
		}
	}
}

func TestTC02_SaveCapturesCurrentDirectoryAndAddsSortedEntry(t *testing.T) {
	dir := t.TempDir()
	subfolder := filepath.Join(dir, "subfolder")
	old := library.RegistryEntry{Name: "Zulu", Path: filepath.Dir(dir)}
	want := library.RegistryEntry{Name: " Русский 界 ", Path: dir}
	list := openList{selected: 1, top: 1}
	d := bookDialog{
		active:    true,
		tab:       filesTab,
		tabs:      []bookTab{filesTab, librariesTab},
		dir:       dir,
		files:     []fileEntry{{name: ".."}, {name: "subfolder", path: subfolder, directory: true}},
		filesList: list,
		libraries: []library.RegistryEntry{old},
		registry: libraryRegistryStub{add: func(ctx context.Context, path, name string) error {
			if ctx != context.Background() {
				t.Errorf("Add context = %v, want background context", ctx)
			}
			if got := (library.RegistryEntry{Name: name, Path: path}); got != want {
				t.Errorf("Add entry = %+v, want %+v", got, want)
			}
			return nil
		}},
	}
	d.beginLibraryAdd()
	m := d.libraryAdd
	if m == nil || m.path != dir || m.name != "" {
		t.Fatalf("new modal = %+v, want current directory %q and empty name", m, dir)
	}
	m.edit(gocui.KeySpace, 0)
	for _, ch := range "Русский 界 文" {
		if ch == ' ' {
			m.edit(gocui.KeySpace, 0)
		} else {
			m.edit(0, ch)
		}
	}
	m.edit(gocui.KeyBackspace, 0)
	if !d.saveLibraryAdd() || d.libraryAdd != nil {
		t.Fatalf("successful write left modal %+v", d.libraryAdd)
	}
	if got := d.libraries; !slices.Equal(got, []library.RegistryEntry{want, old}) {
		t.Fatalf("registry entries = %+v, want %+v followed by %+v", got, want, old)
	}
	if d.tab != filesTab || d.dir != dir || d.filesList != list {
		t.Fatalf("File System changed to tab %v, directory %q, list %+v", d.tab, d.dir, d.filesList)
	}
}

func TestTC03_SaveUnnamedAndCancelDraft(t *testing.T) {
	dir := t.TempDir()
	var added []library.RegistryEntry
	d := bookDialog{
		active: true,
		tab:    filesTab,
		tabs:   []bookTab{filesTab},
		dir:    dir,
		registry: libraryRegistryStub{add: func(_ context.Context, path, name string) error {
			added = append(added, library.RegistryEntry{Name: name, Path: path})
			return nil
		}},
	}
	d.beginLibraryAdd()
	if !d.saveLibraryAdd() || d.libraryAdd != nil {
		t.Fatal("saving the empty name did not close the modal")
	}
	if !slices.Equal(d.tabs, []bookTab{filesTab, librariesTab}) || d.tab != filesTab {
		t.Fatalf("tabs after first write = %v, selected %v", d.tabs, d.tab)
	}
	want := []library.RegistryEntry{{Path: dir}}
	if !slices.Equal(d.libraries, want) {
		t.Fatalf("in-memory libraries = %+v, want %+v", d.libraries, want)
	}
	if got := libraryLabel(d.libraries[0]); got != "DIR: "+dir {
		t.Fatalf("unnamed entry label = %q, want %q", got, "DIR: "+dir)
	}

	d.beginLibraryAdd()
	if d.libraryAdd == nil {
		t.Fatal("second registration did not open")
	}
	d.libraryAdd.edit(0, 'x')
	d.cancelLibraryAdd()
	if d.libraryAdd != nil || !slices.Equal(d.libraries, want) || !slices.Equal(added, want) {
		t.Fatalf("after cancellation modal = %+v, libraries = %+v, writes = %+v, want one unnamed registration", d.libraryAdd, d.libraries, added)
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
	d := bookDialog{
		active: true,
		tab:    filesTab,
		tabs:   []bookTab{filesTab},
		dir:    dir,
		registry: libraryRegistryStub{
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
		},
	}
	d.beginLibraryAdd()
	m := d.libraryAdd
	if m == nil {
		t.Fatal("registration did not open")
	}
	m.edit(0, '界')
	if d.saveLibraryAdd() || d.libraryAdd != m || m.name != "界" || m.path != dir || m.message != writeErr.Error() {
		t.Fatalf("failed write left modal %+v, want captured directory, original name and %q", d.libraryAdd, writeErr)
	}
	if len(d.libraries) != 0 || !slices.Equal(d.tabs, []bookTab{filesTab}) {
		t.Fatalf("failed write changed libraries %v or tabs %v", d.libraries, d.tabs)
	}
	m.edit(0, 'x')
	if m.message != "" {
		t.Fatalf("editing left error %q", m.message)
	}
	d.dir = filepath.Join(dir, "other")
	if !d.saveLibraryAdd() || d.libraryAdd != nil {
		t.Fatal("successful retry did not close the modal")
	}
	want := []library.RegistryEntry{{Name: "界", Path: dir}, {Name: "界x", Path: dir}}
	if !slices.Equal(adds, want) {
		t.Fatalf("write attempts = %+v, want %+v", adds, want)
	}
	if err := d.loadLibraries(); !errors.Is(err, readErr) {
		t.Fatalf("failed load returned %v, want %v", err, readErr)
	}
	if len(d.libraries) != 0 || d.librariesList != (openList{}) {
		t.Fatalf("failed load left entries %v and list position %+v", d.libraries, d.librariesList)
	}

	r := reader{workingDir: dir, opener: d}
	r.opener.dir = dir
	if err := r.showBookDialog(nil, nil); err != nil {
		t.Fatal(err)
	}
	if !r.opener.active || r.opener.message != readErr.Error() || !slices.Equal(r.opener.tabs, []bookTab{filesTab}) {
		t.Fatalf("opening with unreadable registry left dialog activity %t, message %q and tabs %v",
			r.opener.active, r.opener.message, r.opener.tabs)
	}
	r.opener.dir = filepath.Join(dir, "missing")
	if err := r.showBookDialog(nil, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.opener.message, r.opener.dir) {
		t.Fatalf("directory error was not shown in message %q", r.opener.message)
	}
	r.opener.dir = dir
	r.opener.librariesList = openList{selected: 2, top: 1}
	listErr = nil
	if err := r.showBookDialog(nil, nil); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.opener.libraries, want[1:]) || r.opener.librariesList != (openList{}) ||
		!slices.Equal(r.opener.tabs, []bookTab{filesTab, librariesTab}) || r.opener.message != "" {
		t.Fatalf("reopened dialog has entries %v, position %+v, tabs %v and message %q",
			r.opener.libraries, r.opener.librariesList, r.opener.tabs, r.opener.message)
	}
}

func TestTC05_ChapterSearchAndIndependentLibraryNavigation(t *testing.T) {
	r := reader{bookPath: "/book/current.txt", loaded: true}
	d := &r.opener
	d.active, d.tab = true, chaptersTab
	d.chapters.searching = true
	r.editChapterSearch(nil, 0, 'a', gocui.ModNone)
	if d.chapters.query != "a" || d.libraryAdd != nil {
		t.Fatalf("chapter search query = %q, modal = %+v", d.chapters.query, d.libraryAdd)
	}

	d.tab = filesTab
	d.beginLibraryAdd()
	if d.libraryAdd != nil || d.message != "No current directory" {
		t.Fatalf("missing directory left modal %+v and message %q", d.libraryAdd, d.message)
	}

	d.recents = []history.RecentBook{{Path: "/book/recent.txt"}}
	d.files = []fileEntry{{name: "current.txt"}}
	d.libraries = []library.RegistryEntry{
		{Name: "Alpha", Path: "/library/alpha"},
		{Name: "界面測試", Path: "/library/beta"},
	}
	d.dir, d.message = t.TempDir(), ""
	for _, tab := range []bookTab{recentsTab, librariesTab} {
		d.tab = tab
		d.beginLibraryAdd()
		if d.libraryAdd != nil || d.message != "" || d.tab != tab {
			t.Fatalf("add action on tab %v left modal %+v, message %q and tab %v", tab, d.libraryAdd, d.message, d.tab)
		}
	}

	d.tab = librariesTab
	d.move(1)
	if d.librariesList.selected != 1 || d.filesList.selected != 0 || d.recentsList.selected != 0 {
		t.Fatalf("moving in Libraries left selections: libraries %+v, files %+v, recents %+v", d.librariesList, d.filesList, d.recentsList)
	}
	if err := r.selectBook(nil); err != nil {
		t.Fatal(err)
	}
	if r.bookPath != "/book/current.txt" || !r.loaded || d.tab != librariesTab ||
		d.librariesList.selected != 1 || d.message != "" || !d.active {
		t.Fatalf("Enter changed book %q, tab %v, selection %+v, message %q, or dialog activity %t",
			r.bookPath, d.tab, d.librariesList, d.message, d.active)
	}

	g := &gocui.Gui{}
	view, err := g.SetView(openView, 0, 0, 8, 3)
	if err != gocui.ErrUnknownView {
		t.Fatalf("creating in-memory view returned %v", err)
	}
	d.drawBookList(g, view, 1, gocui.ColorDefault)
	rows := view.BufferLines()
	if len(rows) != 2 || !strings.HasPrefix(rows[0], " "+paneCells("界")) || strings.Contains(rows[0], "測") {
		t.Fatalf("narrow Libraries view rows = %q, want one clipped wide-character label and the bottom margin", rows)
	}
	if d.librariesList.top != 1 || d.filesList.top != 0 || d.recentsList.top != 0 {
		t.Fatalf("rendering Libraries left scroll origins: libraries %+v, files %+v, recents %+v", d.librariesList, d.filesList, d.recentsList)
	}
}

func TestTC06_ModalPathScrollFitsAndWraps(t *testing.T) {
	path := filepath.Join(t.TempDir(), "界面試験")
	const width = 4
	m := libraryAddDialog{path: path, pathScroll: &fileScroll{path: path, text: path, width: width}}
	scroll := m.pathScroll
	first := m.pathLine(width)
	if !strings.HasPrefix(path, first) || first == "" || runewidth.StringWidth(first) > width {
		t.Fatalf("first path segment = %q, want clipped prefix of %q in %d cells", first, path, width)
	}
	last := first
	for i := 0; i < utf8.RuneCountInString(path) && !scroll.atEnd(); i++ {
		scroll.advance()
		last = m.pathLine(width)
		if !utf8.ValidString(last) || runewidth.StringWidth(last) > width {
			t.Fatalf("path segment %q is invalid or exceeds %d cells", last, width)
		}
	}
	if !scroll.atEnd() || last == first || last != "試験" {
		t.Fatalf("final path segment = %q, want %q", last, "試験")
	}
	scroll.advance()
	if got := m.pathLine(width); got != first {
		t.Fatalf("wrapped path segment = %q, want %q", got, first)
	}
	if got := m.pathLine(runewidth.StringWidth(path)); got != path || m.path != path {
		t.Fatalf("full-width segment = %q, captured path = %q, want %q", got, m.path, path)
	}
}

func TestTC07_ModalEditorConsumesPrintableShortcuts(t *testing.T) {
	m := &libraryAddDialog{}
	r := reader{opener: bookDialog{active: true, tab: filesTab, libraryAdd: m}}
	const readerShortcuts = "oqltsjk"
	for _, ch := range readerShortcuts {
		handler := r.readerKey(ch, func(*gocui.Gui, *gocui.View) error {
			t.Fatalf("shortcut %q ran its reader action with the add modal active", ch)
			return nil
		})
		if err := r.withoutNarrationModal(handler)(nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.withoutNarrationModal(r.toggleHelp)(nil, nil); err != nil {
		t.Fatal(err)
	}
	if r.helpOpen {
		t.Fatal("help opened while editing the library name")
	}
	for _, ch := range "chma" {
		m.edit(0, ch)
	}
	if err := r.toggleNarrationPause(nil, nil); err != nil {
		t.Fatal(err)
	}
	m.edit(0, '界')
	m.edit(0, '文')
	m.edit(gocui.KeyBackspace2, 0)
	for _, key := range []gocui.Key{
		gocui.KeyArrowUp, gocui.KeyArrowDown, gocui.KeyArrowLeft, gocui.KeyArrowRight,
		gocui.KeyPgup, gocui.KeyPgdn, gocui.KeyTab,
	} {
		m.edit(key, 0)
	}
	m.edit(0, '\n')
	if want := readerShortcuts + "?chma 界"; m.name != want {
		t.Fatalf("name = %q, want %q", m.name, want)
	}
}

func TestTC08_LibraryFormRowsAndNameCursor(t *testing.T) {
	const columns = 30
	const namePrefix = " Name:      "
	const pathPrefix = " Directory: "
	const fieldWidth = columns - len(namePrefix) - 1
	m := libraryAddDialog{path: "/books"}
	g := &gocui.Gui{}
	view, err := g.SetView(libraryAddView, 0, 0, columns+1, 6)
	if err != gocui.ErrUnknownView {
		t.Fatalf("creating in-memory view returned %v", err)
	}

	check := func(nameField, message string, cursorX int) {
		t.Helper()
		view.Clear()
		if err := m.drawForm(view); err != nil {
			t.Fatal(err)
		}
		want := []string{"", namePrefix + nameField, "", pathPrefix + m.path, message}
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
	m.edit(0, '界')
	m.message = "registry write failed"
	check(paneCells("界")+strings.Repeat(" ", fieldWidth-2), " "+m.message, len(namePrefix)+2)
}

func TestTC09_CompactLibraryFormKeepsLabelsAndRestartsPathScroll(t *testing.T) {
	const compactWidth = 15
	const namePrefix = " N: "
	const pathPrefix = " D: "
	g := &gocui.Gui{}
	m := libraryAddDialog{path: "/abcdefghijklmnop/界面", name: "界0123456789"}

	draw := func(columns int) *gocui.View {
		t.Helper()
		view, err := g.SetView(libraryAddView, 0, 0, columns+1, 6)
		if err != nil && err != gocui.ErrUnknownView {
			t.Fatal(err)
		}
		view.Clear()
		if err := m.drawForm(view); err != nil {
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
	scroll := m.pathScroll
	if scroll == nil {
		t.Fatal("overlong path has no scroll state")
	}
	scroll.advance()
	check(draw(compactWidth), "0123456789", "abcdefghij")
	check(draw(bookDialogMinWidth-2), "9", "/")
	if m.pathScroll == nil || m.pathScroll == scroll || m.pathScroll.offset != 0 {
		t.Errorf("resized path scroll = %+v, want fresh state at the start", m.pathScroll)
	}
	if m.name != "界0123456789" || m.path != "/abcdefghijklmnop/界面" {
		t.Errorf("rendering changed stored name to %q or path to %q", m.name, m.path)
	}

	const minimumColumns = bookDialogMinWidth - 2
	m.name = ""
	view = draw(minimumColumns)
	emptyRow := libraryFormRow(view, 1)
	if emptyRow != namePrefix+" " {
		t.Errorf("empty name row = %q, want %q", emptyRow, namePrefix+" ")
	}
	if x, y := view.Cursor(); x != len(namePrefix) || y != 1 {
		t.Errorf("empty name cursor = (%d, %d), want (%d, 1)", x, y, len(namePrefix))
	}

	m.edit(0, '界')
	view = draw(minimumColumns)
	wideRow := strings.TrimRight(libraryFormRow(view, 1), " ")
	value, hasLabel := strings.CutPrefix(wideRow, namePrefix)
	if !hasLabel || wideRow == emptyRow || runewidth.StringWidth(value) != 1 {
		t.Errorf("name row with wide rune = %q, want label and visible one-cell value distinct from %q", wideRow, emptyRow)
	}
	if x, y := view.Cursor(); x != minimumColumns-1 || y != 1 {
		t.Errorf("wide name cursor = (%d, %d), want (%d, 1)", x, y, minimumColumns-1)
	}
	if m.name != "界" {
		t.Errorf("rendered name changed stored name to %q, want %q", m.name, "界")
	}

	const decomposedPath = "/a\u0338\u0338\u0338\u0338\u0338\u0338\u0338\u0338\u0338bcdefghijklmnop"
	m.path = decomposedPath
	view = draw(compactWidth)
	pathRow := strings.TrimRight(libraryFormRow(view, 3), " ")
	// Each rune in the gocui buffer occupies a position before termbox paints it.
	if !strings.HasPrefix(pathRow, pathPrefix+"/") || utf8.RuneCountInString(pathRow) > compactWidth-1 {
		t.Errorf("directory row with combining marks = %q, want label and path within %d buffer columns", pathRow, compactWidth-1)
	}
	if m.path != decomposedPath {
		t.Errorf("rendered path changed stored path to %q, want %q", m.path, decomposedPath)
	}
}

func TestTC10_LibraryInputBackgroundUsesThemeAndFallback(t *testing.T) {
	dark := themes[themeIndexForID(defaultThemeID)]
	light := themes[themeIndexForID("gruvbox-light")]
	for _, tc := range []struct {
		name       string
		foreground gocui.Attribute
		background gocui.Attribute
		want       gocui.Attribute
	}{
		{dark.Name, dark.FooterText, dark.FooterBackground, xterm(239)},
		{light.Name, light.FooterText, light.FooterBackground, xterm(181)},
		{"basic white on black", gocui.ColorWhite, gocui.ColorBlack, xterm(236)},
		{"basic bright white on black", xterm(15), gocui.ColorBlack, xterm(236)},
		{"basic black on black", gocui.ColorBlack, gocui.ColorBlack, xterm(239)},
		{"terminal default", gocui.ColorDefault, gocui.ColorDefault, xterm(239)},
		{"styled foreground", gocui.AttrBold | xterm(231), xterm(237), xterm(239)},
		{"matching background", xterm(237), xterm(237), xterm(239)},
		{"matching fallback", xterm(239), xterm(239), xterm(237)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := libraryInputBackground(tc.foreground, tc.background); got != tc.want {
				t.Errorf("background for foreground %d and background %d = %d, want %d", tc.foreground, tc.background, got, tc.want)
			}
		})
	}
}

func libraryFormRow(view *gocui.View, row int) string {
	rows := view.BufferLines()
	if row >= len(rows) {
		return ""
	}
	return rows[row]
}
