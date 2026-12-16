package tui

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"ader/internal/book"
	"ader/internal/piper"
	"ader/internal/tts"
	"github.com/jroimartin/gocui"
)

func TestNarrationDownloadDialogCentersStatusAndDrawsBar(t *testing.T) {
	confirmation := narrationDownload{message: "Download 10.0 MiB for TTS?"}
	if got := confirmation.content(52, 3); !reflect.DeepEqual(got, []string{"", "Download 10.0 MiB for TTS?"}) {
		t.Fatalf("confirmation content = %q", got)
	}
	download := narrationDownload{progress: piper.DownloadProgress{Received: 5 << 20, Total: 10 << 20}}
	want := []string{"", "Downloading Piper (5.0/10.0 MiB)", " " + strings.Repeat("▓", 23) + strings.Repeat("░", 23) + " 50% "}
	if got := download.content(52, 4); !reflect.DeepEqual(got, want) {
		t.Fatalf("progress content = %q, want %q", got, want)
	}
	if got := download.content(28, 5)[2]; got != " "+strings.Repeat("▓", 11)+strings.Repeat("░", 11)+" 50% " {
		t.Fatalf("narrow progress bar = %q", got)
	}
	if got := download.content(9, 1); !reflect.DeepEqual(got, []string{" ▓░░ 50% "}) {
		t.Fatalf("compact progress content = %q", got)
	}
	download.progress.BytesPerSecond = 1 << 20
	if got := download.content(74, 4)[1]; got != "Downloading Piper (5.0/10.0 MiB) · 1.0 MiB/s · ETA 5s" {
		t.Fatalf("progress status with time estimate = %q", got)
	}
	if got := download.content(28, 4)[1]; got != "1.0 MiB/s · ETA 5s" {
		t.Fatalf("narrow progress status with time estimate = %q", got)
	}
}

func TestNarrationDownloadModalBlocksReaderUntilCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	answer := make(chan bool, 1)
	r := reader{narration: narration{job: &narrationJob{cancel: cancel, download: &narrationDownload{confirmation: answer}}}}
	calls := 0
	handler := r.withoutNarrationModal(func(*gocui.Gui, *gocui.View) error { calls++; return nil })
	_ = handler(nil, nil)
	r.answerNarrationDownload(true)
	if !<-answer || !r.narration.modal() {
		t.Fatal("approval must keep the progress dialog modal")
	}
	_ = handler(nil, nil)
	if calls != 0 {
		t.Fatal("reader action ran during the download dialog")
	}
	r.narration.stop()
	_ = handler(nil, nil)
	if ctx.Err() != context.Canceled || calls != 1 {
		t.Fatal("cancel must stop the job and restore reader shortcuts")
	}
}

func TestNarrationSynthesisIsModalUntilPlayback(t *testing.T) {
	job := &narrationJob{}
	r := reader{narration: narration{job: job}}
	if !r.narration.modal() || !strings.Contains(job.synthesisMessage(), "Synthesizing speech") {
		t.Fatal("synthesis must show a modal status")
	}
	first := job.synthesisMessage()
	job.spinnerFrame++
	if job.synthesisMessage() == first {
		t.Fatal("spinner did not advance")
	}
	r.answerNarrationDownload(true)
	job.playing = true
	if r.narration.modal() {
		t.Fatal("playback must release the modal")
	}
}

func TestNarrationPreviewKeepsReaderShortcutsAvailable(t *testing.T) {
	for _, style := range []gocui.Attribute{gocui.AttrReverse, gocui.AttrUnderline} {
		n := narration{job: &narrationJob{previewStyle: style}}
		if n.modal() {
			t.Fatalf("preview with style %d blocked reader shortcuts", style)
		}
	}
}

func TestNarrationSpaceTogglesPlaybackAndFooter(t *testing.T) {
	playback := piper.NewPlayback()
	r := reader{narration: narration{job: &narrationJob{playing: true, playback: playback}}}
	for _, state := range []struct {
		paused bool
		label  string
	}{{true, "Space Resume"}, {false, "Space Pause"}} {
		if err := r.toggleNarrationPause(nil, nil); err != nil {
			t.Fatal(err)
		}
		if playback.Paused() != state.paused {
			t.Fatalf("paused = %t, want %t", playback.Paused(), state.paused)
		}
		for _, width := range []int{40, 80} {
			footer := r.bookStatusLine(width)
			for _, label := range []string{"s Stop", state.label, "Tab/Shift+Tab"} {
				if !strings.Contains(footer, label) {
					t.Errorf("footer %q omits %q at width %d", footer, label, width)
				}
			}
		}
	}
	r.opener.active = true
	r.opener.tab = chaptersTab
	r.opener.chapters.searching = true
	r.opener.chapters.query = "two"
	_ = r.toggleNarrationPause(nil, nil)
	if playback.Paused() {
		t.Fatal("book dialog space paused narration")
	}
	if got := r.opener.chapters.query; got != "two " {
		t.Fatalf("chapter search query = %q, want a trailing space", got)
	}
}

func TestNarrationKeepsSentencesAcrossWrappedPages(t *testing.T) {
	rows := []sourceLine{{text: "Глава", chapter: true}, {text: "Первое второе третье. Дальше."}}
	next := narrationSentences(rows, len("Глава\nПервое "), tts.Options{Language: "ru"})
	first, ok := next()
	if !ok || first.Text != "второе третье." || first.Source.Start != len("Глава\nПервое ") {
		t.Fatalf("first sentence = %+v, available %t", first, ok)
	}
	second, ok := next()
	if !ok || second.Text != "Дальше." || second.Source.Start != len("Глава\nПервое второе третье. ") {
		t.Fatalf("second sentence = %+v, available %t", second, ok)
	}
	if _, ok := next(); ok {
		t.Fatal("expected end of narration")
	}
}

func TestNarrationPhraseNavigationUsesSpokenFragments(t *testing.T) {
	const quote = "«Ты придёшь?» — спросил он. Дальше."
	const previous = "Ранее."
	rows := []sourceLine{{text: previous}, {text: quote}, {text: "Финал."}}
	options := tts.Options{Language: "ru"}
	first := len(previous) + 1
	attribution := first + len("«Ты придёшь?» — ")
	if got, ok := narrationPhrase(rows, attribution, -1, options); !ok || got != (tts.Span{Start: first, End: first + len("«Ты придёшь?»")}) {
		t.Fatalf("preview of the quoted phrase = %+v, available %t", got, ok)
	}
	cases := []struct {
		from, step, want int
		ok               bool
	}{
		{first, 1, attribution, true},
		{attribution, -1, first, true},
		{first, -1, 0, true},
		{0, -1, 0, false},
		{first + len(quote) + 1, 1, 0, false},
	}
	for _, tc := range cases {
		if got, ok := narrationPhrase(rows, tc.from, tc.step, options); got.Start != tc.want || ok != tc.ok {
			t.Errorf("phrase from %d with step %d = %d, %t; want %d, %t", tc.from, tc.step, got, ok, tc.want, tc.ok)
		}
	}
}

func TestNarrationPreviewSoftensHighlightWithoutChangingTextStyles(t *testing.T) {
	const text = "Two words. Next."
	const displayed = "  Two  words. Next."
	const end = len("Two words.")
	row := wrap([]sourceLine{{text: text, styles: []textStyle{{0, end, gocui.AttrItalic}}}}, 40, 0, 0, Theme{})[0]
	got := styledLine(displayed, row, gocui.ColorDefault, gocui.ColorWhite,
		row.speechStyles(tts.Span{End: end}, gocui.AttrUnderline))
	styled := gocui.ColorWhite | gocui.AttrItalic | gocui.AttrUnderline
	want := "  " + ansiText("Two ", styled) + ansiText(" ", gocui.ColorWhite|gocui.AttrUnderline) +
		ansiText("words.", styled) + " Next."
	if got != want || !strings.Contains(got, ";4m") {
		t.Fatalf("softened highlight = %q, want %q", got, want)
	}
}

func TestNarrationHighlightsOnlySpokenText(t *testing.T) {
	const entire = "Ранее. Слышно. Дальше."
	const spoken = "Слышно."
	passage := []sourceLine{{text: entire, styles: []textStyle{{len("Ранее. "), len("Ранее. Слышно."), gocui.AttrItalic}}}}
	rows := wrap(passage, 40, 0, 2, Theme{})
	span := tts.Span{Start: len("Ранее. "), End: len("Ранее. Слышно.")}
	row := rows[0]
	display := row.aligned(42, AlignCenter)
	got := styledLine(display, row, gocui.ColorDefault, gocui.ColorWhite, row.speechStyles(span, gocui.AttrReverse))
	want := strings.Replace(display, spoken, ansiText(spoken, gocui.ColorWhite|gocui.AttrItalic|gocui.AttrReverse), 1)
	if got != want {
		t.Fatalf("rendered highlights = %q, want %q", got, want)
	}
}

func TestNarrationHighlightProjectsWrappedTextAndChapterMarks(t *testing.T) {
	span := tts.Span{Start: len("First. "), End: len("First. Spoken now.")}
	wrapped := wrap([]sourceLine{{text: "First. Spoken now. Next."}}, 9, 0, 0, Theme{})
	var got strings.Builder
	for _, row := range wrapped {
		for _, style := range row.speechStyles(span, gocui.AttrReverse) {
			got.WriteString(row.text[style.start:style.end])
		}
	}
	if got.String() != "Spokennow." {
		t.Fatalf("highlight across a line break = %q", got.String())
	}

	source := []sourceLine{{text: "Ранее. Слышно. Потом.", chapter: true}}
	lines, _ := wrapChapter(source, 64, 0, ChapterStyle{Uppercase: true, Prefix: "• ", Suffix: " •"})
	span = tts.Span{Start: len("Ранее. "), End: len("Ранее. Слышно.")}
	got.Reset()
	for _, style := range lines[0].speechStyles(span, gocui.AttrReverse) {
		got.WriteString(lines[0].text[style.start:style.end])
	}
	if got.String() != "СЛЫШНО." {
		t.Fatalf("highlight in decorated chapter heading = %q", got.String())
	}
}

func TestNarrationHighlightSkipsScriptDelimiters(t *testing.T) {
	var source sourceText
	for _, run := range []book.Inline{{Text: "H"}, {Kind: book.Subscript}, {Text: "2"}, {Kind: book.ScriptEnd}, {Text: "O. Next."}} {
		source.write(run)
	}
	rows := wrap([]sourceLine{{text: source.text.String(), insertions: source.logicalInsertions()}}, 40, 0, 0, Theme{})
	var got strings.Builder
	for _, style := range rows[0].speechStyles(tts.Span{Start: 1, End: len("H2O.")}, gocui.AttrReverse) {
		got.WriteString(rows[0].text[style.start:style.end])
	}
	if got.String() != "2O." {
		t.Fatalf("highlight with inserted script delimiters = %q", got.String())
	}
}

func TestNarrationHighlightFillsExtraSpacesWithinPhrase(t *testing.T) {
	const spoken = "Two words."
	const displayed = "  Two  words.  Next."
	for _, test := range []struct {
		name string
		row  sourceLine
	}{
		{"preserved spaces", sourceLine{text: "Two  words. Next.", insertions: []textInsertion{{start: 4, end: 5, total: 1}}}},
		{"justified spaces", sourceLine{text: "Two words. Next."}},
	} {
		t.Run(test.name, func(t *testing.T) {
			row := wrap([]sourceLine{test.row}, 40, 0, 0, Theme{})[0]
			got := styledLine(displayed, row, gocui.ColorDefault, gocui.ColorWhite, row.speechStyles(tts.Span{End: len(spoken)}, gocui.AttrReverse))
			want := "  " + ansiText("Two  words.", gocui.ColorWhite|gocui.AttrReverse) + "  Next."
			if got != want {
				t.Fatalf("rendered highlights = %q, want %q", got, want)
			}
		})
	}
}
