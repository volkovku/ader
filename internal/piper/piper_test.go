package piper

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"ader/internal/book"
	"ader/internal/tts"
)

func TestTrackUtterancesClearsHighlightDuringSilence(t *testing.T) {
	first := tts.Source{Span: tts.Span{Start: 5, End: 9}}
	second := tts.Source{Span: tts.Span{Start: 11, End: 16}}
	var got []tts.Source
	position := trackUtterances(
		[]utteranceTiming{{Index: 0, End: 100000}, {Index: 1, Start: 200000, End: 400000}},
		[]tts.Source{first, second},
		func(source tts.Source) { got = append(got, source) },
	)
	for _, ms := range []time.Duration{0, 10, 100, 199, 200, 400} {
		position(ms * time.Millisecond)
	}
	if want := []tts.Source{first, {}, second, {}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("highlights = %+v, want %+v", got, want)
	}
}

func TestPrepareUtterances(t *testing.T) {
	b := &book.Book{Language: "ru", Contents: []book.Block{
		{Kind: book.Heading, Inlines: []book.Inline{{Text: "Глава"}}},
		{Inlines: []book.Inline{{Text: "«Ты придёшь?» — спросил он. Он звони́т. [[[Пример]]]"}}},
	}}
	got, _ := prepare(tts.Build(b, tts.Options{}))
	want := []utterance{
		{"Глава́", 92, 560},
		{"«Ты придёшь?»", 100, 290},
		{"спросил он.", 100, 270},
		{"Он звони́т.", 100, 270},
		{"[ [ [Приме́р] ] ]", 100, 0},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestExportPreservesExistingOutput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book.wav")
	if err := os.WriteFile(path, []byte("previous audio"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := (Engine{}).Export(context.Background(), spokenPlan(), path); err == nil {
		t.Fatal("export succeeded with an existing destination")
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "previous audio" {
		t.Fatalf("existing output changed: %q, %v", got, err)
	}
}

func TestExportFailureLeavesNoFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "book.wav")
	engine := Engine{Python: filepath.Join(dir, "no-such-interpreter"), Model: "fake.onnx"}
	if err := engine.Export(context.Background(), spokenPlan(), path); err == nil {
		t.Fatal("export succeeded without Piper")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("export left files behind: %v, %v", entries, err)
	}
}

func spokenPlan() tts.Plan {
	return tts.Build(&book.Book{Contents: []book.Block{{Inlines: []book.Inline{{Text: "Hello."}}}}}, tts.Options{})
}
