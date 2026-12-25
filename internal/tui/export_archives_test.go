package tui

import (
	"context"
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
	"ader/internal/tui/chapters"
	"ader/internal/tui/reader"
)

func TestExportArchives(t *testing.T) {
	for _, ext := range []string{"zip", "7z"} {
		t.Run(ext, func(t *testing.T) {
			isolateLibraryScreenHistory(t)
			dir := t.TempDir()
			volume := filepath.Join(dir, "catalog."+ext)
			if ext == "7z" {
				writeTUI7zFixture(t, volume, fixture7zTUIPair)
			} else {
				writeTUIZipFile(t, volume, tuiZipEntry{name: "first.fb2", data: tuiFB2("Source", "Ada", "First book")}, tuiZipEntry{name: "second.fb2", data: tuiFB2("Source", "Ada", "Second book")})
			}
			writeTUIZipFile(t, filepath.Join(dir, "catalog.inpx"),
				tuiZipEntry{name: "structure.info", data: []byte("AUTHOR;TITLE;FILE;EXT;SERIES")},
				tuiZipEntry{name: "catalog.inp", data: []byte(tuiINPXRow("Ada", "First", "first", "fb2", "Series") + "\n" + tuiINPXRow("Ada", "Second", "second", "fb2", "Series"))})
			reg, err := library.NewRegistry()
			if err != nil {
				t.Fatal(err)
			}
			if err := reg.Add(context.Background(), dir, "Books"); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "reading.fb2")
			if err := os.WriteFile(path, tuiFB2("Reading", "Ada", "Current book"), 0600); err != nil {
				t.Fatal(err)
			}
			r, err := NewAppPresenter(StartupOptions{Path: path, WorkingDir: dir})
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			r.Resize(80, 24)
			before := r.Reading()
			recents, err := history.Recents()
			if err != nil {
				t.Fatal(err)
			}
			if err := r.BookDialog(ShowLibrary); err != nil {
				t.Fatal(err)
			}
			if err := r.BookDialog(SelectBook); err != nil {
				t.Fatal(err)
			}
			input := func(actions ...LibraryAction) {
				t.Helper()
				for _, action := range actions {
					if err := r.LibraryInput(action, 0); err != nil {
						t.Fatal(err)
					}
				}
			}
			wait := func(ready func() bool) {
				t.Helper()
				deadline := time.Now().Add(4 * time.Second)
				for time.Now().Before(deadline) {
					r.ApplyPending()
					if ready() {
						return
					}
					time.Sleep(time.Millisecond)
				}
				t.Fatalf("library = %+v, export = %+v", r.Library(), r.Export())
			}
			for _, ch := range "Second" {
				if err := r.LibraryInput(EditLibraryText, ch); err != nil {
					t.Fatal(err)
				}
			}
			wait(func() bool { return len(r.Library().Results) == 1 && !r.Library().Searching })
			input(NextLibraryResult, SelectLibraryResult, NextLibraryResult, NextLibraryResult, SelectLibraryResult)
			wait(func() bool { return r.Library().Group == "Ada" && len(r.Library().Results) == 2 })
			input(NextLibraryResult, SelectLibraryResult, PreviousLibraryResult, SelectLibraryResult)
			wait(func() bool { return r.Library().Group == "Series" && len(r.Library().Results) == 2 })
			input(NextLibraryResult, NextLibraryResult)
			origin := r.Library()
			if !strings.Contains(origin.Selected, "Second") {
				t.Fatalf("selection = %+v", origin)
			}
			input(SelectLibraryResult, NextLibraryResult, SelectLibraryResult, NextLibraryResult, NextLibraryResult, SelectLibraryResult, SaveLibraryExport)
			wait(func() bool { return r.Export().Focused == "File" })
			r.Resize(12, 7)
			r.Resize(80, 24)
			target := filepath.Join(dir, "Series. Ada. Second.epub")
			if err := os.Link(volume, target); err != nil {
				t.Fatal(err)
			}
			input(SaveLibraryExport)
			if r.Export().Error == "" || r.Export().Replace {
				t.Fatalf("archive alias = %+v", r.Export())
			}
			if err := os.Remove(target); err != nil {
				t.Fatal(err)
			}
			input(SaveLibraryExport)
			wait(func() bool { return r.Export().Format == "" })
			if got := r.Library(); !reflect.DeepEqual(got, origin) {
				t.Fatalf("returned = %+v, expected %+v", got, origin)
			}
			got, err := bookfile.Open(target)
			if err != nil {
				t.Fatal(err)
			}
			want := "Second book"
			if ext == "7z" {
				want = "Содержимое второго 7z"
			}
			var text strings.Builder
			for _, line := range reader.ReadingLines(got) {
				text.WriteString(line.Text)
			}
			if got.Title != "Second" || !strings.Contains(text.String(), want) {
				t.Fatalf("book = %+v, text = %q", got, text.String())
			}
			if after, err := history.Recents(); err != nil || !reflect.DeepEqual(after, recents) || r.Reading() != before {
				t.Fatalf("reader changed: %+v, %v", after, err)
			}
			input(DismissLibrary)
			if r.Library().Group != "Ada" {
				t.Fatalf("parent = %+v", r.Library())
			}
		})
	}
}

func TestExportChapterNavigation(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "book.fb2")
	body := `<FictionBook><description><title-info><author><nickname>Ada</nickname></author><book-title>Book</book-title></title-info></description>
	<body><title><p>Book</p></title><section><title><p>First</p></title><p>Text</p></section><section><title><p>Second</p></title><p>Text</p></section></body></FictionBook>`
	if err := os.WriteFile(src, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := bookfile.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	if entries := chapters.TocChapters(reader.ReadingLines(got), got.TOC); len(entries) != 2 {
		t.Fatalf("source chapters = %+v", entries)
	}
	for _, format := range []bookexport.Exporter{bookexport.EPUB{}, bookexport.MOBI{}, bookexport.FB2ZIP{}} {
		path := filepath.Join(dir, "output"+format.Format().Suffix)
		out, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		doc := bookexport.Document{Book: got, Filename: filepath.Base(path), Metadata: book.Metadata{Title: got.Title, Authors: got.Authors}}
		if err := format.Write(context.Background(), out, doc); err != nil {
			t.Fatal(err)
		}
		if err := out.Close(); err != nil {
			t.Fatal(err)
		}
		reopened, err := bookfile.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		entries := chapters.TocChapters(reader.ReadingLines(reopened), reopened.TOC)
		if len(entries) != 2 || entries[0].Title != "First" || entries[1].Title != "Second" {
			t.Fatalf("%s chapters = %+v", format.Format().Name, entries)
		}
	}
}

func TestExportEPUBSiblingChapters(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "book.epub")
	writeTUIZipFile(t, path,
		tuiZipEntry{name: "META-INF/container.xml", data: []byte(`<container><rootfiles><rootfile full-path="book.opf"/></rootfiles></container>`)},
		tuiZipEntry{name: "book.opf", data: []byte(`<package><metadata><title>Book</title><creator>Ada</creator></metadata><manifest>
			<item id="text" href="book.xhtml" media-type="application/xhtml+xml"/>
			<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
			</manifest><spine><itemref idref="text"/></spine></package>`)},
		tuiZipEntry{name: "book.xhtml", data: []byte(`<html><body><h1 id="one">One</h1><p>A</p><h1 id="two">Two</h1><p>B</p></body></html>`)},
		tuiZipEntry{name: "nav.xhtml", data: []byte(`<html><body><nav role="doc-toc"><ol><li><a href="book.xhtml#one">One</a></li><li><a href="book.xhtml#two">Two</a></li></ol></nav></body></html>`)},
	)
	source, err := bookfile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	doc := bookexport.Document{Book: source, Metadata: book.Metadata{Title: source.Title, Authors: source.Authors}}
	out, err := os.Create(filepath.Join(dir, "book.fb2"))
	if err != nil {
		t.Fatal(err)
	}
	if err := (bookexport.FB2{}).Write(context.Background(), out, doc); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := bookfile.Open(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	rows := reader.ReadingLines(reopened)
	entries := chapters.TocChapters(rows, reopened.TOC)
	if len(entries) != 2 || entries[0].Title != "One" || entries[1].Title != "Two" {
		t.Fatalf("chapters = %+v", entries)
	}
	var text []string
	for _, row := range rows {
		if row.Text == "A" || row.Text == "B" {
			text = append(text, row.Text)
		}
	}
	if strings.Join(text, "") != "AB" {
		t.Fatalf("paragraphs = %v", text)
	}
}

func openEPUBForExport(t *testing.T, body string) *book.Book {
	t.Helper()
	path := filepath.Join(t.TempDir(), "book.epub")
	writeTUIZipFile(t, path,
		tuiZipEntry{name: "META-INF/container.xml", data: []byte(`<container><rootfiles><rootfile full-path="book.opf"/></rootfiles></container>`)},
		tuiZipEntry{name: "book.opf", data: []byte(`<package><metadata><title>Book</title><creator>Ada</creator></metadata><manifest>
			<item id="text" href="book.xhtml" media-type="application/xhtml+xml"/>
			</manifest><spine><itemref idref="text"/></spine></package>`)},
		tuiZipEntry{name: "book.xhtml", data: []byte(`<html xmlns:epub="http://www.idpf.org/2007/ops"><body>` + body + `</body></html>`)},
	)
	source, err := bookfile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return source
}

func reopenFB2Formats(t *testing.T, source *book.Book, check func(*testing.T, *book.Book)) {
	t.Helper()
	for _, format := range []bookexport.Exporter{bookexport.FB2{}, bookexport.FB2ZIP{}} {
		t.Run(format.Format().Name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "book"+format.Format().Suffix)
			out, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			doc := bookexport.Document{Book: source, Filename: filepath.Base(path), Metadata: book.Metadata{Title: source.Title, Authors: source.Authors}}
			if err := format.Write(context.Background(), out, doc); err != nil {
				t.Fatal(err)
			}
			if err := out.Close(); err != nil {
				t.Fatal(err)
			}
			got, err := bookfile.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			check(t, got)
		})
	}
}

func TestExportEPUBTitlePage(t *testing.T) {
	source := openEPUBForExport(t, `<section epub:type="titlepage"><h1>Printed title</h1></section><section><h1>One</h1><p>A</p></section>`)
	reopenFB2Formats(t, source, func(t *testing.T, got *book.Book) {
		var text []string
		rows := reader.ReadingLines(got)
		for _, row := range rows {
			if row.Text != "" {
				text = append(text, row.Text)
			}
		}
		entries := chapters.TocChapters(rows, got.TOC)
		if strings.Join(text, "|") != "Ada|Printed title|One|A" || len(entries) != 1 || entries[0].Title != "One" || got.Contents[0].Kind != book.TitlePage {
			t.Fatalf("text = %q, chapters = %+v, contents = %+v", text, entries, got.Contents)
		}
	})
}

func TestExportFB2Epigraph(t *testing.T) {
	path := filepath.Join(t.TempDir(), "north.fb2")
	input := `<FictionBook><description><title-info><author><nickname>Ivanov</nickname></author><book-title>North</book-title></title-info></description>
	<body><title><p>North</p></title><epigraph><p>Opening words</p></epigraph>
	<section><title><p>First</p></title><p>A</p></section><section><title><p>Second</p></title><p>B</p></section></body></FictionBook>`
	if err := os.WriteFile(path, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	source, err := bookfile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	reopenFB2Formats(t, source, func(t *testing.T, got *book.Book) {
		rows := reader.ReadingLines(got)
		entries := chapters.TocChapters(rows, got.TOC)
		var text []string
		for _, row := range rows {
			if row.Text != "" {
				text = append(text, row.Text)
			}
		}
		if len(entries) != 2 || entries[0].Title != "First" || entries[1].Title != "Second" ||
			strings.Join(text, "|") != "Ivanov|North|Opening words|First|A|Second|B" || got.Contents[0].Kind != book.TitlePage || got.Contents[1].Kind != book.Quotation {
			t.Fatalf("text = %q, chapters = %+v, contents = %+v", text, entries, got.Contents)
		}
	})
}

func TestExportEPUBHeadingAnchors(t *testing.T) {
	source := openEPUBForExport(t, `<h1 id="h"><span id="a">One</span></h1><p><a href="#a">Read</a> <a href="#h">Heading</a></p>`)
	reopenFB2Formats(t, source, func(t *testing.T, got *book.Book) {
		var heading string
		var links []string
		var visit func([]book.Block)
		visit = func(blocks []book.Block) {
			for _, block := range blocks {
				for _, run := range block.Inlines {
					if run.Text == "One" {
						heading = block.ID
					}
					if run.Link != "" {
						links = append(links, run.Link)
					}
				}
				visit(block.Children)
			}
		}
		visit(got.Contents)
		if heading == "" || len(links) != 2 || links[0] != "#"+heading || links[1] != "#"+heading {
			t.Fatalf("heading = %q, links = %q", heading, links)
		}
	})
}

func TestExportFB2OpeningImage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.fb2")
	const input = `<?xml version="1.0" encoding="UTF-8"?>
	<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0" xmlns:l="http://www.w3.org/1999/xlink">
	<description><title-info><genre>sf</genre><author><nickname>Ada</nickname></author>
	<book-title>North</book-title><lang>en</lang></title-info>
	<document-info><author><nickname>Ada</nickname></author><date>2026-12-24</date><id>img-book</id><version>1.0</version></document-info></description>
	<body><image id="opening" l:href="#img" alt="Opening"/><title><p>North</p></title><epigraph><p>Opening words</p></epigraph>
	<section><title><p>One</p></title><p><a l:href="#opening">See image</a></p></section></body>
	<binary id="img" content-type="image/png">iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=</binary></FictionBook>`
	if err := os.WriteFile(path, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	source, err := bookfile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	reopenFB2Formats(t, source, func(t *testing.T, got *book.Book) {
		rows := reader.ReadingLines(got)
		entries := chapters.TocChapters(rows, got.TOC)
		if len(got.Contents) != 4 || got.Contents[1].Kind != book.TitlePage || got.Contents[2].Kind != book.Quotation ||
			len(entries) != 1 || entries[0].Title != "One" {
			t.Fatalf("chapters = %+v, contents = %+v", entries, got.Contents)
		}
		first := got.Contents[0]
		if first.ID == "" || len(first.Inlines) != 1 || first.Inlines[0].Kind != book.Image || first.Inlines[0].Text != "Opening" ||
			!reflect.DeepEqual(got.Resources[first.Inlines[0].ResourceID], source.Resources["img"]) ||
			got.Contents[3].Children[1].Inlines[0].Link != "#"+first.ID {
			t.Fatalf("image or link = %+v", got.Contents)
		}
		var titles int
		for _, row := range rows {
			if row.Text == "North" {
				titles++
			}
		}
		if titles != 1 {
			t.Fatalf("title count = %d", titles)
		}
	})
}

func TestExportFB2NestedQuotes(t *testing.T) {
	source := openEPUBForExport(t, `<blockquote id="outer"><p>Outer</p><blockquote id="inner"><p>Inner</p></blockquote></blockquote>
	<p><a href="#outer">Outer link</a> <a href="#inner">Inner link</a></p>`)
	reopenFB2Formats(t, source, func(t *testing.T, got *book.Book) {
		var text, links []string
		var ids []string
		var visit func([]book.Block, bool)
		visit = func(blocks []book.Block, inside bool) {
			for _, b := range blocks {
				if inside && b.Kind == book.Quotation {
					t.Fatal("nested cite")
				}
				if b.ID != "" {
					ids = append(ids, b.ID)
				}
				for _, run := range b.Inlines {
					if strings.TrimSpace(run.Text) != "" {
						text = append(text, run.Text)
					}
					if run.Link != "" {
						links = append(links, run.Link)
					}
				}
				visit(b.Children, inside || b.Kind == book.Quotation)
			}
		}
		visit(got.Contents, false)
		if strings.Join(text, "|") != "Outer|Inner|Outer link|Inner link" || len(links) != 2 || links[0] == links[1] ||
			!slices.Contains(ids, strings.TrimPrefix(links[0], "#")) || !slices.Contains(ids, strings.TrimPrefix(links[1], "#")) {
			t.Fatalf("text = %q, links = %q, ids = %q", text, links, ids)
		}
	})
}

func TestExportFB2TitleOnly(t *testing.T) {
	source := openEPUBForExport(t, `<section epub:type="titlepage"><h1>Printed title</h1></section>`)
	reopenFB2Formats(t, source, func(t *testing.T, got *book.Book) {
		if len(got.Contents) < 2 || got.Contents[0].Kind != book.TitlePage || got.Contents[1].Kind != book.Section ||
			len(chapters.TocChapters(reader.ReadingLines(got), got.TOC)) != 0 {
			t.Fatalf("title page = %+v", got.Contents)
		}
	})
}

func TestExportFB2EpigraphHeading(t *testing.T) {
	source := openEPUBForExport(t, `<blockquote><h3 id="words">Heading</h3><p>Opening words</p></blockquote>
	<section><h1>First</h1><p><a href="#words">Return</a></p></section>`)
	source.Contents = source.Contents[0].Children
	reopenFB2Formats(t, source, func(t *testing.T, got *book.Book) {
		first := got.Contents[0]
		if first.Kind != book.Quotation || len(first.Children) != 2 || first.Children[0].Kind != book.Paragraph ||
			first.Children[0].ID == "" || got.Contents[1].Children[1].Inlines[0].Link != "#"+first.Children[0].ID {
			t.Fatalf("epigraph = %+v", got.Contents)
		}
	})
}
