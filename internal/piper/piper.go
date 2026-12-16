// Package piper renders a speech plan with OHF-Voice Piper in a local Python process.
package piper

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"ader/internal/tts"
)

//go:embed synthesize.py
var synthesize string

type Engine struct {
	Model    string
	Python   string
	Download DownloadUI
}

func (e Engine) Available() bool { return managed || e.Model != "" }

type utterance struct {
	Text         string `json:"text"`
	RatePercent  int    `json:"rate_percent"`
	PauseAfterMS int    `json:"pause_after_ms"`
}

// Export publishes a completed WAV at destination if that path is available.
func (e Engine) Export(ctx context.Context, plan tts.Plan, destination string) error {
	if _, err := os.Lstat(destination); err == nil {
		return fmt.Errorf("WAV output already exists: %s", destination)
	} else if !os.IsNotExist(err) {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(destination), ".ader-speech-*.wav")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := file.Close(); err != nil {
		return err
	}
	utterances, _ := prepare(plan)
	if err := e.render(ctx, plan.Language, utterances, file.Name()); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.Link(file.Name(), destination)
}

type utteranceTiming struct {
	Index int
	Start int64 // Microseconds from the start of the WAV.
	End   int64
}

func trackUtterances(timings []utteranceTiming, sources []tts.Source, highlight func(tts.Source)) func(time.Duration) {
	next, active := 0, -1
	return func(position time.Duration) {
		micros := position.Microseconds()
		for next < len(timings) && micros >= timings[next].End {
			next++
		}
		index := -1
		if next < len(timings) && micros >= timings[next].Start {
			index = timings[next].Index
		}
		if index == active {
			return
		}
		active = index
		if index >= 0 && index < len(sources) {
			highlight(sources[index])
		} else {
			highlight(tts.Source{})
		}
	}
}

func (e Engine) render(ctx context.Context, language string, utterances []utterance, output string) error {
	if len(utterances) == 0 {
		return fmt.Errorf("there is no text to synthesize")
	}
	input, err := json.Marshal(utterances)
	if err != nil {
		return err
	}
	python, model, err := e.resources(ctx, language)
	if err != nil {
		return err
	}
	// The private runtime uses only its own site-packages and ignores PYTHONPATH.
	args := []string{"-c", synthesize, model, output}
	if managed && e.Python == "" {
		args = append([]string{"-I"}, args...)
	}
	cmd := exec.CommandContext(ctx, python, args...)
	cmd.Stdin = bytes.NewReader(input)
	return run(ctx, cmd, "Piper")
}

func run(ctx context.Context, cmd *exec.Cmd, name string) error {
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if message := strings.TrimSpace(stderr.String()); message != "" && (err != nil || name == "ffplay") {
		return fmt.Errorf("%s: %s", name, message)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// Treat bracketed book text as text even when it looks like Piper phoneme markup.
func plainPiperText(text string) string {
	if !strings.Contains(text, "[[") && !strings.Contains(text, "]]") {
		return text
	}
	var plain strings.Builder
	for i, ch := range text {
		if i > 0 && (ch == '[' || ch == ']') && text[i-1] == byte(ch) {
			plain.WriteByte(' ')
		}
		plain.WriteRune(ch)
	}
	return plain.String()
}

// PhraseSpans reports the source spans of the spoken fragments of a sentence.
func PhraseSpans(sentence tts.Sentence) []tts.Span {
	_, sources := prepare(tts.Plan{Sentences: []tts.Sentence{sentence}})
	spans := make([]tts.Span, 0, len(sources))
	for _, source := range sources {
		spans = append(spans, source.Span)
	}
	return spans
}

func prepare(plan tts.Plan) ([]utterance, []tts.Source) {
	var result []utterance
	var sources []tts.Source
	for _, sentence := range plan.Sentences {
		stressIndex := 0
		appendText := func(start, end, rate, pause int) {
			source := sentence.Source
			raw := sentence.Text[start:end]
			left := strings.TrimLeftFunc(raw, unicode.IsSpace)
			source.Start += start + len(raw) - len(left)
			source.End = source.Start + len(strings.TrimRightFunc(left, unicode.IsSpace))
			var text strings.Builder
			for stressIndex < len(sentence.Stress) && sentence.Stress[stressIndex].Offset < end {
				mark := sentence.Stress[stressIndex]
				stressIndex++
				if mark.Offset < start || mark.Origin == "explicit" || mark.Origin == "yo" {
					continue
				}
				_, size := utf8.DecodeRuneInString(sentence.Text[mark.Offset:end])
				vowelEnd := mark.Offset + size
				text.WriteString(sentence.Text[start:vowelEnd])
				text.WriteRune('\u0301')
				start = vowelEnd
			}
			text.WriteString(sentence.Text[start:end])
			if spoken := strings.Join(strings.Fields(text.String()), " "); spoken != "" {
				result = append(result, utterance{plainPiperText(spoken), rate, pause})
				sources = append(sources, source)
			}
		}
		for _, phrase := range sentence.Phrases {
			start := phrase.Start
			for _, pause := range phrase.Pauses {
				if pause.Intonation != "" {
					// The speech plan attaches this pause to the dialogue dash.
					_, dashSize := utf8.DecodeLastRuneInString(sentence.Text[start:pause.Offset])
					appendText(start, pause.Offset-dashSize, phrase.RatePercent, pause.MS)
					start = pause.Offset
				}
			}
			appendText(start, phrase.End, phrase.RatePercent, phrase.PauseAfterMS)
		}
	}
	if len(result) != 0 {
		result[len(result)-1].PauseAfterMS = 0
	}
	return result, sources
}
