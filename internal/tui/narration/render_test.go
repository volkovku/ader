package narration

import (
	"reflect"
	"strings"
	"testing"

	"ader/internal/piper"
	"ader/internal/tts"
	"ader/internal/tui/reader"
)

func TestNarrationDownloadDialogCentersStatusAndDrawsBar(t *testing.T) {
	confirmation := Download{Message: "Download 10.0 MiB for TTS?"}
	if got := confirmation.Content(52, 3); !reflect.DeepEqual(got, []string{"", "Download 10.0 MiB for TTS?"}) {
		t.Fatalf("confirmation content = %q", got)
	}
	download := Download{Progress: piper.DownloadProgress{Received: 5 << 20, Total: 10 << 20}}
	want := []string{"", "Downloading Piper (5.0/10.0 MiB)", " " + strings.Repeat("▓", 23) + strings.Repeat("░", 23) + " 50% "}
	if got := download.Content(52, 4); !reflect.DeepEqual(got, want) {
		t.Fatalf("progress content = %q, want %q", got, want)
	}
	if got := download.Content(28, 5)[2]; got != " "+strings.Repeat("▓", 11)+strings.Repeat("░", 11)+" 50% " {
		t.Fatalf("narrow progress bar = %q", got)
	}
	if got := download.Content(9, 1); !reflect.DeepEqual(got, []string{" ▓░░ 50% "}) {
		t.Fatalf("compact progress content = %q", got)
	}
	download.Progress.BytesPerSecond = 1 << 20
	if got := download.Content(74, 4)[1]; got != "Downloading Piper (5.0/10.0 MiB) · 1.0 MiB/s · ETA 5s" {
		t.Fatalf("progress status with time estimate = %q", got)
	}
	if got := download.Content(28, 4)[1]; got != "1.0 MiB/s · ETA 5s" {
		t.Fatalf("narrow progress status with time estimate = %q", got)
	}
}

func TestNarrationKeepsSentencesAcrossWrappedPages(t *testing.T) {
	rows := []reader.SourceLine{{Text: "Глава", Chapter: true}, {Text: "Первое второе третье. Дальше."}}
	next := NarrationSentences(rows, len("Глава\nПервое "), tts.Options{Language: "ru"})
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
	rows := []reader.SourceLine{{Text: previous}, {Text: quote}, {Text: "Финал."}}
	options := tts.Options{Language: "ru"}
	first := len(previous) + 1
	attribution := first + len("«Ты придёшь?» — ")
	if got, ok := NarrationPhrase(rows, attribution, -1, options); !ok || got != (tts.Span{Start: first, End: first + len("«Ты придёшь?»")}) {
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
		if got, ok := NarrationPhrase(rows, tc.from, tc.step, options); got.Start != tc.want || ok != tc.ok {
			t.Errorf("phrase from %d with step %d = %d, %t; want %d, %t", tc.from, tc.step, got, ok, tc.want, tc.ok)
		}
	}
}
