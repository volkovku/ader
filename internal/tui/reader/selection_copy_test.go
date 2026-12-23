package reader_test

import (
	"archive/zip"
	"bytes"
	"image"
	"testing"

	"ader/internal/book"
	"ader/internal/epub"
	"ader/internal/history"
	"ader/internal/tui/reader"
	"ader/internal/tui/ui"
)

func assertSelectionCopy(t *testing.T, r *reader.ReaderPresenter, theme ui.Theme, rendered, want string) {
	t.Helper()
	before := r.Selection(theme)
	if !before.Active || before.Text != rendered {
		t.Fatalf("rendered selection = %+v, want active with text %q", before, rendered)
	}
	position := r.Reading()
	calls, payload := 0, ""
	ended := r.CopySelection(func(text string) error {
		calls++
		payload = text
		return nil
	}, theme)
	if want == "" {
		if ended || calls != 0 || r.Selection(theme) != before {
			t.Fatalf("non-copyable range changed: ended=%t, clipboard=%q (%d calls), selection=%+v", ended, payload, calls, r.Selection(theme))
		}
	} else if !ended || calls != 1 || payload != want || r.Selecting() {
		t.Fatalf("copy = %q (%d calls), ended=%t, selecting=%t; want %q and closed selection", payload, calls, ended, r.Selecting(), want)
	}
	if got := r.Reading(); got != position {
		t.Fatalf("copy changed reading position: %+v to %+v", position, got)
	}
}

func TestSelectionClipboardWrapBoundaries(t *testing.T) {
	const prose = "e\u0301 go sé abcdefghijklmnop"
	theme := ui.Theme{Paragraph: ui.ParagraphStyle{Alignment: ui.AlignJustify}}
	const (
		right = reader.SelectionRight
		left  = reader.SelectionLeft
		end   = reader.SelectionLineEnd
	)
	for _, tc := range []struct {
		name, text, rendered, want string
		before, extend             []reader.SelectionAction
	}{
		{"justification gap", prose, "   ", " ", []reader.SelectionAction{right}, []reader.SelectionAction{right}},
		{"whitespace omitted at wrap", prose, "", " ", []reader.SelectionAction{end}, []reader.SelectionAction{right}},
		{"justified and mid-word wraps", prose, "   go   sé\nabcdefghijkl\nmnop", " go sé abcdefghijklmnop", []reader.SelectionAction{right}, []reader.SelectionAction{reader.SelectionParagraphEnd}},
		{"mid-word wrap alone", "abcdefghijkle\u0301zzz", "", "", []reader.SelectionAction{end}, []reader.SelectionAction{right}},
		{"partial grapheme boundaries around mid-word wrap", "abcdefghijkle\u0301zzz", "l\ne\u0301", "le\u0301", []reader.SelectionAction{end, left}, []reader.SelectionAction{right, right, right}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := reader.ReaderPresenter{Loaded: true, Width: 16, Height: 12, SourceLines: []reader.SourceLine{{Text: tc.text, Paragraph: true}}}
			r.Reflow(theme)
			r.SelectionInput(reader.StartSelection, false, theme)
			for _, a := range tc.before {
				r.SelectionInput(a, false, theme)
			}
			for _, a := range tc.extend {
				r.SelectionInput(a, true, theme)
			}
			assertSelectionCopy(t, &r, theme, tc.rendered, tc.want)
		})
	}
}

func TestSelectionClipboardSourceRowsAndDecorations(t *testing.T) {
	theme := ui.Theme{
		Chapter:          ui.ChapterStyle{Alignment: ui.AlignCenter, Uppercase: true, Prefix: "[", Suffix: "]", SpaceBelow: 1},
		ParagraphSpacing: 2,
	}
	b := book.Book{Contents: []book.Block{
		{Kind: book.ChapterTitle, Children: []book.Block{{Kind: book.Heading, Inlines: []book.Inline{
			{Text: "ſe\u0301", Strong: true}, {Kind: book.LineBreak}, {Kind: book.LineBreak}, {Text: "Nu"},
		}}}},
		{Inlines: []book.Inline{{Kind: book.Image, ResourceID: "figure"}}},
		{Kind: book.Separator},
		{Kind: book.List, Children: []book.Block{{Kind: book.ListItem, Children: []book.Block{{Kind: book.Paragraph, Inlines: []book.Inline{
			{Text: "H"}, {Kind: book.Subscript}, {Text: "2"}, {Kind: book.ScriptEnd}, {Text: "O"},
		}}}}}},
	}}
	r := reader.ReaderPresenter{Width: 40, Height: 20}
	r.SetBook(&b, history.Position{})
	r.Images = reader.BookImages{"figure": {Size: image.Config{Width: 8, Height: 8}}}
	r.Reflow(theme)
	r.SelectionInput(reader.StartSelection, false, theme)
	r.SelectionInput(reader.SelectionRight, true, theme)
	assertSelectionCopy(t, &r, theme, "[", "")
	r.SelectionInput(reader.SelectionRight, false, theme)
	r.SelectionInput(reader.SelectionRight, false, theme)
	r.SelectionInput(reader.SelectionDown, true, theme)
	r.SelectionInput(reader.SelectionLineEnd, true, theme)
	assertSelectionCopy(t, &r, theme, "E\u0301 NU]\n- H_{2}O", "e\u0301\n\nNu\nH2O")
}

func TestSelectionClipboardOnlySourceNewlines(t *testing.T) {
	theme := ui.Theme{ParagraphSpacing: 3}
	b := book.Book{Contents: []book.Block{{Kind: book.Paragraph, Inlines: []book.Inline{
		{Text: "one"}, {Kind: book.LineBreak}, {Kind: book.LineBreak}, {Text: "two"},
	}}}}
	r := reader.ReaderPresenter{Width: 20, Height: 12}
	r.SetBook(&b, history.Position{})
	r.Reflow(theme)
	r.SelectionInput(reader.StartSelection, false, theme)
	r.SelectionInput(reader.SelectionLineEnd, false, theme)
	r.SelectionInput(reader.SelectionRight, true, theme)
	assertSelectionCopy(t, &r, theme, "", "\n\n")
}

func openClipboardEPUB(t *testing.T, body string) *book.Book {
	t.Helper()
	var file bytes.Buffer
	archive := zip.NewWriter(&file)
	for name, content := range map[string]string{
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="book.opf"/></rootfiles></container>`,
		"book.opf": `<package version="3.0"><manifest>
			<item id="body" href="body.xhtml" media-type="application/xhtml+xml"/>
			</manifest><spine><itemref idref="body"/></spine></package>`,
		"body.xhtml": "<html><body>" + body + "</body></html>",
	} {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := epub.OpenReader(bytes.NewReader(file.Bytes()), int64(file.Len()))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSelectionClipboardEPUBSourceWhitespaceAndImageLabel(t *testing.T) {
	b := openClipboardEPUB(t, "<p>One&nbsp;&nbsp;&#8239;&#8199;Two</p><pre>A\tB</pre><p>L<img src=\"image.png\" alt=\"image\"/>R</p>")
	theme := ui.Theme{}
	for _, tc := range []struct {
		name, rendered, want  string
		offset, skip, selectN int
	}{
		{"non-ASCII spaces", "One Two", "One\u00a0\u00a0\u202f\u2007Two", 0, 0, 0},
		{"tab", "A       B", "A\tB", len("One Two\n"), 0, 0},
		{"image label only", "[image]", "", len("One Two\nA B\n"), 1, len("[image]")},
		{"image label with text", "L[image]R", "LR", len("One Two\nA B\n"), 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := reader.ReaderPresenter{Width: 40, Height: 5}
			r.SetBook(b, history.Position{Offset: tc.offset})
			r.Reflow(theme)
			if got, want := r.TextLength, len("One Two\nA B\nL[image]R"); got != want {
				t.Fatalf("saved-position length = %d, want unchanged %d", got, want)
			}
			if got := r.PagePosition(r.CurrentPage).Offset; got != tc.offset {
				t.Fatalf("page-start offset = %d, want unchanged %d", got, tc.offset)
			}
			r.SelectionInput(reader.StartSelection, false, theme)
			for i := 0; i < tc.skip; i++ {
				r.SelectionInput(reader.SelectionRight, false, theme)
			}
			if tc.selectN == 0 {
				r.SelectionInput(reader.SelectionLineEnd, true, theme)
			}
			for i := 0; i < tc.selectN; i++ {
				r.SelectionInput(reader.SelectionRight, true, theme)
			}
			assertSelectionCopy(t, &r, theme, tc.rendered, tc.want)
		})
	}
}

func TestSelectionClipboardCollapsibleSpacesNextToUnicodeSpaces(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
	}{
		{"ordinary before literal", "A &nbsp;B", " \u00a0"},
		{"ordinary after literal", "A&nbsp; B", "\u00a0 "},
		{"mixed runs across inline styles", "A \t<strong>&nbsp;</strong> \t<em>&#8239;</em> &#8199;\t B", " \u00a0 \u202f \u2007 "},
		{"ordinary run still collapses", "A \t B", " "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := openClipboardEPUB(t, "<p>"+tc.body+"</p>")
			r := reader.ReaderPresenter{Width: 40, Height: 10}
			r.SetBook(b, history.Position{})
			theme := ui.Theme{}
			r.Reflow(theme)
			if got, want := r.TextLength, len("A B"); got != want {
				t.Fatalf("journal length = %d, want unchanged %d", got, want)
			}
			r.SelectionInput(reader.StartSelection, false, theme)
			r.SelectionInput(reader.SelectionRight, false, theme)
			r.SelectionInput(reader.SelectionRight, true, theme)
			assertSelectionCopy(t, &r, theme, " ", tc.want)

			r.SelectionInput(reader.StartSelection, false, theme)
			r.SelectionInput(reader.SelectionLineEnd, true, theme)
			assertSelectionCopy(t, &r, theme, "A B", "A"+tc.want+"B")
		})
	}
}

func TestSelectionClipboardStandaloneImageDoesNotAddRows(t *testing.T) {
	for _, tc := range []struct {
		name, alt, rendered, want string
		blank                     bool
	}{
		{"unlabeled image", "", "Before\nAfter", "Before\nAfter", false},
		{"labeled image", "illustration", "Before\n[illustration]\nAfter", "Before\nAfter", false},
		{"unlabeled image and blank row", "", "Before\nAfter", "Before\n\nAfter", true},
		{"labeled image and blank row", "illustration", "Before\n[illustration]\nAfter", "Before\n\nAfter", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			after := []book.Inline{{Text: "After"}}
			if tc.blank {
				after = []book.Inline{{Kind: book.LineBreak}, {Text: "After"}}
			}
			b := book.Book{Contents: []book.Block{
				{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "Before"}}},
				{Kind: book.Paragraph, Inlines: []book.Inline{{Kind: book.Image, Text: tc.alt, ResourceID: "figure"}}},
				{Kind: book.Paragraph, Inlines: after},
			}}
			r := reader.ReaderPresenter{Width: 40, Height: 20}
			r.SetBook(&b, history.Position{})
			r.Images = reader.BookImages{"figure": {Size: image.Config{Width: 8, Height: 8}}}
			theme := ui.Theme{}
			r.Reflow(theme)
			r.SelectionInput(reader.StartSelection, false, theme)
			r.SelectionInput(reader.SelectionDown, true, theme)
			r.SelectionInput(reader.SelectionDown, true, theme)
			r.SelectionInput(reader.SelectionLineEnd, true, theme)
			assertSelectionCopy(t, &r, theme, tc.rendered, tc.want)
		})
	}
}

func TestSelectionClipboardScriptStyledImages(t *testing.T) {
	const imageTag = `<img src="map.png" alt="Map"/>`
	for _, tc := range []struct {
		name, body, rendered, want, positionText string
	}{
		{"standalone superscript", `<p>A</p><p><sup>` + imageTag + `</sup></p><p>B</p>`, "A\n^{[Map]}\nB", "A\nB", "A\n[Map]\nB"},
		{"standalone subscript", `<p>A</p><p><sub>` + imageTag + `</sub></p><p>B</p>`, "A\n_{[Map]}\nB", "A\nB", "A\n[Map]\nB"},
		{"text alongside image", `<p>A</p><p><sup>` + imageTag + `X</sup></p><p>B</p>`, "A\n^{[Map]X}\nB", "A\nX\nB", "A\n[Map]X\nB"},
		{"explicit breaks around image", `<p>A<br><sup>` + imageTag + `</sup><br>B</p>`, "A\n^{[Map]}\nB", "A\n\nB", "A\n[Map]\nB"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := openClipboardEPUB(t, tc.body)
			r := reader.ReaderPresenter{Width: 40, Height: 20}
			r.SetBook(b, history.Position{})
			theme := ui.Theme{}
			r.Reflow(theme)
			if got, want := r.TextLength, len(tc.positionText); got != want {
				t.Fatalf("journal length = %d, want unchanged %d", got, want)
			}
			r.SelectionInput(reader.StartSelection, false, theme)
			r.SelectionInput(reader.SelectionDown, true, theme)
			r.SelectionInput(reader.SelectionDown, true, theme)
			r.SelectionInput(reader.SelectionLineEnd, true, theme)
			assertSelectionCopy(t, &r, theme, tc.rendered, tc.want)
		})
	}
}

func TestSelectionClipboardImageBetweenExplicitLineBreaks(t *testing.T) {
	for _, tc := range []struct {
		name, alt, rendered string
	}{
		{"unlabeled", "", "A\nB"},
		{"labeled", "Map", "A\n[Map]\nB"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := book.Book{Contents: []book.Block{{Kind: book.Paragraph, Inlines: []book.Inline{
				{Text: "A"}, {Kind: book.LineBreak}, {Kind: book.Image, Text: tc.alt, ResourceID: "figure"},
				{Kind: book.LineBreak}, {Text: "B"},
			}}}}
			r := reader.ReaderPresenter{Width: 40, Height: 20}
			r.SetBook(&b, history.Position{})
			r.Images = reader.BookImages{"figure": {Size: image.Config{Width: 8, Height: 8}}}
			theme := ui.Theme{}
			r.Reflow(theme)
			r.SelectionInput(reader.StartSelection, false, theme)
			r.SelectionInput(reader.SelectionDown, true, theme)
			r.SelectionInput(reader.SelectionDown, true, theme)
			r.SelectionInput(reader.SelectionLineEnd, true, theme)
			assertSelectionCopy(t, &r, theme, tc.rendered, "A\n\nB")
		})
	}
}

func TestSelectionClipboardUnicodeSpacesBetweenRows(t *testing.T) {
	for _, tc := range []struct {
		name, left, right, want string
	}{
		{"literal space at each edge", "left\u202f", "\u2007right", "\u202f\n\u2007"},
		{"ordinary runs inside row edges", "left \u202f \t", " \t\u2007 right", " \u202f\n\u2007 "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			theme := ui.Theme{}
			b := book.Book{Contents: []book.Block{{Kind: book.Paragraph, Inlines: []book.Inline{
				{Text: tc.left}, {Kind: book.LineBreak}, {Text: tc.right},
			}}}}
			r := reader.ReaderPresenter{Width: 40, Height: 10}
			r.SetBook(&b, history.Position{})
			r.Reflow(theme)
			if got, want := r.TextLength, len("left\nright"); got != want {
				t.Fatalf("journal length = %d, want unchanged %d", got, want)
			}
			r.SelectionInput(reader.StartSelection, false, theme)
			r.SelectionInput(reader.SelectionLineEnd, false, theme)
			r.SelectionInput(reader.SelectionRight, true, theme)
			assertSelectionCopy(t, &r, theme, "", tc.want)
		})
	}
}

func TestSelectionClipboardPrintedTitlePageWhitespace(t *testing.T) {
	theme := ui.Theme{}
	b := book.Book{Contents: []book.Block{
		{Kind: book.TitlePage, Children: []book.Block{
			{Kind: book.Preformatted, Inlines: []book.Inline{{Text: "Print  Title\tEnd"}}},
		}},
		{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "Body"}}},
	}}
	r := reader.ReaderPresenter{Width: 40, Height: 5}
	r.SetBook(&b, history.Position{})
	r.Reflow(theme)
	if got, want := r.PagePosition(2).Offset, len("Print Title End\n"); got != want {
		t.Fatalf("body position = %d, want unchanged %d", got, want)
	}
	if got := r.ReadingRows(1, r.PageWidth); len(got) != 1 || got[0] != "Print  Title    End" {
		t.Fatalf("printed title layout changed: %q", got)
	}
	r.SelectionInput(reader.StartSelection, false, theme)
	for i := 0; i < len("Print"); i++ {
		r.SelectionInput(reader.SelectionRight, false, theme)
	}
	r.SelectionInput(reader.SelectionRight, true, theme)
	r.SelectionInput(reader.SelectionRight, true, theme)
	assertSelectionCopy(t, &r, theme, "  ", "  ")

	r.SelectionInput(reader.StartSelection, false, theme)
	r.SelectionInput(reader.SelectionLineEnd, true, theme)
	assertSelectionCopy(t, &r, theme, "Print  Title    End", "Print  Title\tEnd")
}

func TestSelectionClipboardPreformattedSourceSpaces(t *testing.T) {
	theme := ui.Theme{}
	b := book.Book{Contents: []book.Block{{Kind: book.Preformatted, Inlines: []book.Inline{
		{Text: "  A  H"}, {Kind: book.Subscript}, {Text: "2"}, {Kind: book.ScriptEnd}, {Text: "  Z  "},
		{Kind: book.LineBreak}, {Text: "  "}, {Kind: book.LineBreak}, {Text: "  End"},
	}}}}
	r := reader.ReaderPresenter{Width: 30, Height: 12}
	r.SetBook(&b, history.Position{})
	r.Reflow(theme)
	r.SelectionInput(reader.StartSelection, false, theme)
	r.SelectionInput(reader.SelectionDown, true, theme)
	r.SelectionInput(reader.SelectionLineEnd, true, theme)
	assertSelectionCopy(t, &r, theme, "A  H_{2}  Z\nEnd", "A  H2  Z  \n  \n  End")
}
