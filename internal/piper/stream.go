package piper

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"ader/internal/tts"
)

const sentenceLookahead = 3

type sentenceAudio struct {
	index   int
	path    string
	timings []utteranceTiming
	sources []tts.Source
}

// Play uses one Piper process to synthesize sentences in order while the
// preceding audio plays. The iterator is called by the synthesis worker.
func (e Engine) Play(ctx context.Context, playback *Playback, language string, fromOffset int, next func() (tts.Sentence, bool), ready func(), highlight func(tts.Source)) (result error) {
	python, model, err := e.resources(ctx, language)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "ader-piper-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	args := []string{"-c", synthesize, model, "--stream"}
	if managed && e.Python == "" {
		args = append([]string{"-I"}, args...)
	}
	cmd := exec.CommandContext(ctx, python, args...)
	input, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		input.Close()
		return err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		input.Close()
		output.Close()
		return fmt.Errorf("Piper: %w", err)
	}
	defer func() {
		input.Close()
		waitErr := cmd.Wait()
		if ctx.Err() != nil {
			return
		}
		if waitErr != nil {
			if message := strings.TrimSpace(stderr.String()); message != "" {
				result = fmt.Errorf("Piper: %s", message)
			} else if result == nil {
				result = fmt.Errorf("Piper: %w", waitErr)
			}
		}
	}()

	encode, decode := json.NewEncoder(input), json.NewDecoder(output)
	render := func(index int, sentence tts.Sentence) (sentenceAudio, error) {
		clip := sentenceAudio{index: index, path: filepath.Join(dir, fmt.Sprintf("%d.wav", index))}
		utterances, sources := prepare(tts.Plan{Sentences: []tts.Sentence{sentence}})
		for len(sources) > 0 && sources[0].Start < fromOffset {
			utterances, sources = utterances[1:], sources[1:]
		}
		if len(utterances) == 0 {
			return clip, nil
		}
		utterances[len(utterances)-1].PauseAfterMS = sentence.Phrases[len(sentence.Phrases)-1].PauseAfterMS
		clip.sources = sources
		request := struct {
			Path       string      `json:"path"`
			Utterances []utterance `json:"utterances"`
		}{clip.path, utterances}
		if err := encode.Encode(request); err != nil {
			return clip, fmt.Errorf("send sentence to Piper: %w", err)
		}
		if err := decode.Decode(&clip.timings); err != nil {
			return clip, fmt.Errorf("read sentence from Piper: %w", err)
		}
		return clip, nil
	}

	started := false
	err = playSentenceQueue(ctx, cancel, next, render, func(clip sentenceAudio) error {
		defer os.Remove(clip.path)
		if len(clip.timings) == 0 {
			return nil
		}
		if err := playback.wait(ctx); err != nil {
			return err
		}
		err := playAudio(ctx, playback, clip.path, func() {
			if !started {
				started = true
				ready()
			}
		}, trackUtterances(clip.timings, clip.sources, highlight))
		if err != nil {
			return err
		}
		if err := playback.wait(ctx); err != nil {
			return err
		}
		highlight(tts.Source{})
		return nil
	})
	if err == nil && !started {
		return fmt.Errorf("Piper did not produce any audio")
	}
	return err
}

func playSentenceQueue(
	ctx context.Context,
	cancel context.CancelFunc,
	next func() (tts.Sentence, bool),
	render func(int, tts.Sentence) (sentenceAudio, error),
	play func(sentenceAudio) error,
) error {
	queue := make(chan sentenceAudio, sentenceLookahead)
	slots := make(chan struct{}, sentenceLookahead)
	produced := make(chan error, 1)
	go func() {
		defer close(queue)
		for index := 0; ; index++ {
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				produced <- ctx.Err()
				return
			}
			if err := ctx.Err(); err != nil {
				produced <- err
				return
			}
			sentence, ok := next()
			if !ok {
				produced <- nil
				return
			}
			clip, err := render(index, sentence)
			if err != nil {
				produced <- err
				return
			}
			select {
			case queue <- clip:
			case <-ctx.Done():
				produced <- ctx.Err()
				return
			}
		}
	}()
	for clip := range queue {
		// The current clip leaves the lookahead window when playback begins.
		<-slots
		if err := ctx.Err(); err != nil {
			cancel()
			<-produced
			return err
		}
		if err := play(clip); err != nil {
			cancel()
			<-produced
			return err
		}
	}
	return <-produced
}
