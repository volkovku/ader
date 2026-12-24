package mobi_test

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"ader/internal/mobi"
	"ader/internal/mobi/mobitest"
	"ader/internal/tts"
	"ader/internal/tui/chapters"
	"ader/internal/tui/reader"
	"ader/internal/tui/ui"
)

func TestMOBIContentsFallback(t *testing.T) {
	const prefix = `<html><head><guide><reference type="toc" filepos="0000000000"/></guide></head><body><p>caf` + "\xe9" + `</p>`
	const part = `<h1>Heading</h1><p>Passage</p>`
	const toc = `<ol><li><a filepos="0000000000">Chapter</a></li></ol><p><a href="#missing">Ordinary link</a></p></body></html>`
	for _, target := range []int{len(prefix), 9999} {
		text := strings.Replace(prefix+part+toc, "0000000000", fmt.Sprintf("%010d", len(prefix)+len(part)), 1)
		text = strings.Replace(text, "0000000000", fmt.Sprintf("%010d", target), 1)
		data := mobitest.Book{Encoding: 1252, Text: [][]byte{[]byte(text)}}.Bytes()
		b, err := mobi.OpenReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		source := reader.ReadingLines(b)
		entries := chapters.TocChapters(source, b.TOC)
		want := "Chapter"
		if target == 9999 {
			want = "Heading"
		}
		if len(entries) != 1 || entries[0].Title != want || source[entries[0].Source].Text != "Heading" || source[len(source)-1].Text != "Ordinary link" {
			t.Fatalf("TOC = %+v, entries = %+v, source = %+v", b.TOC, entries, source)
		}
	}
}

func TestMOBIStaleGuide(t *testing.T) {
	const text = `<html><head><guide><reference type="toc" href="#start"/></guide></head><body><div id="start"><h1>Chapter</h1><p>Opening paragraph</p></div></body></html>`
	data := mobitest.Book{Text: [][]byte{[]byte(text)}}.Bytes()
	b, err := mobi.OpenReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	source := reader.ReadingLines(b)
	if len(source) != 2 || source[1].Text != "Opening paragraph" || len(b.TOC) != 0 {
		t.Fatalf("source = %+v, TOC = %+v", source, b.TOC)
	}
}

func TestMOBIContentsBoundary(t *testing.T) {
	const prefix = `<html><head><guide><reference type="toc" href="#toc"/></guide></head><body>`
	const list = `<p><a href="#ch">Chapter</a></p>`
	const prose = `<p id="ch">Opening paragraph<a href="#note">1</a></p><p id="note">Footnote</p>`
	for _, markup := range []string{
		`<p id="toc"><a href="#ch">Chapter</a></p>` + prose,
		`<div id="toc">` + list + prose + `</div>`,
		`<div id="toc"><h1>Heading</h1>` + prose + `</div>`,
	} {
		data := mobitest.Book{Text: [][]byte{[]byte(prefix + markup + "</body></html>")}}.Bytes()
		b, err := mobi.OpenReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		source := reader.ReadingLines(b)
		entries := chapters.TocChapters(source, b.TOC)
		if len(source) < 2 || source[len(source)-2].Text != "Opening paragraph1" || source[len(source)-1].Text != "Footnote" || len(entries) != 1 {
			t.Fatalf("source = %+v, chapters = %+v", source, entries)
		}
		if strings.Contains(markup, list) || strings.HasPrefix(markup, "<p") {
			if len(source) != 2 || entries[0].Title != "Chapter" || entries[0].Source != 0 {
				t.Fatalf("source = %+v, chapters = %+v", source, entries)
			}
		}
	}
}

func TestMOBIMultiRowContents(t *testing.T) {
	const prefix = `<html><head><guide><reference type="toc" href="#toc"/></guide></head><body>`
	const first = `<a href="#ch">One</a>`
	const second = `<a href="#ch2">Two</a>`
	const prose = `<p id="ch">Hello<a href="#note">1</a></p><p id="ch2">World</p><p id="note">Note</p>`
	for _, list := range []string{
		`<div id="toc">` + first + `<br/>` + second + `</div>` + prose,
		`<div id="toc"><div>` + first + `</div><div>` + second + `</div></div>` + prose,
		`<ul id="toc"><li>1. ` + first + `</li><li>2. ` + second + `</li></ul>` + prose,
		`<div id="toc">` + first + `<br/>` + second + prose + `</div>`,
	} {
		data := mobitest.Book{Text: [][]byte{[]byte(prefix + list + "</body></html>")}}.Bytes()
		b, err := mobi.OpenReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		source := reader.ReadingLines(b)
		entries := chapters.TocChapters(source, b.TOC)
		if len(entries) != 2 || entries[0].Title != "One" || entries[1].Title != "Two" || entries[0].Source != 0 || entries[1].Source != 1 {
			t.Fatalf("list = %s, chapters = %+v", list, entries)
		}
		plan := tts.Build(b, tts.Options{})
		if len(source) != 3 || len(plan.Sentences) != 3 {
			t.Fatalf("source = %+v, sentences = %+v", source, plan.Sentences)
		}
		for i, want := range []string{"Hello1", "World", "Note"} {
			if source[i].Text != want || plan.Sentences[i].Text != want {
				t.Fatalf("source = %+v, sentence = %+v", source[i], plan.Sentences[i])
			}
		}
	}
}

func TestMOBITargets(t *testing.T) {
	const prefix = `<p>Перед &amp; text </p>`
	const inline = `<p>Before <em>the passage</em> and a link</p>`
	for _, tc := range []struct{ body, point, first, second string }{
		{prefix + "\n  <h1>Next</h1>", "\n  ", "Перед & text", "Next"},
		{inline, "the passage", "Before", "the passage and a link"},
		{`<p>Jack &amp; Jill</p><h1>Heading</h1>`, "amp;", "Jack & Jill", "Heading"},
	} {
		text := tc.body + fmt.Sprintf(`<nav role="doc-toc"><a filepos="%d">Chapter</a></nav>`, strings.Index(tc.body, tc.point))
		input := mobitest.Book{Text: [][]byte{[]byte(text)}}.Bytes()
		b, err := mobi.OpenReader(bytes.NewReader(input), int64(len(input)))
		if err != nil {
			t.Fatal(err)
		}
		source := reader.ReadingLines(b)
		entries := chapters.TocChapters(source, b.TOC)
		if len(source) != 2 || source[0].Text != tc.first || source[1].Text != tc.second || len(entries) != 1 || entries[0].Source != 1 || entries[0].Offset != len(tc.first)+1 {
			t.Fatalf("source = %+v, chapters = %+v", source, entries)
		}
		if tc.point == "amp;" && len(b.TOC) != 0 {
			t.Fatalf("invalid target = %+v", b.TOC)
		}
		r := reader.ReaderPresenter{SourceLines: source}
		for _, width := range []int{20, 9} {
			r.Paginate(width, 1, 1, ui.Theme{})
			pos := chapters.Position(&r, entries[0])
			line := r.Lines[r.PageStarts[r.PageAtPosition(pos)-1]]
			if pos.Offset != len(tc.first)+1 || !strings.HasPrefix(tc.second, line.Text) || line.Text == "" {
				t.Fatalf("jump = %+v, page = %+v", pos, line)
			}
		}
	}
}

func TestMOBIOrdinaryInlineLink(t *testing.T) {
	const text = `<p>Before the passage</p><p><a filepos="10">ordinary</a></p>`
	input := mobitest.Book{Text: [][]byte{[]byte(text)}}.Bytes()
	b, err := mobi.OpenReader(bytes.NewReader(input), int64(len(input)))
	if err != nil {
		t.Fatal(err)
	}
	source := reader.ReadingLines(b)
	if len(source) != 2 || source[0].Text != "Before the passage" || len(b.TOC) != 0 {
		t.Fatalf("source = %+v, TOC = %+v", source, b.TOC)
	}
}

func TestMOBILinkWithTarget(t *testing.T) {
	const text = `<p><a href="#end">A linked text</a></p><p id="end"><a filepos="22">Back</a></p>`
	input := mobitest.Book{Text: [][]byte{[]byte(text)}}.Bytes()
	b, err := mobi.OpenReader(bytes.NewReader(input), int64(len(input)))
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range b.Contents[0].Inlines {
		if run.Text != "" && run.Link != "#end" {
			t.Fatalf("lost link on %+v", run)
		}
	}
}

func TestMOBIGuidePageBreak(t *testing.T) {
	const prefix = `<html><head><guide><reference type="toc" filepos="0000000000"/></guide></head><body><p>First.</p>`
	const list = `<mbp:pagebreak/><ol><li><a href="#ch">Entry</a></li></ol><h1 id="ch">Heading</h1></body></html>`
	text := strings.Replace(prefix+list, "0000000000", fmt.Sprintf("%010d", len(prefix)), 1)
	input := mobitest.Book{Text: [][]byte{[]byte(text)}}.Bytes()
	b, err := mobi.OpenReader(bytes.NewReader(input), int64(len(input)))
	if err != nil {
		t.Fatal(err)
	}
	source := reader.ReadingLines(b)
	entries := chapters.TocChapters(source, b.TOC)
	if len(entries) != 1 || entries[0].Title != "Entry" || len(source) != 2 || source[1].Text != "Heading" || entries[0].Source != 1 {
		t.Fatalf("source = %+v, chapters = %+v", source, entries)
	}
	plan := tts.Build(b, tts.Options{})
	if len(plan.Sentences) != 2 || plan.Sentences[1].Text != "Heading" {
		t.Fatalf("speech = %+v", plan)
	}
}

func TestMOBIHiddenText(t *testing.T) {
	const text = `<p>First <span style="color: red; Display : NONE !important">secret</span>phrase.</p><div style="display:none"><p>Invisible.</p></div><p style="display:inline">Last.</p>`
	input := mobitest.Book{Text: [][]byte{[]byte(text)}}.Bytes()
	b, err := mobi.OpenReader(bytes.NewReader(input), int64(len(input)))
	if err != nil {
		t.Fatal(err)
	}
	source := reader.ReadingLines(b)
	plan := tts.Build(b, tts.Options{})
	if len(source) != 2 || len(plan.Sentences) != 2 {
		t.Fatalf("source = %+v, plan = %+v", source, plan)
	}
	for i, want := range []string{"First phrase.", "Last."} {
		if source[i].Text != want || plan.Sentences[i].Text != want {
			t.Fatalf("source = %+v, speech = %+v", source[i], plan.Sentences[i])
		}
	}
}
