package tui

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ader/internal/book"
	"ader/internal/history"
)

const fordNote = "A ford is a shallow river crossing."

func openLinkBook(t *testing.T, play NarrationPlayer) (*AppPresenter, string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("XDG_STATE_HOME", root)
	path := filepath.Join(root, "notes.fb2")
	source := `<FictionBook xmlns:l="http://www.w3.org/1999/xlink">
<body><section><p>One sentence. Two sentences.</p>
<p>The ford<a l:href="#one">[<emphasis>1</emphasis>]</a> and the bridge<a l:href="#two">[2]</a>.</p>
` + strings.Repeat("<p>Walking.</p>", 48) + `
</section></body><body name="notes">
<section id="one"><p>A ford is a shallow river crossing.</p></section>
<section id="two"><p>The other bank.</p></section>
</body></FictionBook>`
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := NewAppPresenter(StartupOptions{Path: path, PlayNarration: play})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p, filepath.Join(root, "ader", "history.jsonl")
}

func linkJournal(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestLinkPreview(t *testing.T) {
	p, journal := openLinkBook(t, nil)
	p.Link(NextLink)
	p.Link(PreviousLink)
	if p.LinkState().Open {
		t.Fatal("opened before layout")
	}
	p.Resize(80, 24)
	before, saved := p.Reading(), linkJournal(t, journal)
	if before.CurrentPage != 1 || before.TotalPages < 3 || !strings.Contains(strings.Join(p.ReadingRows(1, 38), "\n"), "The ford[1] and the bridge[2].") {
		t.Fatalf("opening spread = %+v, %q", before, p.ReadingRows(1, 38))
	}
	first := LinkState{Open: true, Index: 1, Count: 2, Label: "[1]", Text: fordNote}
	second := LinkState{Open: true, Index: 2, Count: 2, Label: "[2]", Text: "The other bank."}
	for _, step := range []struct {
		action LinkAction
		want   LinkState
	}{
		{PreviousLink, second},
		{DismissLinks, LinkState{}},
		{NextLink, first},
		{DismissLinks, LinkState{}},
		{NextLink, second},
		{DismissLinks, LinkState{}},
		{PreviousLink, first},
		{PreviousLink, second},
		{NextLink, first},
		{NextLink, second},
		{PreviousLink, first},
		{DismissLinks, LinkState{}},
	} {
		p.Link(step.action)
		if got := p.LinkState(); got != step.want {
			t.Fatalf("action %d = %+v, want %+v", step.action, got, step.want)
		}
		if p.Reading() != before || !bytes.Equal(saved, linkJournal(t, journal)) {
			t.Fatal("preview changed reading or journal")
		}
	}
}

func TestLinkOneOrNone(t *testing.T) {
	for _, body := range []string{`<p>Alone.</p>`, `<p><a href="#n">Only</a></p><p id="n">Note.</p>`} {
		p := openInlineEPUB(t, body)
		p.Resize(80, 24)
		for _, action := range []LinkAction{PreviousLink, NextLink, NextLink, DismissLinks, PreviousLink} {
			p.Link(action)
			want := LinkState{}
			if action != DismissLinks && strings.Contains(body, "Only") {
				want = LinkState{Open: true, Index: 1, Count: 1, Label: "Only", Text: "Note."}
			}
			if got := p.LinkState(); got != want {
				t.Fatalf("%s action %d = %+v, want %+v", body, action, got, want)
			}
		}
	}
}

func TestLinkOccurrenceReflow(t *testing.T) {
	p := openInlineEPUB(t, `<p><a href="#n">same</a> and <a href="#n">same</a>.</p>`+
		strings.Repeat("<p>Walking.</p>", 10)+`<p><a href="#n">last</a></p><p id="n">Note.</p>`+
		strings.Repeat("<p>Walking.</p>", 30))
	journal := filepath.Join(os.Getenv("XDG_STATE_HOME"), "ader", "history.jsonl")
	p.Resize(80, 24)
	before, saved := p.Reading(), linkJournal(t, journal)
	check := func(index, count int, label string) {
		t.Helper()
		want := LinkState{Open: true, Index: index, Count: count, Label: label, Text: "Note."}
		if index == 0 {
			want = LinkState{}
		}
		if got := p.LinkState(); got != want {
			t.Fatalf("selection = %+v, want %+v", got, want)
		}
	}
	p.Link(NextLink)
	check(1, 3, "same")
	p.Link(DismissLinks)
	p.Link(NextLink)
	check(2, 3, "same")
	p.Resize(80, 12)
	check(2, 2, "same")
	p.Resize(80, 24)
	check(2, 3, "same")
	p.Link(NextLink)
	check(3, 3, "last")
	p.Resize(80, 12)
	check(0, 0, "")
	p.Resize(80, 24)
	p.Link(NextLink)
	check(1, 3, "same")
	p.Link(PreviousLink)
	p.Link(DismissLinks)
	p.Resize(80, 12)
	p.Resize(80, 24)
	p.Link(PreviousLink)
	check(3, 3, "last")
	p.Link(DismissLinks)
	p.Link(NextLink)
	check(1, 3, "same")
	p.Link(DismissLinks)
	p.Resize(80, 12)
	p.Resize(80, 24)
	p.Link(NextLink)
	check(2, 3, "same")
	p.Link(DismissLinks)
	if p.Reading() != before || !bytes.Equal(saved, linkJournal(t, journal)) {
		t.Fatal("browsing or reflow changed reading or journal")
	}
	if err := p.TurnPage(-1); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(journal, journal+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(journal, 0700); err != nil {
		t.Fatal(err)
	}
	if err := p.TurnPage(1); err == nil {
		t.Fatal("page turn unexpectedly saved")
	}
	if err := os.Remove(journal); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(journal+".saved", journal); err != nil {
		t.Fatal(err)
	}
	p.Link(NextLink)
	check(3, 3, "last")
	p.Link(DismissLinks)
	for _, step := range []int{1, -1} {
		if err := p.TurnPage(step); err != nil {
			t.Fatal(err)
		}
	}
	if p.Reading() != before {
		t.Fatalf("return = %+v", p.Reading())
	}
	p.Link(PreviousLink)
	check(3, 3, "last")
	p.Link(DismissLinks)
	p.SetBook(&book.Book{Contents: []book.Block{
		{Inlines: []book.Inline{{Text: "same", Link: "#n"}, {Text: " and "}, {Text: "same", Link: "#n"}, {Text: "."}}},
		{Inlines: []book.Inline{{Text: "last", Link: "#n"}}},
		{ID: "n", Inlines: []book.Inline{{Text: "Note."}}},
	}}, history.Position{})
	p.Resize(80, 24)
	p.Link(NextLink)
	check(1, 3, "same")
}

func TestLinkPrintedTitle(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_STATE_HOME", root)
	path := filepath.Join(root, "title.fb2")
	const text = `<FictionBook xmlns:l="http://www.w3.org/1999/xlink">
<description><title-info><book-title>Part of a long title</book-title><author><nickname>A</nickname></author></title-info></description>
<body><title><p id="whole">Part of a long <emphasis id="section">title</emphasis></p></title>
<section><p>Read the <a l:href="#whole">whole</a> or the <a l:href="#section">suffix</a>.</p></section></body></FictionBook>`
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := NewAppPresenter(StartupOptions{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Resize(80, 24)
	rows := strings.Join(p.ReadingRows(1, 38), "\n")
	if !strings.Contains(rows, "A") || !strings.Contains(rows, "Part of a long title") || !strings.Contains(rows, "Read the whole or the suffix.") {
		t.Fatalf("opening spread = %q", rows)
	}
	p.Link(ShowLinks)
	for _, want := range []string{"Part of a long title", "title"} {
		if got := p.LinkState(); got.Count != 2 || got.Text != want {
			t.Fatalf("preview = %+v, want %q", got, want)
		}
		p.Link(NextLink)
	}
}

func TestLinkSuspendedActions(t *testing.T) {
	p, journal := openLinkBook(t, nil)
	p.Resize(80, 24)
	p.Link(ShowLinks)
	before, saved, preview := p.Reading(), linkJournal(t, journal), p.LinkState()
	if !preview.Open {
		t.Fatal("preview was not opened")
	}
	for _, action := range []struct {
		name string
		run  func()
	}{
		{"layout", p.ToggleSpread},
		{"next page", func() { _ = p.TurnPage(1) }},
		{"chapters", func() { _ = p.Chapter(ShowChapters, 0) }},
		{"book dialog", func() { _ = p.BookDialog(ShowRecentBooks) }},
		{"selection", func() { p.SelectionInput(StartSelection, false) }},
		{"theme", func() { p.ThemePicker(ShowThemes) }},
		{"help", func() { p.HelpInput(ToggleHelp) }},
		{"search", func() { p.Search(ShowSearch, 0) }},
		{"bookmarks", p.OpenBookmarks},
		{"navigation", func() { p.OpenNavigation(80, 24) }},
		{"narration", func() { _ = p.NarrationInput(ToggleNarration) }},
	} {
		action.run()
		if p.Reading() != before || p.LinkState() != preview || p.Selecting() || p.Narration().Active ||
			p.Chapters().Open || p.Books().Open || p.Themes().Open || p.Help() != "" || p.SearchState().Open {
			t.Fatalf("%s changed the suspended reader: %+v, %+v", action.name, p.Reading(), p.LinkState())
		}
	}
	if !bytes.Equal(saved, linkJournal(t, journal)) {
		t.Fatal("disabled actions wrote the journal")
	}
}
