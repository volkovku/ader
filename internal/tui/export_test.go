package tui_test

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"ader/internal/book"
	"ader/internal/bookexport"
	"ader/internal/bookfile"
	"ader/internal/history"
	"ader/internal/library"
	"ader/internal/tui"
	"ader/internal/tui/favorites"
)

func TestPresenterLibraryExportFB2(t *testing.T) {
	root := presenterHome(t)
	dir := t.TempDir()
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	reading := filepath.Join(root, "reading.fb2")
	write(reading, "<FictionBook><body><section><p>Reading now</p></section></body></FictionBook>")
	source := filepath.Join(dir, "source.fb2")
	const original = `<FictionBook><description><title-info>
		<author><nickname>Ivanov</nickname></author><book-title>Path</book-title>
		<lang>en</lang><sequence name="Roads" number="2"/>
		</title-info></description><body><section><p>First &amp; second</p><p>Путь</p></section></body></FictionBook>`
	write(source, original)
	write(filepath.Join(dir, "other.fb2"), `<FictionBook><description><title-info>
		<author><nickname>Adams</nickname></author><book-title>Path</book-title>
		</title-info></description><body><section><p>Other book</p></section></body></FictionBook>`)
	registry, err := library.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Add(context.Background(), dir, "Books"); err != nil {
		t.Fatal(err)
	}
	p, err := tui.NewAppPresenter(tui.StartupOptions{Path: reading, WorkingDir: dir, StartDir: root})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Resize(80, 24)
	before := p.Reading()
	recents, err := history.Recents()
	if err != nil || len(recents) != 1 {
		t.Fatalf("initial history = %+v, %v", recents, err)
	}
	for _, action := range []tui.BookDialogAction{tui.ShowLibrary, tui.SelectBook} {
		if err := p.BookDialog(action); err != nil {
			t.Fatal(err)
		}
	}
	input := func(action tui.LibraryAction) {
		t.Helper()
		if err := p.LibraryInput(action, 0); err != nil {
			t.Fatal(err)
		}
	}
	wait := func(ready func() bool) {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			p.ApplyPending()
			if ready() {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("library = %+v, export = %+v", p.Library(), p.Export())
	}
	for _, ch := range "Path" {
		if err := p.LibraryInput(tui.EditLibraryText, ch); err != nil {
			t.Fatal(err)
		}
	}
	wait(func() bool {
		s := p.Library()
		return !s.Searching && !s.Indexing && len(s.Results) == 2
	})
	input(tui.NextLibraryResult)
	input(tui.NextLibraryResult)
	origin := p.Library()
	if origin.Selected != "Ivanov. Roads #2. Path" || origin.Query != "Path" {
		t.Fatalf("selection = %+v", origin)
	}
	checkReturn := func() {
		t.Helper()
		if !reflect.DeepEqual(p.Library(), origin) || !reflect.DeepEqual(p.Export(), tui.ExportState{}) {
			t.Fatalf("return = %+v, export = %+v", p.Library(), p.Export())
		}
		if got, err := history.Recents(); err != nil || !reflect.DeepEqual(got, recents) || p.Reading() != before {
			t.Fatalf("reading = %+v, history = %+v, %v", p.Reading(), got, err)
		}
		if data, err := os.ReadFile(source); err != nil || string(data) != original {
			t.Fatalf("source = %q, %v", data, err)
		}
	}
	start := func() {
		t.Helper()
		input(tui.SelectLibraryResult)
		if p.Library().SelectedBookAction != "Open book" {
			t.Fatalf("initial action = %+v", p.Library())
		}
		input(tui.NextLibraryResult)
		if p.Library().SelectedBookAction != "Export" {
			t.Fatalf("expected Export after one Down, got %+v", p.Library())
		}
		input(tui.SelectLibraryResult)
		if s := p.Export(); s.Format != "FB2" || !slices.Equal(s.Formats, []string{"FB2", "FB2.ZIP", "EPUB", "MOBI"}) {
			t.Fatalf("format menu = %+v", s)
		}
		input(tui.SelectLibraryResult)
		if s := p.Export(); s.Directory != dir || len(s.Fields) != 0 {
			t.Fatalf("folder picker = %+v", s)
		}
		input(tui.SaveLibraryExport)
		wait(func() bool { return len(p.Export().Fields) > 0 })
		s := p.Export()
		if s.Focused != bookexport.File ||
			!slices.Equal(s.Fields, []bookexport.Field{"File", "Title", "Author", "Series", "Series Number"}) ||
			!slices.Equal(s.Values, []string{"Roads #02. Ivanov. Path.fb2", "Path", "Ivanov", "Roads", "2"}) {
			t.Fatalf("default form = %+v", s)
		}
	}
	target := filepath.Join(dir, "Roads #02. Ivanov. Path.fb2")
	start()
	input(tui.DismissLibrary)
	checkReturn()
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("output after cancellation = %v", err)
	}
	if err := os.Link(source, target); err != nil {
		t.Fatal(err)
	}
	start()
	input(tui.SaveLibraryExport)
	wait(func() bool { return p.Export().Error != "" })
	input(tui.DismissLibrary)
	checkReturn()
	if data, err := os.ReadFile(target); err != nil || string(data) != original {
		t.Fatalf("source alias = %q, %v", data, err)
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	start()
	input(tui.SaveLibraryExport)
	wait(func() bool { return p.Export().Format == "" })
	checkReturn()
	got, err := bookfile.Open(target)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Path" || !slices.Equal(got.Authors, []string{"Ivanov"}) || got.Language != "en" ||
		!reflect.DeepEqual(got.Contents, []book.Block{{Kind: book.Section, Children: []book.Block{
			{Inlines: []book.Inline{{Text: "First & second"}}},
			{Inlines: []book.Inline{{Text: "Путь"}}},
		}}}) {
		t.Fatalf("reopened book = %+v", got)
	}
	meta, err := bookfile.ReadMetadata(target)
	if err != nil || meta.Series != "Roads" || meta.SeriesNumber == nil || meta.SeriesNumber.String() != "2" {
		t.Fatalf("reopened metadata = %+v, %v", meta, err)
	}
}

type exportFixture struct {
	*tui.AppPresenter
	t   *testing.T
	dir string
}

func newExportFixture(t *testing.T, exporters ...bookexport.Exporter) exportFixture {
	body := `<FictionBook><description><title-info><author><nickname>Ada</nickname></author>
		<book-title>Story</book-title><lang>en</lang></title-info></description>
		<body><section><p>Story text</p></section></body></FictionBook>`
	f := exportFixtureForBook(t, body, exporters...)
	f.search()
	return f
}

func exportFixtureForBook(t *testing.T, body string, exporters ...bookexport.Exporter) exportFixture {
	presenterHome(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "source.fb2"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	registry, err := library.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Add(context.Background(), dir, "Books"); err != nil {
		t.Fatal(err)
	}
	p, err := tui.NewAppPresenter(tui.StartupOptions{Resume: true, WorkingDir: dir, Exporters: exporters})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return exportFixture{p, t, dir}
}

func (f exportFixture) search() {
	f.t.Helper()
	f.Resize(80, 24)
	for _, action := range []tui.BookDialogAction{tui.ShowLibrary, tui.SelectBook} {
		if err := f.BookDialog(action); err != nil {
			f.t.Fatal(err)
		}
	}
	for _, ch := range "Story" {
		if err := f.LibraryInput(tui.EditLibraryText, ch); err != nil {
			f.t.Fatal(err)
		}
	}
	f.wait(func() bool { return f.Library().Selected == "Ada. Story" && !f.Library().Searching })
	f.input(tui.NextLibraryResult)
}

func (f exportFixture) wait(ready func() bool) {
	f.t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		f.ApplyPending()
		if ready() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	f.t.Fatalf("library = %+v, export = %+v", f.Library(), f.Export())
}

func (f exportFixture) input(actions ...tui.LibraryAction) {
	f.t.Helper()
	for _, action := range actions {
		if err := f.LibraryInput(action, 0); err != nil {
			f.t.Fatal(err)
		}
	}
}

func (f exportFixture) picker() {
	f.t.Helper()
	f.input(tui.SelectLibraryResult, tui.NextLibraryResult, tui.SelectLibraryResult, tui.SelectLibraryResult)
	if f.Export().Directory == "" {
		f.t.Fatalf("picker = %+v", f.Export())
	}
}

func (f exportFixture) form() {
	f.t.Helper()
	f.input(tui.SaveLibraryExport)
	f.wait(func() bool { return f.Export().Focused == bookexport.File })
}

type slowExporter struct {
	bookexport.FB2
	started chan struct{}
	release chan struct{}
}

func (s slowExporter) Write(ctx context.Context, out io.Writer, doc bookexport.Document) error {
	close(s.started)
	<-ctx.Done()
	<-s.release
	return ctx.Err()
}

func TestExportShutdownCleanup(t *testing.T) {
	for _, name := range []string{"during write", "after Esc"} {
		t.Run(name, func(t *testing.T) {
			writer := slowExporter{started: make(chan struct{}), release: make(chan struct{})}
			f := newExportFixture(t, writer)
			f.picker()
			f.form()
			f.input(tui.SaveLibraryExport)
			select {
			case <-writer.started:
			case <-time.After(4 * time.Second):
				t.Fatal("write did not start")
			}
			if name == "after Esc" {
				f.input(tui.DismissLibrary)
			}
			timer := time.AfterFunc(50*time.Millisecond, func() { close(writer.release) })
			f.Close()
			if timer.Stop() {
				close(writer.release)
				t.Fatal("Close returned before the writer finished")
			}
			files, err := os.ReadDir(f.dir)
			if err != nil || len(files) != 1 || files[0].Name() != "source.fb2" {
				t.Fatalf("files after close = %v, %v", files, err)
			}
		})
	}
}

func TestExportResizeAfterPublish(t *testing.T) {
	f := newExportFixture(t)
	child := filepath.Join(f.dir, "child")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	f.picker()
	f.input(tui.NextLibraryResult, tui.SelectLibraryResult)
	if f.Export().Directory != child {
		t.Fatalf("picker = %+v", f.Export())
	}
	f.form()
	f.input(tui.SaveLibraryExport)
	deadline := time.Now().Add(4 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(child, "Ada. Story.fb2")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no publication")
		}
		time.Sleep(time.Millisecond)
	}
	f.Resize(11, 7)
	f.ApplyPending()
	f.search()
	f.picker()
	if f.Export().Directory != child {
		t.Fatalf("remembered folder = %+v", f.Export())
	}
}

type titleOnlyExporter struct{ bookexport.FB2 }

func (titleOnlyExporter) Format() bookexport.Format {
	return bookexport.Format{Name: "Text", Suffix: ".txt", Fields: []bookexport.Field{bookexport.Title}}
}

func (f exportFixture) typeText(value string) {
	f.t.Helper()
	for _, ch := range value {
		if err := f.LibraryInput(tui.EditLibraryText, ch); err != nil {
			f.t.Fatal(err)
		}
	}
}

func TestExportFieldSubset(t *testing.T) {
	f := newExportFixture(t, titleOnlyExporter{})
	f.picker()
	f.form()
	if s := f.Export(); !slices.Equal(s.Fields, []bookexport.Field{"File", "Title"}) || !slices.Equal(s.Values, []string{"Ada. Story.txt", "Story"}) {
		t.Fatalf("fields = %+v", s)
	}
	f.input(tui.PreviousLibraryResult)
	f.typeText("ch s/q")
	if s := f.Export(); s.Focused != "Title" || s.Values[1] != "Storych s/q" || s.Values[0] != "Ada. Story.txt" {
		t.Fatalf("title editing = %+v", s)
	}
	f.input(tui.NextLibraryResult, tui.ExportStart, tui.ExportDelete)
	f.typeText("漢")
	if s := f.Export(); s.Values[0] != "漢da. Story.txt" {
		t.Fatalf("file editing = %+v", s)
	}
}

func TestExportFieldValidation(t *testing.T) {
	f := newExportFixture(t)
	f.picker()
	f.form()
	f.typeText(".mobi")
	if f.Export().Values[0] != "Ada. Story.fb2" {
		t.Fatalf("suffix = %+v", f.Export())
	}
	f.typeText("/bad")
	f.input(tui.SaveLibraryExport)
	if s := f.Export(); s.Error == "" || s.Values[0] != "Ada. Story.mobi/bad.fb2" {
		t.Fatalf("invalid path = %+v", s)
	}
	for range ".mobi/bad" {
		f.input(tui.DeleteLibraryCharacter)
	}
	f.input(tui.PreviousLibraryResult)
	f.typeText("2.2.1")
	f.input(tui.PreviousLibraryResult)
	f.typeText("Roads")
	f.input(tui.SaveLibraryExport)
	if s := f.Export(); s.Error == "" || s.Values[4] != "2.2.1" {
		t.Fatalf("invalid series number = %+v", s)
	}
	f.input(tui.NextLibraryResult)
	for range "2.2.1" {
		f.input(tui.DeleteLibraryCharacter)
	}
	f.typeText("007")
	f.input(tui.SaveLibraryExport)
	f.wait(func() bool { return f.Export().Format == "" })
	meta, err := bookfile.ReadMetadata(filepath.Join(f.dir, "Ada. Story.fb2"))
	if err != nil || meta.Series != "Roads" || meta.SeriesNumber == nil || meta.SeriesNumber.String() != "007" {
		t.Fatalf("saved metadata = %+v, %v", meta, err)
	}
}

func exportArchive(t *testing.T, path string, members map[string]string) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(file)
	for name, content := range members {
		entry, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(entry, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestExportCatalogMetadata(t *testing.T) {
	presenterHome(t)
	dir := t.TempDir()
	exportArchive(t, filepath.Join(dir, "book.epub"), map[string]string{
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="book.opf"/></rootfiles></container>`,
		"book.opf": `<package><metadata><title>Source</title><creator>First, Name</creator><creator>Second</creator>
		<meta property="belongs-to-collection" id="s">Original</meta><meta property="group-position" refines="#s">2.10</meta>
		</metadata><manifest><item id="text" href="text.xhtml" media-type="application/xhtml+xml"/></manifest>
		<spine><itemref idref="text"/></spine></package>`,
		"text.xhtml": `<html><body><p>Text</p></body></html>`,
	})
	fb := `<FictionBook><description><title-info><book-title>Source</book-title><author><nickname>Source author</nickname></author>
		<sequence name="Original" number="02"/></title-info></description><body><section><p>Text</p></section></body></FictionBook>`
	if err := os.WriteFile(filepath.Join(dir, "book.fb2"), []byte(fb), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ ext, number string }{
		{"fb2", "02"},
		{"epub", "2.10"},
	} {
		opened, err := bookfile.Open(filepath.Join(dir, "book."+tc.ext))
		if err != nil || opened.Series != "Original" || opened.SeriesNumber == nil || opened.SeriesNumber.String() != tc.number {
			t.Errorf("full open %s = %+v, %v", tc.ext, opened, err)
		}
	}
	exportArchive(t, filepath.Join(dir, "catalog.inpx"), map[string]string{
		"structure.info": "AUTHOR;TITLE;SERIES;SERNO;FILE;EXT;FOLDER",
		"catalog.inp":    "Catalog author\x04Story\x04Other\x04\x04book\x04fb2\x04\n\x04Story\x04\x04\x04book\x04epub\x04\n",
	})
	reg, err := library.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Add(context.Background(), dir, "Books"); err != nil {
		t.Fatal(err)
	}
	p, err := tui.NewAppPresenter(tui.StartupOptions{Resume: true, WorkingDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	f := exportFixture{p, t, dir}
	f.Resize(80, 24)
	for _, action := range []tui.BookDialogAction{tui.ShowLibrary, tui.SelectBook} {
		if err := p.BookDialog(action); err != nil {
			t.Fatal(err)
		}
	}
	f.typeText("Story")
	f.wait(func() bool { return len(f.Library().Results) == 2 && !f.Library().Searching })
	f.input(tui.NextLibraryResult)
	for range f.Library().Results {
		selected := f.Library().Selected
		f.picker()
		f.form()
		want := []string{"Original #02.10. First, Name, Second. Story.fb2", "Story", "First, Name; Second", "Original", "2.10"}
		if strings.Contains(selected, "Catalog author") {
			want = []string{"Other. Catalog author. Story.fb2", "Story", "Catalog author", "Other", ""}
		}
		if !slices.Equal(f.Export().Values, want) {
			t.Errorf("%s = %+v", selected, f.Export())
		}
		f.input(tui.DismissLibrary, tui.NextLibraryResult)
	}
}

func TestExportMOBIFields(t *testing.T) {
	f := newExportFixture(t)
	source := filepath.Join(f.dir, "source.fb2")
	body := `<FictionBook><description><title-info><book-title>Story</book-title><author><nickname>Ada</nickname></author><sequence name="Roads" number="7"/></title-info></description><body><section><p>Story text</p></section></body></FictionBook>`
	if err := os.WriteFile(source, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	f.input(tui.SelectLibraryResult, tui.NextLibraryResult, tui.SelectLibraryResult, tui.PreviousLibraryResult, tui.SelectLibraryResult)
	f.form()
	if s := f.Export(); !slices.Equal(s.Fields, []bookexport.Field{"File", "Title", "Author"}) || s.Values[0] != "Roads #07. Ada. Story.mobi" {
		t.Fatalf("MOBI = %+v", s)
	}
	f.input(tui.PreviousLibraryResult)
	if f.Export().Focused != "Author" {
		t.Fatalf("focus = %+v", f.Export())
	}
	f.input(tui.SaveLibraryExport)
	f.wait(func() bool { return f.Export().Format == "" })
	if got, err := bookfile.Open(filepath.Join(f.dir, "Roads #07. Ada. Story.mobi")); err != nil || got.Title != "Story" {
		t.Fatalf("MOBI = %+v, %v", got, err)
	}
}

func TestExportReplaceQuestion(t *testing.T) {
	f := newExportFixture(t)
	target := filepath.Join(f.dir, "Ada. Story.fb2")
	if err := os.WriteFile(target, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		if got, err := os.ReadFile(target); err != nil || string(got) != want {
			t.Fatalf("destination = %q,%v", got, err)
		}
	}
	f.picker()
	f.form()
	f.input(tui.NextLibraryResult)
	f.typeText(" new")
	f.input(tui.SaveLibraryExport)
	if !f.Export().Replace {
		t.Fatalf("missing question: %+v", f.Export())
	}
	f.input(tui.SaveLibraryExport, tui.SelectLibraryResult)
	check("existing")
	f.input(tui.ExportEdit)
	if s := f.Export(); s.Replace || s.Values[1] != "Story new" || s.Focused != "Title" {
		t.Fatalf("refusal = %+v", s)
	}
	f.input(tui.SaveLibraryExport, tui.DismissLibrary)
	check("existing")
	f.picker()
	f.form()
	f.input(tui.SaveLibraryExport)
	if err := os.WriteFile(target, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	f.input(tui.ExportReplace)
	f.wait(func() bool { return f.Export().Error != "" })
	check("changed")
	f.input(tui.SaveLibraryExport, tui.ExportReplace)
	f.wait(func() bool { return f.Export().Format == "" })
	if got, err := bookfile.Open(target); err != nil || got.Title != "Story" {
		t.Fatalf("reopened = %+v, %v", got, err)
	}
}

type failingExporter struct {
	bookexport.FB2
	mode string
}

func (w *failingExporter) Write(ctx context.Context, out io.Writer, doc bookexport.Document) error {
	switch w.mode {
	case "write":
		return errors.New("failed write")
	case "close":
		return out.(io.Closer).Close()
	}
	return w.FB2.Write(ctx, out, doc)
}

func TestExportSaveRetry(t *testing.T) {
	writer := &failingExporter{mode: "write"}
	f := newExportFixture(t, writer)
	target := filepath.Join(f.dir, "Ada. Story.fb2")
	if err := os.WriteFile(target, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	f.picker()
	f.form()
	for _, mode := range []string{"write", "close"} {
		writer.mode = mode
		f.input(tui.SaveLibraryExport, tui.ExportReplace)
		f.wait(func() bool { return f.Export().Error != "" })
		files, err := os.ReadDir(f.dir)
		if err != nil || len(files) != 2 {
			t.Fatalf("%s files = %v, %v", mode, files, err)
		}
		if got, err := os.ReadFile(target); err != nil || string(got) != "existing" {
			t.Fatalf("%s destination = %q, %v", mode, got, err)
		}
	}
	writer.mode = ""
	f.input(tui.SaveLibraryExport, tui.ExportReplace)
	f.wait(func() bool { return f.Export().Format == "" })
}

type gatedExporter struct {
	bookexport.FB2
	started chan struct{}
	release chan struct{}
}

func (w gatedExporter) Write(ctx context.Context, out io.Writer, doc bookexport.Document) error {
	close(w.started)
	select {
	case <-w.release:
		return w.FB2.Write(ctx, out, doc)
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestExportSaveUnexpectedTarget(t *testing.T) {
	writer := gatedExporter{started: make(chan struct{}), release: make(chan struct{})}
	f := newExportFixture(t, writer)
	f.picker()
	f.form()
	f.input(tui.SaveLibraryExport, tui.SaveLibraryExport)
	select {
	case <-writer.started:
	case <-time.After(4 * time.Second):
		t.Fatal("write did not start")
	}
	target := filepath.Join(f.dir, "Ada. Story.fb2")
	if err := os.WriteFile(target, []byte("new file"), 0600); err != nil {
		t.Fatal(err)
	}
	close(writer.release)
	f.wait(func() bool { return f.Export().Error != "" })
	if got, err := os.ReadFile(target); err != nil || string(got) != "new file" {
		t.Fatalf("destination = %q, %v", got, err)
	}
	f.input(tui.DismissLibrary)
}

func TestExportSaveSpecialTargets(t *testing.T) {
	f := newExportFixture(t)
	target := filepath.Join(f.dir, "Ada. Story.fb2")
	f.picker()
	f.form()
	for _, create := range []func() error{
		func() error { return os.Symlink(filepath.Join(f.dir, "source.fb2"), target) },
		func() error { return os.Mkdir(target, 0700) },
	} {
		if err := create(); err != nil {
			t.Fatal(err)
		}
		f.input(tui.SaveLibraryExport)
		f.wait(func() bool { return f.Export().Error != "" })
		if f.Export().Replace {
			t.Fatal("special target offered for replacement")
		}
		if err := os.Remove(target); err != nil {
			t.Fatal(err)
		}
	}
}

func TestExportSignedSeries(t *testing.T) {
	f := newExportFixture(t)
	body := `<FictionBook><description><title-info><author><nickname>Ada</nickname></author>
	<book-title>Story</book-title><sequence name="Roads" number="-01"/></title-info></description>
	<body><section><p>Story text</p></section></body></FictionBook>`
	if err := os.WriteFile(filepath.Join(f.dir, "source.fb2"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	f.picker()
	f.form()
	if f.Export().Values[4] != "-01" {
		t.Fatalf("imported number = %+v", f.Export())
	}
	f.input(tui.SaveLibraryExport)
	if f.Export().Error != "" {
		t.Fatal(f.Export().Error)
	}
	f.wait(func() bool { return f.Export().Format == "" })
	meta, err := bookfile.ReadMetadata(filepath.Join(f.dir, "Roads #-01. Ada. Story.fb2"))
	if err != nil || meta.SeriesNumber == nil || meta.SeriesNumber.String() != "-01" {
		t.Fatalf("saved = %+v, %v", meta, err)
	}
	f.input(tui.SelectLibraryResult, tui.NextLibraryResult, tui.SelectLibraryResult, tui.NextLibraryResult, tui.NextLibraryResult, tui.SelectLibraryResult)
	f.form()
	f.input(tui.SaveLibraryExport)
	if f.Export().Error == "" || f.Export().Values[4] != "-01" {
		t.Fatalf("EPUB signed value = %+v", f.Export())
	}
}

func TestExportDefaultNames(t *testing.T) {
	for _, tc := range []struct {
		name, info, want, number string
	}{
		{"signed", `<sequence name="Roads" number="-1"/>`, "Roads #-01. Ada. Story.fb2", "-1"},
		{"positive", `<sequence name="Roads" number="+7"/>`, "Roads #+07. Ada. Story.fb2", "+7"},
		{"padded", `<sequence name="Roads" number="07"/>`, "Roads #07. Ada. Story.fb2", "07"},
		{"long padded", `<sequence name="Roads" number="007"/>`, "Roads #007. Ada. Story.fb2", "007"},
		{"two digits", `<sequence name="Roads" number="12"/>`, "Roads #12. Ada. Story.fb2", "12"},
		{"three digits", `<sequence name="Roads" number="123"/>`, "Roads #123. Ada. Story.fb2", "123"},
		{"unnamed", `<sequence number="7"/>`, "Ada. Story.fb2", "7"},
		{"sanitized", `<sequence name="Roads/Paths" number="2"/>`, "Roads_Paths #02. Ada. Story.fb2", "2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newExportFixture(t)
			body := `<FictionBook><description><title-info>` + tc.info + `</title-info></description>
				<body><section><p>Story text</p></section></body></FictionBook>`
			if err := os.WriteFile(filepath.Join(f.dir, "source.fb2"), []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			f.picker()
			f.form()
			if s := f.Export(); s.Values[0] != tc.want || s.Values[4] != tc.number {
				t.Fatalf("draft = %+v, want %q and number %q", s, tc.want, tc.number)
			}
			f.input(tui.NextLibraryResult)
			f.typeText(" changed")
			if got := f.Export().Values[0]; got != tc.want {
				t.Fatalf("after title edit = %q", got)
			}
			f.input(tui.PreviousLibraryResult)
			f.typeText(" edited")
			f.input(tui.PreviousLibraryResult)
			f.typeText("0")
			if got := f.Export().Values[0]; got != strings.TrimSuffix(tc.want, ".fb2")+" edited.fb2" {
				t.Fatalf("after number edit = %q", got)
			}
		})
	}
}

func TestExportDefaultNamesMissingFields(t *testing.T) {
	for _, tc := range []struct {
		name, info, want string
		format           bookexport.Exporter
	}{
		{"no author", `<book-title>Path</book-title><sequence name="Roads" number="2"/>`, "Roads #02. Path.epub", bookexport.EPUB{}},
		{"title only", `<book-title>Path</book-title>`, "Path.epub", bookexport.EPUB{}},
		{"untitled", `<author><nickname>Ada</nickname></author>`, "source.fb2", bookexport.FB2{}},
		{"zip", `<author><nickname>Ivanov</nickname></author><author><nickname>Ada</nickname></author>
			<book-title>Path</book-title><sequence name="Roads"/>`, "Roads. Ivanov, Ada. Path.fb2.zip", bookexport.FB2ZIP{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `<FictionBook><description><title-info>` + tc.info + `</title-info></description>
				<body><section><p>Text</p></section></body></FictionBook>`
			f := exportFixtureForBook(t, body, tc.format)
			f.Resize(80, 24)
			for _, action := range []tui.BookDialogAction{tui.ShowLibrary, tui.SelectBook} {
				if err := f.BookDialog(action); err != nil {
					t.Fatal(err)
				}
			}
			if tc.name == "untitled" {
				f.typeText("Ada")
			} else {
				f.typeText("Path")
			}
			f.wait(func() bool { return len(f.Library().Results) == 1 && !f.Library().Searching })
			f.input(tui.NextLibraryResult)
			f.picker()
			f.form()
			if got := f.Export().Values[0]; got != tc.want {
				t.Fatalf("file = %q, want %q", got, tc.want)
			}
			f.input(tui.SaveLibraryExport)
			if tc.name == "untitled" {
				if !strings.Contains(f.Export().Error, "title") {
					t.Fatalf("untitled = %+v", f.Export())
				}
				return
			}
			f.wait(func() bool { return f.Export().Format == "" })
			path := filepath.Join(f.dir, tc.want)
			if got, err := bookfile.Open(path); err != nil || got.Title != "Path" {
				t.Fatalf("reopened = %+v, %v", got, err)
			}
			if tc.name == "zip" {
				z, err := zip.OpenReader(path)
				if err != nil {
					t.Fatal(err)
				}
				defer z.Close()
				if len(z.File) != 1 || z.File[0].Name != "Roads. Ivanov, Ada. Path.fb2" {
					t.Fatalf("archive members = %v", z.File)
				}
			}
		})
	}
}

func TestExportUndersizedForm(t *testing.T) {
	f := newExportFixture(t)
	f.Resize(12, 7)
	f.picker()
	f.form()
	initial := f.Export()
	f.typeText("x")
	f.input(tui.NextLibraryTab, tui.SaveLibraryExport)
	if got := f.Export(); !reflect.DeepEqual(got, initial) {
		t.Fatalf("entry at 12x7 = %+v", got)
	}
	f.Resize(24, 16)
	f.typeText("/")
	f.input(tui.SaveLibraryExport)
	invalid := f.Export()
	if invalid.Error == "" {
		t.Fatalf("expected invalid filename, got %+v", invalid)
	}
	for _, size := range [][2]int{{23, 16}, {24, 15}} {
		f.Resize(size[0], size[1])
		f.input(tui.ExportDelete, tui.NextLibraryResult, tui.SaveLibraryExport)
		f.typeText("x")
		f.Resize(24, 16)
		if got := f.Export(); !reflect.DeepEqual(got, invalid) {
			t.Fatalf("draft after resize %v = %+v, want %+v", size, got, invalid)
		}
	}
	f.input(tui.DeleteLibraryCharacter)
	target := filepath.Join(f.dir, initial.Values[0])
	if err := os.WriteFile(target, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	f.input(tui.SaveLibraryExport)
	pending := f.Export()
	if !pending.Replace {
		t.Fatalf("replacement = %+v", pending)
	}
	f.Resize(23, 16)
	f.input(tui.ExportEdit, tui.ExportReplace, tui.SaveLibraryExport)
	f.Resize(24, 16)
	if got := f.Export(); !reflect.DeepEqual(got, pending) {
		t.Fatalf("replacement after resize = %+v", got)
	}
	f.input(tui.ExportEdit)
	f.Resize(24, 15)
	f.input(tui.DismissLibrary)
	if f.Export().Format != "" || f.Library().Selected != "Ada. Story" {
		t.Fatalf("cancel = %+v, %+v", f.Export(), f.Library())
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "existing" {
		t.Fatalf("target = %q, %v", data, err)
	}
}

func TestExportUndersizedCompletion(t *testing.T) {
	writer := gatedExporter{started: make(chan struct{}), release: make(chan struct{})}
	f := newExportFixture(t, writer)
	f.picker()
	f.form()
	f.input(tui.SaveLibraryExport)
	select {
	case <-writer.started:
	case <-time.After(4 * time.Second):
		t.Fatal("write did not start")
	}
	f.Resize(23, 16)
	close(writer.release)
	f.wait(func() bool { return f.Export().Format == "" })
	if _, err := bookfile.Open(filepath.Join(f.dir, "Ada. Story.fb2")); err != nil {
		t.Fatal(err)
	}
}

func TestExportFavorites(t *testing.T) {
	f := newExportFixture(t)
	child := filepath.Join(f.dir, "Novels")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	origin := f.Library()
	f.picker()
	f.input(tui.NextLibraryResult, tui.ExportAddFavorite, tui.ExportShowFavorites)
	if got := f.Favorites(); got.Selected != child || f.Export().Selected != "Novels" {
		t.Fatalf("export favorites = %+v, %+v", got, f.Export())
	}
	f.input(tui.DismissLibrary, tui.EditLibraryText)
	if !reflect.DeepEqual(f.Library(), origin) || !f.Favorites().Active {
		t.Fatal("catalog changed through overlay")
	}
	f.FavoriteInput(favorites.Open, 0)
	if got := f.Export(); got.Directory != child || got.Format != "FB2" || got.Loading || got.Focused != "" {
		t.Fatalf("browse = %+v", got)
	}
	f.input(tui.DismissLibrary)
	if !reflect.DeepEqual(f.Library(), origin) {
		t.Fatal("return changed catalog")
	}
	f.input(tui.DismissLibrary)
	for _, action := range []tui.BookDialogAction{tui.DismissBookDialog, tui.ShowFileSystem, tui.ShowFavorites} {
		if err := f.BookDialog(action); err != nil {
			t.Fatal(err)
		}
	}
	if f.Favorites().Selected != child {
		t.Fatal("File System missing export favorite")
	}
	f.FavoriteInput(favorites.Close, 0)
	for _, action := range []tui.BookDialogAction{tui.PreviousBook, tui.AddFavorite, tui.DismissBookDialog} {
		if err := f.BookDialog(action); err != nil {
			t.Fatal(err)
		}
	}
	f.search()
	f.picker()
	f.input(tui.ExportShowFavorites)
	if got := f.Favorites(); got.Selected != f.dir || !slices.Equal(got.Paths, []string{f.dir, child}) {
		t.Fatalf("shared favorites = %+v", got)
	}
	f.FavoriteInput(favorites.Close, 0)
	f.input(tui.SaveLibraryExport, tui.ExportAddFavorite, tui.ExportShowFavorites)
	if f.Favorites().Active || !f.Export().Loading {
		t.Fatalf("loading = %+v", f.Export())
	}
	f.wait(func() bool { return f.Export().Focused == bookexport.File })
	f.input(tui.ExportAddFavorite, tui.ExportShowFavorites)
	if got := f.Export(); got.Values[0] != "Ada. StorybB.fb2" || f.Favorites().Active {
		t.Fatalf("editor = %+v", got)
	}
}

func TestExportNewDirectoryLoading(t *testing.T) {
	f := newExportFixture(t)
	f.picker()
	f.input(tui.SaveLibraryExport, tui.ExportNewDirectory)
	if !f.Export().Loading {
		t.Fatal("expected loading state")
	}
	f.wait(func() bool { return f.Export().Focused == bookexport.File })
	f.input(tui.ExportNewDirectory)
	if got := f.Export(); got.Values[0] != "Ada. StoryA.fb2" {
		t.Fatalf("editor: %+v", got)
	}
}
