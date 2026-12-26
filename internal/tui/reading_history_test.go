package tui

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ader/internal/history"
)

const crossingStart = "préface.\nOpening\nA [1] and [2] and lost.\nThe other bank.\n"

func openCrossing(t *testing.T, play NarrationPlayer) (*AppPresenter, string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("XDG_STATE_HOME", root)
	path := filepath.Join(root, "crossing.fb2")
	text := `<FictionBook xmlns:l="http://www.w3.org/1999/xlink">
<body><section><p>préface.</p></section><section><title><p>Opening</p></title>
<p>A <a l:href="#short">[1]</a> and <a l:href="#long">[2]</a> and <a l:href="#lost">lost</a>.</p>
<p id="short">The other bank.</p>` + strings.Repeat("<p>Walking.</p>", 48) + `
</section></body><body name="notes"><section id="long"><p>The long crossing.</p>` +
		strings.Repeat("<p>Details.</p>", 60) + `</section></body></FictionBook>`
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := NewAppPresenter(StartupOptions{Path: path, PlayNarration: play})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p, filepath.Join(root, "ader", "history.jsonl")
}

func TestLinkHistory(t *testing.T) {
	p, journal := openCrossing(t, nil)
	p.Resize(80, 24)
	origin := history.Position{Offset: len("préface.\n"), Row: 1}
	short := history.Position{Offset: len("préface.\nOpening\nA [1] and [2] and lost.\n")}
	long := history.Position{Offset: len(crossingStart) + 48*len("Walking.\n")}
	if err := p.SetReadingPage(1, origin); err != nil {
		t.Fatal(err)
	}
	check := func(want history.Position) {
		t.Helper()
		if got := p.Reading(); got.Position != want || got.CurrentPage != p.PageAtPosition(want) {
			t.Fatalf("reading = %+v, want %+v", got, want)
		}
	}
	saved := linkJournal(t, journal)
	p.NavigateHistory(Back)
	p.NavigateHistory(Forward)
	check(origin)
	if !bytes.Equal(saved, linkJournal(t, journal)) {
		t.Fatal("empty history wrote to journal")
	}
	p.Link(ShowLinks)
	if state := p.LinkState(); state.Text != "The other bank." || state.Count != 3 {
		t.Fatalf("first reference = %+v", state)
	}
	p.Link(FollowLink)
	check(short)
	if p.LinkState().Open || p.Reading().CurrentPage != 1 {
		t.Fatal("same-page jump did not return to first page")
	}
	p.Link(NextLink)
	if state := p.LinkState(); !strings.HasPrefix(state.Text, "The long crossing.\nDetails.") {
		t.Fatalf("long note = %+v", state)
	}
	fail := func() {
		t.Helper()
		if err := os.Rename(journal, journal+".saved"); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(journal, 0700); err != nil {
			t.Fatal(err)
		}
	}
	restore := func() {
		t.Helper()
		if err := os.Remove(journal); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(journal+".saved", journal); err != nil {
			t.Fatal(err)
		}
	}
	fail()
	p.Link(FollowLink)
	check(short)
	if state := p.LinkState(); !state.Open || state.Label != "[2]" || !strings.Contains(state.Message, "Retry") {
		t.Fatalf("failed jump = %+v", state)
	}
	restore()
	p.Link(FollowLink)
	check(long)
	if p.LinkState().Open || p.Reading().CurrentPage <= 2 {
		t.Fatal("long note did not open offscreen")
	}
	if !strings.Contains(strings.Join(p.ReadingRows(p.Reading().CurrentPage, 38), "\n"), "The long crossing.") {
		t.Fatal("destination passage missing from page")
	}
	p.Resize(64, 18)
	check(long)
	if err := p.TurnPage(1); err != nil {
		t.Fatal(err)
	}
	onward := p.Reading().Position
	if onward.Offset <= long.Offset {
		t.Fatal("reading onward did not advance")
	}
	fail()
	p.NavigateHistory(Back)
	check(onward)
	restore()
	p.NavigateHistory(Back)
	check(short)
	p.Link(ShowLinks)
	if state := p.LinkState(); state.Count != 3 {
		t.Fatalf("references after reflow = %+v", state)
	}
	p.Link(PreviousLink)
	p.Link(FollowLink)
	if state := p.LinkState(); !state.Open || state.Label != "lost" || state.Message != "Link not found" {
		t.Fatalf("broken link = %+v", state)
	}
	check(short)
	p.Link(DismissLinks)
	saved = linkJournal(t, journal)
	p.Link(NextLink)
	p.Link(FollowLink)
	check(short)
	if !bytes.Equal(saved, linkJournal(t, journal)) {
		t.Fatal("identical jump saved a duplicate")
	}
	p.NavigateHistory(Back)
	check(origin)
	p.NavigateHistory(Forward)
	check(short)
	fail()
	p.NavigateHistory(Forward)
	check(short)
	restore()
	p.Resize(80, 24)
	p.NavigateHistory(Forward)
	check(onward)
	p.NavigateHistory(Forward)
	check(onward)
	p.NavigateHistory(Back)
	check(short)
	p.NavigateHistory(Back)
	check(origin)
	if !bytes.Contains(linkJournal(t, journal), []byte(`"position_row":1`)) {
		t.Fatal("missing row discriminator in journal")
	}
}
