package tui

import (
	"context"
	"strings"
	"testing"

	"ader/internal/piper"
	"ader/internal/tts"

	"github.com/jroimartin/gocui"
)

func TestNarrationDownloadModalBlocksReaderUntilCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	answer := make(chan bool, 1)
	r := AppPresenter{narration: narration{Job: &narrationJob{Cancel: cancel, Download: &narrationDownload{Confirmation: answer}}}}
	calls := 0
	handler := terminalForTest(&r).withoutNarrationModal(func(*gocui.Gui, *gocui.View) error { calls++; return nil })
	_ = handler(nil, nil)
	r.narration.AnswerDownload(true)
	if !<-answer || !r.narration.Modal() {
		t.Fatal("approval must keep the progress dialog modal")
	}
	_ = handler(nil, nil)
	if calls != 0 {
		t.Fatal("reader action ran during the download dialog")
	}
	r.narration.Stop()
	_ = handler(nil, nil)
	if ctx.Err() != context.Canceled || calls != 1 {
		t.Fatal("cancel must stop the job and restore reader shortcuts")
	}
}

func TestNarrationSynthesisIsModalUntilPlayback(t *testing.T) {
	job := &narrationJob{}
	r := AppPresenter{narration: narration{Job: job}}
	if !r.narration.Modal() || !strings.Contains(job.SynthesisMessage(), "Synthesizing speech") {
		t.Fatal("synthesis must show a modal status")
	}
	first := job.SynthesisMessage()
	job.SpinnerFrame++
	if job.SynthesisMessage() == first {
		t.Fatal("spinner did not advance")
	}
	r.narration.AnswerDownload(true)
	job.Playing = true
	if r.narration.Modal() {
		t.Fatal("playback must release the modal")
	}
}

func TestNarrationPreviewKeepsReaderShortcutsAvailable(t *testing.T) {
	for _, style := range []gocui.Attribute{gocui.AttrReverse, gocui.AttrUnderline} {
		n := narration{Job: &narrationJob{PreviewStyle: style}}
		if n.Modal() {
			t.Fatalf("preview with style %d blocked reader shortcuts", style)
		}
	}
}

func TestNarrationSpaceTogglesPlaybackAndFooter(t *testing.T) {
	playback := piper.NewPlayback()
	r := AppPresenter{narration: narration{Job: &narrationJob{Playing: true, Playback: playback}}}
	for _, state := range []struct {
		paused bool
		label  string
	}{{true, "Space Resume"}, {false, "Space Pause"}} {
		if err := terminalForTest(&r).toggleNarrationPause(nil, nil); err != nil {
			t.Fatal(err)
		}
		if playback.Paused() != state.paused {
			t.Fatalf("paused = %t, want %t", playback.Paused(), state.paused)
		}
		for _, width := range []int{40, 80} {
			footer := terminalForTest(&r).bookStatusLine(width)
			for _, label := range []string{"s Stop", state.label, "Tab/Shift+Tab"} {
				if !strings.Contains(footer, label) {
					t.Errorf("footer %q omits %q at width %d", footer, label, width)
				}
			}
		}
	}
	r.chapterModal = &chapterDialog{Searching: true, Query: "two"}
	_ = terminalForTest(&r).toggleNarrationPause(nil, nil)
	if playback.Paused() {
		t.Fatal("chapter modal space paused narration")
	}
	if got := r.chapterModal.Query; got != "two " {
		t.Fatalf("chapter search query = %q, want a trailing space", got)
	}
}

func TestNarrationPreviewSoftensHighlightWithoutChangingTextStyles(t *testing.T) {
	const text = "Two words. Next."
	const displayed = "  Two  words. Next."
	const end = len("Two words.")
	row := Wrap([]SourceLine{{Text: text, Styles: []TextStyle{{Start: 0, End: end, Attributes: gocui.AttrItalic}}}}, 40, 0, 0, Theme{})[0]
	got := StyledLine(displayed, row, gocui.ColorDefault, gocui.ColorWhite,
		row.SpeechStyles(tts.Span{End: end}, gocui.AttrUnderline))
	styled := gocui.ColorWhite | gocui.AttrItalic | gocui.AttrUnderline
	want := "  " + AnsiText("Two ", styled) + AnsiText(" ", gocui.ColorWhite|gocui.AttrUnderline) +
		AnsiText("words.", styled) + " Next."
	if got != want || !strings.Contains(got, ";4m") {
		t.Fatalf("softened highlight = %q, want %q", got, want)
	}
}

func TestNarrationHighlightsOnlySpokenText(t *testing.T) {
	const entire = "Ранее. Слышно. Дальше."
	const spoken = "Слышно."
	passage := []SourceLine{{Text: entire, Styles: []TextStyle{{Start: len("Ранее. "), End: len("Ранее. Слышно."), Attributes: gocui.AttrItalic}}}}
	rows := Wrap(passage, 40, 0, 2, Theme{})
	span := tts.Span{Start: len("Ранее. "), End: len("Ранее. Слышно.")}
	row := rows[0]
	display := row.Aligned(42, AlignCenter)
	got := StyledLine(display, row, gocui.ColorDefault, gocui.ColorWhite, row.SpeechStyles(span, gocui.AttrReverse))
	want := strings.Replace(display, spoken, AnsiText(spoken, gocui.ColorWhite|gocui.AttrItalic|gocui.AttrReverse), 1)
	if got != want {
		t.Fatalf("rendered highlights = %q, want %q", got, want)
	}
}
