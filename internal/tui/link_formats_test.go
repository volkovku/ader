package tui

import (
	"path/filepath"
	"strings"
	"testing"

	"ader/internal/history"
	"ader/internal/mobi/mobitest"
	"ader/internal/tui/reader"
	"ader/internal/tui/ui"
)

const crossingLabel = "The long crossing through the shallow river"
const openingText = crossingLabel + " and external."
const otherText = "Again and the bank."
const markerText = "Ford marker. Second bank."
const beforeMarker = "Before the marker. "

func openLinkEPUB(t *testing.T) *AppPresenter {
	t.Helper()
	root := t.TempDir()
	t.Setenv("XDG_STATE_HOME", root)
	path := filepath.Join(root, "journey.epub")
	first := `<html><body><p><a href="notes%20here.xhtml#mid">The <em>long crossing</em> through the <strong>shallow river</strong></a> and <a href="https://example.org/">external</a>.<a href="notes%20here.xhtml#mid"> </a><a href="notes%20here.xhtml#mid"><img src="missing.png"/></a></p>
<p hidden="hidden"><a href="notes%20here.xhtml#mid">Hidden</a></p>` +
		strings.Repeat("<p>Walking.</p>", 10) +
		`<p><a href="notes%20here.xhtml#mid">Again</a> and <a href="notes%20here.xhtml#bank">the bank</a>.</p>` +
		strings.Repeat("<p>Walking.</p>", 30) + `</body></html>`
	second := `<html><body><p>Before the marker. <span id="mid"></span>Ford marker. Second bank.</p>
<p id="bank">The bank is steep.</p><p id="bank">A duplicate.</p><p>Unrelated text.</p></body></html>`
	writeTUIZipFile(t, path,
		tuiZipEntry{name: "META-INF/container.xml", data: []byte(`<container><rootfiles><rootfile full-path="OPS/book.opf"/></rootfiles></container>`)},
		tuiZipEntry{name: "OPS/book.opf", data: []byte(`<package><manifest>
<item id="first" href="first.xhtml" media-type="application/xhtml+xml"/>
<item id="second" href="notes%20here.xhtml" media-type="application/xhtml+xml"/>
</manifest><spine><itemref idref="first"/><itemref idref="second"/></spine></package>`)},
		tuiZipEntry{name: "OPS/first.xhtml", data: []byte(first)},
		tuiZipEntry{name: "OPS/notes here.xhtml", data: []byte(second)})
	p, err := NewAppPresenter(StartupOptions{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func TestLinkEPUB(t *testing.T) {
	p := openLinkEPUB(t)
	p.Resize(80, 24)
	first := strings.Join(p.ReadingRows(1, 38), "\n")
	second := strings.Join(p.ReadingRows(2, 38), "\n")
	if !strings.Contains(strings.Join(strings.Fields(first), " "), "The long crossing") || !strings.Contains(second, "Again and the bank.") || strings.Contains(first, "Hidden") {
		t.Fatalf("opening spread = %q and %q", first, second)
	}
	want := openingText + "\n" + strings.Repeat("Walking.\n", 10) + otherText + "\n" + strings.Repeat("Walking.\n", 30) +
		beforeMarker + markerText + "\nThe bank is steep.\nA duplicate.\nUnrelated text."
	if got := reader.BuildSearchSource(p.SourceLines).Text; got != want {
		t.Fatalf("search source = %q, want %q", got, want)
	}
	p.ToggleSpread()
	p.SelectionInput(StartSelection, false)
	p.SelectionInput(SelectionParagraphEnd, true)
	if got := p.Selection().Text; got != openingText {
		t.Fatalf("copied text = %q", got)
	}
	p.Link(ShowLinks)
	if p.LinkState().Open {
		t.Fatal("opened while selecting")
	}
	p.SelectionInput(EndSelection, false)
	p.ToggleSpread()
	p.Link(ShowLinks)
	for _, choice := range []struct{ label, text string }{
		{crossingLabel, markerText},
		{"Again", markerText},
		{"the bank", "The bank is steep."},
	} {
		if got := p.LinkState(); got.Count != 3 || got.Label != choice.label || got.Text != choice.text {
			t.Fatalf("choice = %+v, want %+v", got, choice)
		}
		p.Link(NextLink)
	}
	p.Link(PreviousLink)
	p.Link(FollowLink)
	if got := p.Reading().Position; got != (history.Position{Offset: strings.Index(want, "The bank is steep.")}) {
		t.Fatalf("block anchor = %+v", got)
	}
	p.NavigateHistory(Back)
	p.Link(ShowLinks)
	p.Link(FollowLink)
	if got := p.Reading().Position; got != (history.Position{Offset: strings.Index(want, markerText)}) {
		t.Fatalf("inline anchor = %+v", got)
	}
}

func TestLinkMOBI(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_STATE_HOME", root)
	const body = `<p>Go to <a href="#end"><sup>2</sup></a> or <a href="https://example.org/">a site</a>.</p>
<p><a href="#end"><img src="image.png" alt="Sketch"></a></p>
<p id="end">H<sub>2</sub>O.</p><p id="end">Other text.</p>`
	path := mobitest.Book{Text: [][]byte{[]byte(body)}}.Write(t, root, "book.mobi")
	p, err := NewAppPresenter(StartupOptions{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Resize(80, 24)
	p.Link(ShowLinks)
	for _, label := range []string{"2", "[Sketch]"} {
		if got := p.LinkState(); got.Count != 2 || got.Label != label || got.Text != "H2O." {
			t.Fatalf("MOBI preview = %+v, want %q and H2O.", got, label)
		}
		p.Link(NextLink)
	}
	p.Link(FollowLink)
	if got := p.Reading().Position; got != (history.Position{Offset: len("Go to 2 or a site.\n[Sketch]\n")}) {
		t.Fatalf("MOBI position = %+v", got)
	}
}

func openInlineEPUB(t *testing.T, body string) *AppPresenter {
	t.Helper()
	root := t.TempDir()
	t.Setenv("XDG_STATE_HOME", root)
	path := filepath.Join(root, "inline.epub")
	writeTUIZipFile(t, path,
		tuiZipEntry{name: "META-INF/container.xml", data: []byte(`<container><rootfiles><rootfile full-path="book.opf"/></rootfiles></container>`)},
		tuiZipEntry{name: "book.opf", data: []byte(`<package><manifest><item id="text" href="book.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="text"/></spine></package>`)},
		tuiZipEntry{name: "book.xhtml", data: []byte("<html><body>" + body + "</body></html>")})
	p, err := NewAppPresenter(StartupOptions{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func TestLinkPreformattedAnchor(t *testing.T) {
	p := openInlineEPUB(t, `<p><a href="#mid">Go</a></p><pre>A`+strings.Repeat(" ", 100)+`<span id="mid">B</span></pre>`)
	p.Resize(80, 24)
	p.SetBookmarks([]history.Bookmark{{Start: 104, End: 105}})
	for _, tc := range []struct{ width, page, row int }{{12, 18, 15}, {120, 2, 0}} {
		p.Link(ShowLinks)
		if got := p.LinkState(); got.Count != 1 || got.Text != "B" {
			t.Fatalf("preview = %+v", got)
		}
		p.Paginate(tc.width, 1, 1, ui.Theme{})
		want := history.Position{Offset: len("Go\nA "), Row: tc.row}
		if passage := p.BookmarkPassages()[0]; passage.Text != "B" || passage.Position != want || passage.Page != tc.page {
			t.Fatalf("bookmark = %+v, want %v on page %d", passage, want, tc.page)
		}
		p.Link(FollowLink)
		if got := p.Reading(); got.Position != want || got.CurrentPage != tc.page || !strings.Contains(strings.Join(p.ReadingRows(got.CurrentPage, tc.width), "\n"), "B") {
			t.Fatalf("link at width %d = %+v, want %v on page %d", tc.width, got, want, tc.page)
		}
		p.NavigateHistory(Back)
	}
}

func TestLinkInlineMarker(t *testing.T) {
	p := openInlineEPUB(t, `<p><a href="#n">A<em id="m">B</em>C</a> and <a href="#n">again</a>.</p>
<p><a href="#m">inner</a></p><p id="n">Note.</p>`)
	p.Resize(80, 24)
	if got := reader.BuildSearchSource(p.SourceLines).Text; got != "ABC and again.\ninner\nNote." {
		t.Fatalf("source = %q", got)
	}
	p.Link(ShowLinks)
	for i, choice := range []struct{ label, text string }{{"ABC", "Note."}, {"again", "Note."}, {"inner", "BC and again."}} {
		if got := p.LinkState(); got.Count != 3 || got.Index != i+1 || got.Label != choice.label || got.Text != choice.text {
			t.Fatalf("choice %d = %+v, want %+v", i+1, got, choice)
		}
		if i < 2 {
			p.Link(NextLink)
		}
	}
	p.Link(FollowLink)
	if got := p.Reading().Position; got != (history.Position{Offset: 1}) {
		t.Fatalf("inner anchor = %+v, want B at offset 1", got)
	}
}
