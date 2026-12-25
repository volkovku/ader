package tui_test

import (
	"bytes"
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ader/internal/book"
	"ader/internal/bookexport"
	"ader/internal/bookfile"
	"ader/internal/history"
	"ader/internal/piper"
	"ader/internal/tts"
	"ader/internal/tui"
	"ader/internal/tui/booksearch"
	"ader/internal/tui/navigationmenu"
	"ader/internal/tui/reader"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
)

func TestBookSearchPreview(t *testing.T) {
	root := presenterHome(t)
	path := filepath.Join(root, "wood.fb2")
	body := "<FictionBook><body><section>" + strings.Repeat("<p>One.</p>", 48) +
		"</section><section><title><p>Wood</p></title><p>At dusk the fox left the wood.</p></section></body></FictionBook>"
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	playing, advance, queued := make(chan struct{}), make(chan struct{}), make(chan struct{})
	play := func(ctx context.Context, _ *piper.Playback, _ string, _ int, next func() (tts.Sentence, bool),
		ready func(), highlight func(tts.Source), _ piper.DownloadUI) error {
		ready()
		close(playing)
		select {
		case <-advance:
		case <-ctx.Done():
			return ctx.Err()
		}
		for sentence, ok := next(); ok; sentence, ok = next() {
			if strings.Contains(sentence.Text, "fox") {
				highlight(sentence.Source)
				break
			}
		}
		close(queued)
		<-ctx.Done()
		return ctx.Err()
	}
	p, err := tui.NewAppPresenter(tui.StartupOptions{Path: path, PlayNarration: play})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Resize(80, 24)
	original := p.Reading()
	const passage = "At dusk the fox left the wood."
	target := 0
	for page := 1; page <= original.TotalPages; page++ {
		if strings.Contains(strings.Join(p.ReadingRows(page, 36), "\n"), passage) {
			target = page
		}
	}
	if target <= original.Visible {
		t.Fatalf("fixture needs a later page, got %d in %+v", target, original)
	}
	journal := filepath.Join(root, "ader", "history.jsonl")
	before, err := os.ReadFile(journal)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.NarrationInput(tui.ToggleNarration); err != nil {
		t.Fatal(err)
	}
	select {
	case <-playing:
	case <-time.After(2 * time.Second):
		t.Fatal("narration did not start")
	}
	p.ApplyPending()
	if !p.Narration().Playing || p.Reading() != original {
		t.Fatalf("fixture playback = %+v, reading = %+v", p.Narration(), p.Reading())
	}
	close(advance)
	select {
	case <-queued:
	case <-time.After(2 * time.Second):
		t.Fatal("narration did not queue a later highlight")
	}
	p.Search(tui.ShowSearch, 0)
	if s := p.SearchState(); !s.Open || s.Query != "" || p.Narration().Active {
		t.Fatalf("opening search = %+v, narration = %+v", s, p.Narration())
	}
	for _, ch := range "fox" {
		p.Search(tui.EditSearchQuery, ch)
	}
	p.Search(tui.SubmitSearch, 0)
	if !p.SearchState().Searching {
		t.Fatal("submission did not start a scan")
	}
	if s := tui.WaitForSearch(t, p); !s.Preview || s.Page != target || s.Chapter != "Wood" ||
		!strings.Contains(s.Excerpt, passage) || s.Position != (history.Position{Offset: 257}) {
		t.Fatalf("preview = %+v, want page %d", s, target)
	}
	if got := p.Reading(); got != original {
		t.Fatalf("preview changed reading from %+v to %+v", original, got)
	}
	p.Search(tui.DismissSearch, 0)
	p.ApplyPending()
	if p.SearchState() != (tui.SearchState{}) || p.Reading() != original || p.Narration().Active {
		t.Fatalf("after cancellation = %+v, %+v, %+v", p.SearchState(), p.Reading(), p.Narration())
	}
	if after, err := os.ReadFile(journal); err != nil || !bytes.Equal(before, after) {
		t.Fatalf("journal changed during preview or cancellation, error %v", err)
	}
}

func TestBookSearchStaleCompletion(t *testing.T) {
	root := presenterHome(t)
	path := filepath.Join(root, "wood.fb2")
	if err := os.WriteFile(path, []byte("<FictionBook><body><section><p>A fox and a hare.</p></section></body></FictionBook>"), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := tui.NewAppPresenter(tui.StartupOptions{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Resize(80, 24)
	events := make(chan func(), 8)
	submit := func(query string) (*booksearch.SearchPresenter, func()) {
		s := booksearch.New(&p.Reader, nil, "Wood", func(apply func()) { events <- apply })
		s.Enter()
		s.Input(booksearch.EditSearchQuery, rune(query[0]))
		s.Input(booksearch.SubmitSearch, 0)
		return s, nextSearchResult(t, events)
	}
	first, late := submit("f")
	first.Exit()
	second, current := submit("h")
	defer second.Exit()
	current()
	want := second.State()
	if !want.Preview || want.Position.Offset != 12 {
		t.Fatalf("second search = %+v", want)
	}
	late()
	if first.State().Preview || second.State() != want {
		t.Fatalf("stale completion changed search, first %+v, second %+v", first.State(), second.State())
	}
}

func TestBookSearchReflowSharedOffset(t *testing.T) {
	r := &reader.ReaderPresenter{}
	r.SetBook(&book.Book{Contents: []book.Block{
		{Kind: book.Preformatted, Inlines: []book.Inline{{Text: "A           B"}}},
	}}, history.Position{})
	r.Paginate(40, 1, 1, ui.Theme{})
	events := make(chan func(), 1)
	s := booksearch.New(r, nil, "Text", func(apply func()) { events <- apply })
	s.Enter()
	defer s.Exit()
	s.Input(booksearch.EditSearchQuery, 'B')
	s.Input(booksearch.SubmitSearch, 0)
	apply := nextSearchResult(t, events)
	apply()
	check := func(page, row int) {
		t.Helper()
		if got := s.State(); !got.Preview || got.Page != page || got.Position != (history.Position{Offset: 2, Row: row}) {
			t.Fatalf("width %d preview = %+v, want page %d, row %d", r.PageWidth, got, page, row)
		}
	}
	check(1, 0)
	r.Paginate(12, 1, 1, ui.Theme{})
	s.Reflow()
	check(3, 1)
	r.Paginate(40, 1, 1, ui.Theme{})
	s.Reflow()
	check(1, 0)
}

func searchBook(t *testing.T, path string) *tui.AppPresenter {
	t.Helper()
	p, err := tui.NewAppPresenter(tui.StartupOptions{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	p.Resize(80, 24)
	return p
}

func searchFB2(t *testing.T, body string) *tui.AppPresenter {
	t.Helper()
	path := filepath.Join(presenterHome(t), "search.fb2")
	if err := os.WriteFile(path, []byte("<FictionBook><body>"+body+"</body></FictionBook>"), 0600); err != nil {
		t.Fatal(err)
	}
	return searchBook(t, path)
}

func submitSearch(t *testing.T, p *tui.AppPresenter, query string) tui.SearchState {
	t.Helper()
	for _, ch := range query {
		p.Search(tui.EditSearchQuery, ch)
	}
	p.Search(tui.SubmitSearch, 0)
	return tui.WaitForSearch(t, p)
}

func TestBookSearchLiveEditing(t *testing.T) {
	p := searchFB2(t, "<section>"+strings.Repeat("<p>One.</p>", 48)+"<p>First fox and forest.</p></section>")
	original := p.Reading()
	p.Search(tui.ShowSearch, 0)
	p.Search(tui.EditSearchQuery, 'f')
	p.Search(tui.EditSearchQuery, 'o')
	if !p.SearchState().Searching {
		t.Fatal("editing did not start a search")
	}
	live := tui.WaitForSearch(t, p)
	if live.Preview || live.Page <= original.Visible || live.Query != "fo" || live.Caret != 2 ||
		live.Match != (history.Bookmark{Start: 246, End: 248}) || p.Reading() != original {
		t.Fatalf("live search = %+v, reading = %+v", live, p.Reading())
	}
	p.Search(tui.NextMatch, 0)
	if p.SearchState() != live {
		t.Fatal("navigation moved an editable draft")
	}
	p.Search(tui.EditSearchQuery, 'x')
	if got := p.SearchState(); got.Match.End != 0 || !got.Searching || got.Preview {
		t.Fatalf("obsolete highlight retained = %+v", got)
	}
	if got := tui.WaitForSearch(t, p); got.Match.End != 249 || got.Preview {
		t.Fatalf("narrowed query = %+v", got)
	}
	p.Search(tui.DeleteSearchCharacter, 0)
	if got := tui.WaitForSearch(t, p); got != live {
		t.Fatalf("backspace = %+v", got)
	}
	p.Search(tui.DeleteSearchCharacter, 0)
	p.Search(tui.DeleteSearchCharacter, 0)
	if got := p.SearchState(); got.Query != "" || got.Match.End != 0 || got.Searching || got.Preview {
		t.Fatalf("cleared draft = %+v", got)
	}
	p.Search(tui.DismissSearch, 0)
	if p.Reading() != original {
		t.Fatalf("reading after cancellation = %+v", p.Reading())
	}
	p.Search(tui.ShowSearch, 0)
	for _, ch := range "fox" {
		p.Search(tui.EditSearchQuery, ch)
	}
	p.Search(tui.SubmitSearch, 0)
	p.Search(tui.SubmitSearch, 0)
	p.Search(tui.NextMatch, 0)
	p.Search(tui.EditSearchQuery, 'z')
	if got := p.SearchState(); !got.Submitted || !got.Searching || got.Query != "fox" {
		t.Fatalf("pending submission = %+v", got)
	}
	if got := tui.WaitForSearch(t, p); !got.Preview || got.Submitted || got.Match.End != 249 || p.Reading() != original {
		t.Fatalf("first Enter = %+v, reading = %+v", got, p.Reading())
	}
	p.Search(tui.SubmitSearch, 0)
	if p.SearchState().Open || p.Reading().Position.Offset != 246 {
		t.Fatalf("second Enter = %+v, reading = %+v", p.SearchState(), p.Reading())
	}
}

func nextSearchResult(t *testing.T, events <-chan func()) func() {
	t.Helper()
	select {
	case apply := <-events:
		return apply
	case <-time.After(2 * time.Second):
		t.Fatal("scan did not post a result")
		return nil
	}
}

func TestBookSearchSubmittedResults(t *testing.T) {
	for _, order := range []string{"stale first", "current first"} {
		t.Run(order, func(t *testing.T) {
			p := searchFB2(t, "<section><p>First fox.</p></section>")
			events := make(chan func(), 1)
			s := booksearch.New(&p.Reader, nil, "Wood", func(apply func()) { events <- apply })
			s.Enter()
			defer s.Exit()
			confirmations := 0
			s.OnConfirmed = func(booksearch.Result) { confirmations++ }

			// Hold the first completion before typing the next letter so
			// cancellation cannot coalesce the two requests.
			s.Input(booksearch.EditSearchQuery, 'f')
			stale := nextSearchResult(t, events)
			s.Input(booksearch.EditSearchQuery, 'o')
			s.Input(booksearch.SubmitSearch, 0)
			current := nextSearchResult(t, events)
			pending := s.State()
			if !pending.Submitted || !pending.Searching || pending.Preview {
				t.Fatalf("expected pending submission, got %+v", pending)
			}
			if order == "stale first" {
				stale()
				if got := s.State(); got != pending || confirmations != 0 {
					t.Fatalf("canceled draft completed the submission: %+v", got)
				}
			}
			current()
			preview := s.State()
			if !preview.Preview || preview.Searching || preview.Submitted || preview.Query != "fo" ||
				preview.Match != (history.Bookmark{Start: 6, End: 8}) {
				t.Fatalf("submitted result = %+v", preview)
			}
			if order == "current first" {
				stale()
			}
			if got := s.State(); got != preview || confirmations != 1 {
				t.Fatalf("final preview = %+v, confirmations = %d", got, confirmations)
			}
		})
	}
}

func TestBookSearchDraftLifetime(t *testing.T) {
	p := searchFB2(t, "<section>"+strings.Repeat("<p>One.</p>", 48)+"<p>First fox and forest.</p></section>")
	events := make(chan func(), 4)
	s := booksearch.New(&p.Reader, nil, "Wood", func(apply func()) { events <- apply })
	s.Enter()
	defer s.Exit()
	s.Input(booksearch.EditSearchQuery, 'f')
	earlier := nextSearchResult(t, events)
	s.Input(booksearch.EditSearchQuery, 'o')
	current := nextSearchResult(t, events)
	p.Resize(8, 7)
	current()
	live := s.State()
	if live.Preview || live.Match.Start != 246 || live.Page <= 1 || live.Query != "fo" {
		t.Fatalf("latest draft after resize = %+v", live)
	}
	earlier()
	if s.State() != live {
		t.Fatalf("stale callback changed the active result to %+v", s.State())
	}
	s.Input(booksearch.SearchLeft, 0)
	if moved := s.State(); moved.Searching || moved.Match != live.Match || moved.Caret != 1 {
		t.Fatalf("caret movement = %+v", moved)
	}
	s.Input(booksearch.SubmitSearch, 0)
	if preview := s.State(); !preview.Preview || preview.Searching || preview.Match != live.Match {
		t.Fatalf("ready submission = %+v", preview)
	}
	s.Input(booksearch.NewSearch, 0)
	if reset := s.State(); !reset.Open || reset.Preview || reset.Query != "" || reset.Match.End != 0 {
		t.Fatalf("reset = %+v", reset)
	}
	s.Input(booksearch.EditSearchQuery, 'f')
	late := nextSearchResult(t, events)
	s.Input(booksearch.DeleteSearchCharacter, 0)
	late()
	if cleared := s.State(); cleared.Query != "" || cleared.Match.End != 0 || cleared.Searching {
		t.Fatalf("late result after clearing = %+v", cleared)
	}
}

func TestBookSearchLiveDiagnostics(t *testing.T) {
	p := searchFB2(t, "<section><p>A fox.</p></section>")
	original := p.Reading()
	p.Search(tui.ShowSearch, 0)
	for _, query := range []string{"[", "z", " "} {
		p.Search(tui.EditSearchQuery, rune(query[0]))
		if got := tui.WaitForSearch(t, p); got.Preview || got.Page != 0 || got.Message != "" || got.Match.End != 0 {
			t.Errorf("live %q = %+v", query, got)
		}
		p.Search(tui.SubmitSearch, 0)
		if got := p.SearchState(); got.Message == "" || got.Preview || got.Query != query {
			t.Errorf("submitted %q = %+v", query, got)
		}
		p.Search(tui.DeleteSearchCharacter, 0)
	}
	for _, ch := range "fox" {
		p.Search(tui.EditSearchQuery, ch)
	}
	p.Search(tui.SubmitSearch, 0)
	p.Search(tui.DismissSearch, 0)
	p.ApplyPending()
	if p.SearchState().Open || p.Reading() != original {
		t.Fatal("pending submission survived dismissal")
	}
	p.Search(tui.ShowSearch, 0)
	p.Search(tui.EditSearchQuery, 'f')
	p.Search(tui.SubmitSearch, 0)
	p.SetBook(&book.Book{Title: "Replacement"}, history.Position{})
	p.Resize(80, 24)
	p.ApplyPending()
	if p.SearchState().Open || p.Reading().Position.Offset != 0 {
		t.Fatalf("replacement book inherited search = %+v", p.SearchState())
	}
}

func TestBookSearchMatching(t *testing.T) {
	p := searchFB2(t, `<section><title><p>Grove</p></title><p>Ёжик runs.</p><p>Ель grows.</p><p>Longwordbetweenpages fox</p></section>`)
	p.Resize(8, 7)
	for _, tc := range []struct {
		query, text string
	}{
		{"ежик", "Ёжик"},
		{"ЁЛЬ", "Ель"},
		{"[а-е]жик", "Ёжик"},
		{"[ё]ль", "Ель"},
		{`[е\-]жик`, "Ёжик"},
		{"[е-]жик", "Ёжик"},
		{"^|fox", "fox"},
		{`\x{451}ль`, "Ель"},
		{`(?m)^е.ик\s+RUNS\.\nёл[ья]`, "Ёжик runs. Ель"},
		{`(?m)^longwordbetweenpages fox$`, "Longwordbetweenpages fox"},
		{`betweenpages\s+fox`, "betweenpages fox"},
		{`Grove\nежик`, "Grove Ёжик"},
	} {
		p.Search(tui.ShowSearch, 0)
		s := submitSearch(t, p, tc.query)
		if !s.Preview || !strings.Contains(s.Excerpt, tc.text) || s.Message != "" {
			t.Errorf("%q preview = %+v, want %q", tc.query, s, tc.text)
		}
		p.Search(tui.DismissSearch, 0)
	}
	p.Search(tui.ShowSearch, 0)
	for _, query := range []string{"", " ", "[", "^", "z*", "absent", "runs. Ель", "[^ё]жик", "[^е]ль"} {
		s := submitSearch(t, p, query)
		if !s.Open || s.Preview || s.Message == "" || s.Query != query {
			t.Errorf("%q diagnostic = %+v", query, s)
		}
		for range query {
			p.Search(tui.DeleteSearchCharacter, 0)
		}
	}
	p.Search(tui.EditSearchQuery, '[')
	if s := submitSearch(t, p, ""); s.Message == "" {
		t.Fatal("expected invalid expression diagnostic")
	}
	p.Search(tui.DeleteSearchCharacter, 0)
	if s := p.SearchState(); s.Message != "" || !s.Open {
		t.Fatalf("editing after invalid expression = %+v", s)
	}
	if s := submitSearch(t, p, "fox"); !s.Preview || !strings.Contains(s.Excerpt, "fox") {
		t.Fatalf("corrected query = %+v", s)
	}
}

func TestBookSearchSource(t *testing.T) {
	p := searchFB2(t, "<section><p>Initial</p></section>")
	p.SetBook(&book.Book{Title: "Cover", Contents: []book.Block{
		{Kind: book.Preformatted, Inlines: []book.Inline{{Text: "A\tB  C"}}},
		{Kind: book.ListItem, Children: []book.Block{{Kind: book.Paragraph, Inlines: []book.Inline{
			{Text: "X"}, {Kind: book.Image, Text: "Atlas"}, {Kind: book.Superscript}, {Text: "2"}, {Kind: book.ScriptEnd},
		}}}},
		{Kind: book.Separator},
		{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "End"}}},
	}}, history.Position{})
	p.Resize(80, 24)
	p.Search(tui.ShowSearch, 0)
	s := submitSearch(t, p, `^Cover\nA\tB  C\nX2\nEnd$`)
	if !s.Preview || s.Match != (history.Bookmark{Start: 0, End: 19}) || s.Excerpt != "Cover A B C X2 End" {
		t.Fatalf("book-wide source = %+v", s)
	}
	p.Search(tui.DismissSearch, 0)
	p.Search(tui.ShowSearch, 0)
	s = submitSearch(t, p, `\s+End`)
	if !s.Preview || s.Position.Offset <= 0 || !strings.HasSuffix(s.Excerpt, "End") {
		t.Fatalf("leading whitespace = %+v", s)
	}
}

func TestBookSearchResume(t *testing.T) {
	p := searchFB2(t, "<section><p>fox and FOX and Fox</p></section>")
	original := p.Reading()
	p.Search(tui.ShowSearch, 0)
	if first := submitSearch(t, p, "fox"); !first.Preview || first.Match.Start != 0 {
		t.Fatalf("initial search = %+v", first)
	}
	p.Search(tui.NextMatch, 0)
	p.Search(tui.DismissSearch, 0)
	check := func(action tui.SearchAction, offset int) {
		t.Helper()
		p.Search(action, 0)
		s := p.SearchState()
		if !s.Open || !s.Preview || s.Searching || s.Query != "fox" || s.Excerpt != "fox and FOX and Fox" ||
			s.Match.Start != offset || p.Reading() != original {
			t.Fatalf("search = %+v, reading = %+v, want offset %d", s, p.Reading(), offset)
		}
	}
	check(tui.NextMatch, 0)
	check(tui.NextMatch, 8)
	p.Search(tui.DismissSearch, 0)
	check(tui.PreviousMatch, 16)
	check(tui.PreviousMatch, 8)
	check(tui.NextMatch, 16)
	save := p.SavePosition
	p.SavePosition = func(history.Position, float64) error { return errors.New("read only") }
	p.Search(tui.SubmitSearch, 0)
	if got := p.SearchState(); !got.Preview || got.Match.Start != 16 || !strings.Contains(got.Message, "Retry") || p.Reading() != original {
		t.Fatalf("failed jump = %+v, reading = %+v", got, p.Reading())
	}
	p.SavePosition = save
	p.Search(tui.SubmitSearch, 0)
	if p.SearchState().Open || p.Reading().Position.Offset != 16 {
		t.Fatalf("saved jump = %+v, reading = %+v", p.SearchState(), p.Reading())
	}
	original = p.Reading()
	check(tui.NextMatch, 0)
	p.Search(tui.DismissSearch, 0)
	if p.Reading() != original {
		t.Fatalf("dismissed search returned to %+v, want %+v", p.Reading(), original)
	}
}

func TestBookSearchResumeSpread(t *testing.T) {
	body := "<section><p>fox</p>" + strings.Repeat("<p>One.</p>", 8) + "<p>FOX</p>" +
		strings.Repeat("<p>One.</p>", 30) + "<p>Fox</p>" + strings.Repeat("<p>One.</p>", 20) + "</section>"
	p := searchFB2(t, body)
	p.Search(tui.ShowSearch, 0)
	if s := submitSearch(t, p, "fox"); !s.Preview || s.Page != 1 {
		t.Fatalf("first hit = %+v", s)
	}
	p.Search(tui.NextMatch, 0)
	if s := p.SearchState(); s.Page != 2 || s.Excerpt != "FOX" {
		t.Fatalf("right page = %+v", s)
	}
	p.Search(tui.NextMatch, 0)
	if s := p.SearchState(); s.Page != 5 || s.Excerpt != "Fox" {
		t.Fatalf("later page = %+v", s)
	}
	p.Search(tui.DismissSearch, 0)
	check := func(action tui.SearchAction, page int, excerpt string) {
		t.Helper()
		original := p.Reading()
		p.Search(action, 0)
		if got := p.SearchState(); !got.Preview || got.Searching || got.Page != page || got.Excerpt != excerpt {
			t.Fatalf("from %+v got %+v, want page %d with %q", original, got, page, excerpt)
		}
		p.Search(tui.DismissSearch, 0)
		if p.Reading() != original {
			t.Fatalf("dismissed to %+v, want %+v", p.Reading(), original)
		}
	}
	check(tui.NextMatch, 1, "fox")
	check(tui.PreviousMatch, 2, "FOX")
	p.ToggleSpread()
	check(tui.PreviousMatch, 1, "fox")
	p.ToggleSpread()
	if err := p.TurnPage(1); err != nil {
		t.Fatal(err)
	}
	check(tui.NextMatch, 5, "Fox")
	check(tui.PreviousMatch, 2, "FOX")
	for i := 0; i < 2; i++ {
		if err := p.TurnPage(1); err != nil {
			t.Fatal(err)
		}
	}
	check(tui.NextMatch, 1, "fox")
	check(tui.PreviousMatch, 5, "Fox")
	p.Resize(8, 7)
	p.Search(tui.NextMatch, 0)
	if s := p.SearchState(); !s.Preview || s.Match.Start != 0 || s.Page != 1 {
		t.Fatalf("wrapped after resize = %+v", s)
	}
	p.Search(tui.DismissSearch, 0)
}

func TestBookSearchResumeCrossPage(t *testing.T) {
	p := searchFB2(t, "<section><p>foxfox</p></section>")
	p.Resize(8, 7)
	p.Paginate(2, 1, 1, ui.Theme{})
	p.Search(tui.ShowSearch, 0)
	if s := submitSearch(t, p, "fox"); !s.Preview || s.Page != 1 {
		t.Fatalf("first occurrence = %+v", s)
	}
	p.Search(tui.DismissSearch, 0)
	if err := p.TurnPage(1); err != nil {
		t.Fatal(err)
	}
	p.Search(tui.NextMatch, 0)
	if s := p.SearchState(); s.Page != 2 || s.Match.Start != 3 {
		t.Fatalf("start on page two = %+v", s)
	}
	p.Search(tui.DismissSearch, 0)
	p.Search(tui.PreviousMatch, 0)
	if s := p.SearchState(); s.Page != 2 || s.Match.Start != 3 {
		t.Fatalf("backward from page two = %+v", s)
	}
	p.Search(tui.DismissSearch, 0)
	p.Search(tui.ShowSearch, 0)
	if s := submitSearch(t, p, "^fox"); !s.Preview || s.Page != 1 {
		t.Fatalf("single wrapped hit = %+v", s)
	}
	p.Search(tui.DismissSearch, 0)
	for _, action := range []tui.SearchAction{tui.NextMatch, tui.PreviousMatch} {
		p.Search(action, 0)
		if s := p.SearchState(); !s.Preview || s.Page != 1 || s.Match.Start != 0 {
			t.Fatalf("single result = %+v", s)
		}
		p.Search(tui.DismissSearch, 0)
	}
}

func TestBookSearchResumeLifetime(t *testing.T) {
	p := searchFB2(t, "<section><p>fox and hare</p></section>")
	p.Search(tui.NextMatch, 0)
	if p.SearchState().Open {
		t.Fatal("resumed without a confirmed query")
	}
	p.Search(tui.ShowSearch, 0)
	if s := submitSearch(t, p, "fox"); !s.Preview {
		t.Fatal("missing initial preview")
	}
	check := func(query string) {
		t.Helper()
		p.Search(tui.DismissSearch, 0)
		p.ApplyPending()
		p.Search(tui.PreviousMatch, 0)
		if got := p.SearchState(); !got.Preview || got.Query != query || got.Searching {
			t.Fatalf("resumed = %+v, want %q", got, query)
		}
	}
	p.Search(tui.NewSearch, 0)
	for _, ch := range "hare" {
		p.Search(tui.EditSearchQuery, ch)
	}
	if s := tui.WaitForSearch(t, p); s.Preview || s.Match.Start != 8 {
		t.Fatalf("live draft = %+v", s)
	}
	check("fox")
	for _, query := range []string{"[", "missing"} {
		p.Search(tui.NewSearch, 0)
		if got := submitSearch(t, p, query); got.Preview || got.Message == "" {
			t.Fatalf("failed query = %+v", got)
		}
		check("fox")
	}
	p.Search(tui.NewSearch, 0)
	for _, ch := range "hare" {
		p.Search(tui.EditSearchQuery, ch)
	}
	p.Search(tui.SubmitSearch, 0)
	if !p.SearchState().Submitted {
		t.Fatal("expected a pending submission")
	}
	check("fox")
	p.Search(tui.NewSearch, 0)
	if s := submitSearch(t, p, "hare"); !s.Preview {
		t.Fatal("replacement query did not open")
	}
	check("hare")
	p.Search(tui.DismissSearch, 0)
	p.Resize(7, 7)
	p.Search(tui.NextMatch, 0)
	if p.SearchState().Open {
		t.Fatal("opened below minimum")
	}
	p.Resize(80, 24)
	p.SelectionInput(tui.StartSelection, false)
	p.Search(tui.PreviousMatch, 0)
	if p.SearchState().Open || !p.Selection().Active {
		t.Fatal("resume stole selection focus")
	}
	p.SelectionInput(tui.EndSelection, false)
	p.OpenNavigation(80, 24)
	p.Search(tui.NextMatch, 0)
	if p.SearchState().Open {
		t.Fatal("resume stole navigation focus")
	}
	p.NavigationInput(navigationmenu.Dismiss, 80, 24)
	check("hare")
	p.SetBook(&book.Book{Title: "Replacement"}, history.Position{})
	p.Resize(80, 24)
	p.Search(tui.NextMatch, 0)
	if p.SearchState().Open {
		t.Fatal("replacement book inherited a search")
	}
}

func TestBookSearchResumePlayback(t *testing.T) {
	root := presenterHome(t)
	path := filepath.Join(root, "reading.fb2")
	if err := os.WriteFile(path, []byte("<FictionBook><body><section><p>A fox.</p></section></body></FictionBook>"), 0600); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{}, 2)
	play := func(ctx context.Context, _ *piper.Playback, _ string, _ int, _ func() (tts.Sentence, bool),
		ready func(), _ func(tts.Source), _ piper.DownloadUI) error {
		ready()
		started <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	}
	p, err := tui.NewAppPresenter(tui.StartupOptions{Path: path, PlayNarration: play})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Resize(80, 24)
	start := func() {
		t.Helper()
		if err := p.NarrationInput(tui.ToggleNarration); err != nil {
			t.Fatal(err)
		}
		select {
		case <-started:
			p.ApplyPending()
		case <-time.After(2 * time.Second):
			t.Fatal("playback did not start")
		}
		if !p.Narration().Playing {
			t.Fatal("expected playback")
		}
	}
	start()
	p.Search(tui.NextMatch, 0)
	if !p.Narration().Playing || p.SearchState().Open {
		t.Fatal("unavailable resume changed playback")
	}
	p.Search(tui.ShowSearch, 0)
	submitSearch(t, p, "fox")
	p.Search(tui.DismissSearch, 0)
	start()
	p.Search(tui.PreviousMatch, 0)
	if p.Narration().Active || !p.SearchState().Preview {
		t.Fatal("resumed preview did not stop playback")
	}
}

func TestBookSearchResumeBookOpen(t *testing.T) {
	root := filepath.Join(presenterHome(t), "books")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "reading.fb2")
	other := filepath.Join(root, "broken.fb2")
	if err := os.WriteFile(path, []byte("<FictionBook><body><section><p>A fox.</p></section></body></FictionBook>"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("broken book"), 0600); err != nil {
		t.Fatal(err)
	}
	p := searchBook(t, path)
	p.Search(tui.ShowSearch, 0)
	submitSearch(t, p, "fox")
	p.Search(tui.DismissSearch, 0)
	open := func() {
		t.Helper()
		for _, action := range []tui.BookDialogAction{tui.ShowFileSystem, tui.NextBook, tui.SelectBook} {
			if err := p.BookDialog(action); err != nil {
				t.Fatal(err)
			}
		}
	}
	open()
	if got := p.Books(); !got.Open || got.Message == "" {
		t.Fatalf("failed open = %+v", got)
	}
	if err := p.BookDialog(tui.DismissBookDialog); err != nil {
		t.Fatal(err)
	}
	p.Search(tui.NextMatch, 0)
	if !p.SearchState().Preview {
		t.Fatal("failed open discarded the confirmed query")
	}
	p.Search(tui.DismissSearch, 0)
	if err := os.WriteFile(other, []byte("<FictionBook><body><section><p>A hare.</p></section></body></FictionBook>"), 0600); err != nil {
		t.Fatal(err)
	}
	open()
	if p.Books().Open {
		t.Fatalf("replacement failed = %+v", p.Books())
	}
	p.Search(tui.PreviousMatch, 0)
	if p.SearchState().Open {
		t.Fatal("new book inherited a search")
	}
}

func TestBookSearchCounter(t *testing.T) {
	p := searchFB2(t, "<section><p>"+strings.Repeat("x", 4100)+"</p></section>")
	if err := p.SetReadingPage(1, history.Position{Offset: 4098}); err != nil {
		t.Fatal(err)
	}
	p.Search(tui.ShowSearch, 0)
	p.Search(tui.EditSearchQuery, 'x')
	if s := tui.WaitForSearch(t, p); s.Preview || s.Number != 0 || s.Total != 0 {
		t.Fatalf("editing = %+v", s)
	}
	p.Search(tui.SubmitSearch, 0)
	check := func(want int) {
		t.Helper()
		if got := p.SearchState(); !got.Preview || got.Number != want || got.Total != 4100 {
			t.Fatalf("counter = %+v, want %d/4100", got, want)
		}
	}
	check(4099)
	p.Search(tui.NextMatch, 0)
	check(4100)
	p.Search(tui.NextMatch, 0)
	check(1)
	p.Search(tui.PreviousMatch, 0)
	check(4100)
	p.Resize(8, 7)
	check(4100)
	p.Search(tui.NewSearch, 0)
	if s := p.SearchState(); s.Number != 0 || s.Total != 0 || s.Preview {
		t.Fatalf("reset = %+v", s)
	}
	p.Search(tui.EditSearchQuery, 'x')
	p.Search(tui.SubmitSearch, 0)
	if s := p.SearchState(); !s.Submitted || s.Number != 0 || s.Total != 0 {
		t.Fatalf("pending = %+v", s)
	}
	tui.WaitForSearch(t, p)
	check(4099)
	p.Search(tui.DismissSearch, 0)
	if s := p.SearchState(); s.Number != 0 || s.Total != 0 {
		t.Fatalf("dismissed = %+v", s)
	}
}

func TestBookSearchNavigation(t *testing.T) {
	p := searchFB2(t, "<section><p>One fox two fox fox.</p></section>")
	if err := p.SetReadingPage(1, history.Position{Offset: 8}); err != nil {
		t.Fatal(err)
	}
	original := p.Reading()
	p.Search(tui.ShowSearch, 0)
	submitSearch(t, p, `\bfox\b`)
	check := func(start int) {
		t.Helper()
		if got := p.SearchState(); !got.Preview || got.Match != (history.Bookmark{Start: start, End: start + 3}) ||
			got.Chapter != "search.fb2" || p.Reading().Position != original.Position {
			t.Fatalf("preview = %+v, reading = %+v, want start %d", got, p.Reading(), start)
		}
	}
	check(12)
	p.Search(tui.NextMatch, 0)
	check(16)
	p.Search(tui.NextMatch, 0)
	check(4)
	p.Search(tui.PreviousMatch, 0)
	check(16)
	p.Resize(8, 7)
	check(16)
	if p.SearchState().Page <= 1 || p.Reading().Visible != 1 {
		t.Fatalf("single-page preview = %+v", p.SearchState())
	}
	p.Resize(80, 24)
	check(16)
	if p.SearchState().Page != 1 || p.Reading().Visible != 2 {
		t.Fatalf("spread preview = %+v", p.SearchState())
	}
	p.Search(tui.NewSearch, 0)
	if s := p.SearchState(); !s.Open || s.Preview || s.Query != "" {
		t.Fatalf("new query = %+v", s)
	}
	submitSearch(t, p, "fox")
	check(12)
	p.Search(tui.NewSearch, 0)
	s := submitSearch(t, p, "^One")
	p.Search(tui.NextMatch, 0)
	p.Search(tui.PreviousMatch, 0)
	if !s.Preview || s.Match.Start != 0 || p.SearchState() != s {
		t.Fatalf("single wrapped result = %+v", p.SearchState())
	}
	p.Search(tui.DismissSearch, 0)
	if p.Reading() != original {
		t.Fatalf("reading after cancellation = %+v", p.Reading())
	}
}

func waitSearchPreview(t *testing.T, s *booksearch.SearchPresenter, events <-chan func()) {
	t.Helper()
	timeout := time.NewTimer(2 * time.Second)
	defer timeout.Stop()
	for s.State().Searching {
		select {
		case apply := <-events:
			apply()
		case <-timeout.C:
			t.Fatal("submitted scan did not finish")
		}
	}
	if !s.State().Preview {
		t.Fatalf("submitted search did not open a preview: %+v", s.State())
	}
}

func TestBookSearchPreviewStyles(t *testing.T) {
	r := &reader.ReaderPresenter{}
	r.SetBook(&book.Book{Contents: []book.Block{
		{Kind: book.Preformatted, Inlines: []book.Inline{{Text: "A\t"}, {Text: "fox", Strong: true}}},
	}}, history.Position{})
	r.SetBookmarks([]history.Bookmark{{Start: 2, End: 5}})
	theme := ui.Theme{PageText: gocui.ColorWhite, FocusColor: gocui.ColorGreen}
	r.Paginate(14, 1, 2, theme)
	events := make(chan func(), 1)
	s := booksearch.New(r, nil, "Text", func(apply func()) { events <- apply })
	s.Enter()
	defer s.Exit()
	for _, ch := range `A\tfox` {
		s.Input(booksearch.EditSearchQuery, ch)
	}
	s.Input(booksearch.SubmitSearch, 0)
	waitSearchPreview(t, s, events)
	view := reader.ReaderView{}
	if got := view.PageText(r, 1, 14, s.Preview()); got != "   "+ui.AnsiText("A       ", gocui.ColorWhite|gocui.AttrReverse) {
		t.Fatalf("first page = %q", got)
	}
	want := "   " + ui.AnsiText("fox", gocui.ColorGreen|gocui.AttrItalic|gocui.AttrBold|gocui.AttrReverse)
	if got := view.PageText(r, 2, 14, s.Preview()); got != want {
		t.Fatalf("second page = %q, want %q", got, want)
	}
}

func TestBookSearchVisibleMatches(t *testing.T) {
	r := &reader.ReaderPresenter{}
	r.SetBook(&book.Book{Contents: []book.Block{
		{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "xx"}, {Text: "x", Strong: true}, {Text: "x" + strings.Repeat("x", 4096)}}},
	}}, history.Position{})
	r.SetBookmarks([]history.Bookmark{{Start: 2, End: 3}})
	theme := ui.Themes[ui.ThemeIndexForID("gruvbox-dark")]
	theme.ParagraphIndent, theme.ParagraphSpacing = 0, 0
	r.Paginate(2, 1, 2, theme)
	events := make(chan func(), 1)
	s := booksearch.New(r, nil, "Text", func(apply func()) { events <- apply })
	s.Enter()
	defer s.Exit()
	s.Input(booksearch.EditSearchQuery, 'x')
	apply := nextSearchResult(t, events)
	apply()
	view := reader.ReaderView{}
	if got := view.PageText(r, 1, 2, s.Preview()); !strings.Contains(got, ";7m") || !strings.Contains(got, "48;5;") {
		t.Fatalf("adjacent live hits = %q", got)
	}
	if got := view.PageText(r, 2, 2, s.Preview()); !strings.Contains(got, "48;5;") || !strings.Contains(got, ";1;3m") || strings.Contains(got, ";7m") {
		t.Fatalf("secondary hit with bookmark and bold = %q", got)
	}
	s.Input(booksearch.SubmitSearch, 0)
	s.Input(booksearch.NextMatch, 0)
	s.Input(booksearch.NextMatch, 0)
	if got := view.PageText(r, 2, 2, s.Preview()); !strings.Contains(got, ";1;3;7m") || !strings.Contains(got, "48;5;") {
		t.Fatalf("active bookmark and muted neighbor = %q", got)
	}
	r.Paginate(4, 1, 1, theme)
	s.Reflow()
	if got := view.PageText(r, 1, 4, s.Preview()); !strings.Contains(got, ";1;3;7m") || !strings.Contains(got, "48;5;") {
		t.Fatalf("reflowed hits = %q", got)
	}
}

func TestBookSearchCrossPageSecondary(t *testing.T) {
	r := &reader.ReaderPresenter{}
	r.SetBook(&book.Book{Contents: []book.Block{
		{Kind: book.Paragraph, Inlines: []book.Inline{{Text: "foxfox"}}},
	}}, history.Position{Offset: 3})
	theme := ui.Theme{PageText: gocui.ColorWhite, PageBackground: gocui.ColorBlack}
	r.Paginate(2, 1, 2, theme)
	events := make(chan func(), 1)
	s := booksearch.New(r, nil, "Text", func(apply func()) { events <- apply })
	s.Enter()
	defer s.Exit()
	for _, ch := range "fox" {
		s.Input(booksearch.EditSearchQuery, ch)
	}
	s.Input(booksearch.SubmitSearch, 0)
	waitSearchPreview(t, s, events)
	if s.State().Page != 2 || s.State().Match.Start != 3 {
		t.Fatalf("second match = %+v", s.State())
	}
	view := reader.ReaderView{}
	if got := view.PageText(r, 2, 2, s.Preview()); !strings.Contains(got, "48;5;") || !strings.Contains(got, ";7mf") {
		t.Fatalf("secondary crossing into active page = %q", got)
	}
	if got := view.PageText(r, 3, 2, s.Preview()); got != ui.AnsiText("ox", gocui.ColorWhite|gocui.AttrReverse) {
		t.Fatalf("active continuation = %q", got)
	}
}

func TestBookSearchConfirmAndRetry(t *testing.T) {
	p := searchFB2(t, "<section>"+strings.Repeat("<p>One.</p>", 48)+"<p>At dusk the fox.</p></section>")
	original := p.Reading()
	p.Search(tui.ShowSearch, 0)
	s := submitSearch(t, p, "fox")
	if !s.Preview || s.Page <= original.Visible || s.Position != (history.Position{Offset: 252}) {
		t.Fatalf("preview = %+v", s)
	}
	save := p.SavePosition
	attempts := 0
	p.SavePosition = func(pos history.Position, _ float64) error {
		attempts++
		if pos != s.Position {
			t.Errorf("save attempted %+v", pos)
		}
		return errors.New("read only")
	}
	p.Search(tui.SubmitSearch, 0)
	failed := p.SearchState()
	if attempts != 1 || failed.Match != s.Match || failed.Page != s.Page || !failed.Preview ||
		!strings.Contains(failed.Message, "Enter") || p.Reading() != original {
		t.Fatalf("failed save = %+v, reading = %+v, attempts = %d", failed, p.Reading(), attempts)
	}
	p.Search(tui.DismissSearch, 0)
	if p.SearchState().Open || p.Reading() != original {
		t.Fatal("cancellation after failure did not restore reader")
	}
	p.Search(tui.ShowSearch, 0)
	submitSearch(t, p, "fox")
	p.Search(tui.SubmitSearch, 0)
	if attempts != 2 || !p.SearchState().Preview {
		t.Fatal("expected second failed save")
	}
	p.SavePosition = save
	p.Search(tui.SubmitSearch, 0)
	if p.SearchState().Open || p.Reading().Position != s.Position || p.Reading().CurrentPage != s.Page {
		t.Fatalf("retry = %+v, reading = %+v", p.SearchState(), p.Reading())
	}
	p.Close()
	reopened, err := tui.NewAppPresenter(tui.StartupOptions{Resume: true})
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	reopened.Resize(80, 24)
	if reopened.Reading().Position != s.Position || reopened.Reading().CurrentPage != s.Page {
		t.Fatalf("reopened at %+v", reopened.Reading())
	}
}

func TestBookSearchReaderGuards(t *testing.T) {
	p := searchFB2(t, "<section>"+strings.Repeat("<p>One.</p>", 48)+"<p>Fox.</p></section>")
	original := p.Reading()
	p.Search(tui.ShowSearch, 0)
	preview := submitSearch(t, p, "fox")
	if !preview.Preview {
		t.Fatal("missing preview")
	}
	if err := p.TurnPage(1); err != nil {
		t.Fatal(err)
	}
	p.ToggleSpread()
	p.OpenNavigation(80, 24)
	p.SelectionInput(tui.StartSelection, false)
	p.OpenBookmarks()
	p.ThemePicker(tui.ShowThemes)
	p.HelpInput(tui.ToggleHelp)
	if err := p.BookDialog(tui.ShowRecentBooks); err != nil {
		t.Fatal(err)
	}
	if err := p.Chapter(tui.ShowChapters, 0); err != nil {
		t.Fatal(err)
	}
	if p.SearchState() != preview || p.Reading() != original || p.Help() != "" ||
		p.Selection().Active || p.Books().Open || p.Themes().Open || p.Chapters().Open {
		t.Fatalf("reader changed during search, search %+v, reading %+v", p.SearchState(), p.Reading())
	}
	p.Resize(7, 7)
	if p.SearchState().Open || p.Reading().Position != original.Position {
		t.Fatal("undersized search did not close")
	}
	p.Search(tui.ShowSearch, 0)
	if p.SearchState().Open {
		t.Fatal("search opened below minimum")
	}
	p.Resize(80, 24)
	p.SelectionInput(tui.StartSelection, false)
	p.Search(tui.ShowSearch, 0)
	if p.SearchState().Open || !p.Selection().Active {
		t.Fatal("search stole selection focus")
	}
}

func TestBookSearchFormats(t *testing.T) {
	dir := presenterHome(t)
	path := filepath.Join(dir, "source.fb2")
	body := `<FictionBook><description><title-info><author><nickname>Ada</nickname></author><book-title>Book</book-title></title-info></description>
	<body><title><p>Book</p></title><section><title><p>First</p></title><p>fox flew</p></section><section><title><p>Second</p></title><p>fox ran</p></section></body></FictionBook>`
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	source, err := bookfile.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{path}
	for _, format := range []bookexport.Exporter{bookexport.EPUB{}, bookexport.MOBI{}} {
		outPath := filepath.Join(dir, "output"+format.Format().Suffix)
		out, err := os.Create(outPath)
		if err != nil {
			t.Fatal(err)
		}
		doc := bookexport.Document{Book: source, Filename: filepath.Base(outPath), Metadata: book.Metadata{Title: source.Title, Authors: source.Authors}}
		err = format.Write(context.Background(), out, doc)
		if closeErr := out.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, outPath)
	}
	for _, path := range paths {
		t.Run(filepath.Ext(path), func(t *testing.T) {
			p := searchBook(t, path)
			p.Search(tui.ShowSearch, 0)
			if s := submitSearch(t, p, "missing"); !s.Open || s.Preview || s.Message == "" {
				t.Fatalf("missing query = %+v", s)
			}
			p.Search(tui.DismissSearch, 0)
			p.Search(tui.ShowSearch, 0)
			s := submitSearch(t, p, "fox")
			if !s.Preview || s.Chapter != "First" || s.Excerpt != "fox flew" {
				t.Fatalf("first occurrence = %+v", s)
			}
			p.Search(tui.NextMatch, 0)
			if s := p.SearchState(); s.Chapter != "Second" || s.Excerpt != "fox ran" {
				t.Fatalf("second occurrence = %+v", s)
			}
			p.Search(tui.NewSearch, 0)
			span := submitSearch(t, p, `flew\nSecond\nfox`)
			if !span.Preview || span.Chapter != "First" || span.Excerpt != "fox flew Second fox ran" {
				t.Fatalf("across chapter boundary = %+v", span)
			}
			p.Search(tui.NextMatch, 0)
			if p.SearchState() != span {
				t.Fatal("cross-chapter match split into multiple results")
			}
			p.Resize(8, 7)
			reflowed := p.SearchState()
			if reflowed.Page <= 1 || reflowed.Match != span.Match || reflowed.Chapter != "First" {
				t.Fatalf("after reflow = %+v", reflowed)
			}
			p.Search(tui.SubmitSearch, 0)
			if p.SearchState().Open || p.Reading().Position != reflowed.Position || p.Reading().CurrentPage != reflowed.Page {
				t.Fatalf("after jump = %+v", p.Reading())
			}
		})
	}
}

func TestBookSearchExcerptAndBlocks(t *testing.T) {
	p := searchFB2(t, "<section><p>red fox ran</p><p>"+strings.Repeat("x ", 130)+"</p></section>")
	p.Search(tui.ShowSearch, 0)
	if s := submitSearch(t, p, `\s+fox\s+`); s.Excerpt != "red fox ran" || s.Position.Offset != 4 {
		t.Fatalf("whitespace around match = %+v", s)
	}
	p.Search(tui.NewSearch, 0)
	s := submitSearch(t, p, `\bx\b`)
	if !s.Preview || s.Match.Start != 12 {
		t.Fatalf("first x = %+v", s)
	}
	p.Search(tui.PreviousMatch, 0)
	if got := p.SearchState().Match.Start; got != 270 {
		t.Fatalf("last x = %d", got)
	}
	p.Search(tui.PreviousMatch, 0)
	p.Search(tui.PreviousMatch, 0)
	if got := p.SearchState().Match.Start; got != 266 {
		t.Fatalf("before block boundary = %d", got)
	}
	p.Search(tui.NextMatch, 0)
	if got := p.SearchState().Match.Start; got != 268 {
		t.Fatalf("after block boundary = %d", got)
	}
}

func TestBookSearchPreformattedOrigin(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		second     int
	}{
		{"spaces", "A         fox FOX", 19},
		{"tab", "A\tfox FOX", 11},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(presenterHome(t), "pre.epub")
			out, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			doc := bookexport.Document{
				Metadata: book.Metadata{Title: "Book"},
				Book: &book.Book{Contents: []book.Block{
					{Kind: book.Preformatted, Inlines: []book.Inline{{Text: tc.text}}},
				}},
			}
			err = (bookexport.EPUB{}).Write(context.Background(), out, doc)
			if closeErr := out.Close(); closeErr != nil {
				t.Fatal(closeErr)
			}
			if err != nil {
				t.Fatal(err)
			}
			p := searchBook(t, path)
			p.Search(tui.ShowSearch, 0)
			if first := submitSearch(t, p, "fox"); !first.Preview || first.Position.Offset != 7 {
				t.Fatalf("first occurrence = %+v", first)
			}
			p.Search(tui.NextMatch, 0)
			want := history.Position{Offset: 11}
			if second := p.SearchState(); second.Match.Start != tc.second || second.Position != want {
				t.Fatalf("second occurrence = %+v", second)
			}
			p.Search(tui.SubmitSearch, 0)
			check := func(app *tui.AppPresenter) {
				t.Helper()
				if got := app.Reading().Position; got != want {
					t.Fatalf("reading position = %+v, want %+v", got, want)
				}
				app.Search(tui.ShowSearch, 0)
				if repeated := submitSearch(t, app, "fox"); repeated.Match.Start != tc.second || repeated.Position != want {
					t.Errorf("repeated search = %+v", repeated)
				}
				app.Search(tui.DismissSearch, 0)
			}
			check(p)
			p.Resize(8, 7)
			check(p)
			p.Close()
			restored, err := tui.NewAppPresenter(tui.StartupOptions{Resume: true})
			if err != nil {
				t.Fatal(err)
			}
			defer restored.Close()
			restored.Resize(80, 24)
			check(restored)
			source := reader.BuildSearchSource(restored.SourceLines)
			if got := restored.SourceOffset(source, history.Position{Offset: 11, Row: math.MaxInt}); got != tc.second {
				t.Errorf("oversized row maps to %d, want %d", got, tc.second)
			}
		})
	}
}

func TestBookSearchNegatedPOSIX(t *testing.T) {
	p := searchFB2(t, "<section><p>1жик Ёжик Ежик 2жик</p></section>")
	p.Search(tui.ShowSearch, 0)
	s := submitSearch(t, p, "[[:^digit:]е]жик")
	if !s.Preview || s.Match != (history.Bookmark{Start: 8, End: 16}) {
		t.Fatalf("first non-digit = %+v", s)
	}
	p.Search(tui.NextMatch, 0)
	if got := p.SearchState().Match; got != (history.Bookmark{Start: 17, End: 25}) {
		t.Fatalf("second non-digit range = %+v", got)
	}
	p.Search(tui.NextMatch, 0)
	if p.SearchState() != s {
		t.Fatal("a digit matched the negated POSIX class")
	}
	p.Search(tui.NewSearch, 0)
	s = submitSearch(t, p, "[^[:^digit:]ё]жик")
	if !s.Preview || s.Match != (history.Bookmark{Start: 0, End: 7}) {
		t.Fatalf("complement of class = %+v", s)
	}
	p.Search(tui.NextMatch, 0)
	if got := p.SearchState().Match; got != (history.Bookmark{Start: 26, End: 33}) {
		t.Fatalf("second digit range = %+v", got)
	}
}

func TestBookSearchHyphenRanges(t *testing.T) {
	const text = "fox !ox -ox +ox ёox еox ]ox"
	p := searchFB2(t, "<section><p>"+text+"</p></section>")
	for _, tc := range []struct {
		pattern string
		want    []string
	}{
		{"[е!--]ox", []string{"!ox", "-ox", "+ox", "ёox", "еox"}},
		{"[^е!--]ox", []string{"fox", "]ox"}},
		{"[е-]ox", []string{"-ox", "ёox", "еox"}},
		{`[е\-]ox`, []string{"-ox", "ёox", "еox"}},
		{"[-е]ox", []string{"-ox", "ёox", "еox"}},
		{"[]е]ox", []string{"ёox", "еox", "]ox"}},
	} {
		t.Run(tc.pattern, func(t *testing.T) {
			p.Search(tui.ShowSearch, 0)
			defer p.Search(tui.DismissSearch, 0)
			first := submitSearch(t, p, tc.pattern)
			if !first.Preview {
				t.Fatalf("no preview for %q", tc.pattern)
			}
			for _, want := range tc.want {
				got := p.SearchState().Match
				if text[got.Start:got.End] != want {
					t.Fatalf("matched %q, want %q", text[got.Start:got.End], want)
				}
				p.Search(tui.NextMatch, 0)
			}
			if p.SearchState().Match != first.Match {
				t.Fatalf("unexpected additional match %+v", p.SearchState().Match)
			}
		})
	}
}
