package piper

import (
	"bytes"
	"context"
	"reflect"
	"testing"
	"time"

	"ader/internal/tts"
)

func TestPlaybackPausePreservesTheNextPCMSample(t *testing.T) {
	playback := NewPlayback()
	pcm := bytes.NewReader([]byte{1, 2, 3, 4, 5, 6})
	buffer := make([]byte, 2)
	for _, step := range []struct {
		paused bool
		read   int
		want   []byte
	}{
		{false, 2, []byte{1, 2}},
		{true, 0, []byte{0, 0}},
		{true, 0, []byte{0, 0}},
		{false, 2, []byte{3, 4}},
		{false, 2, []byte{5, 6}},
	} {
		playback.SetPaused(step.paused)
		n, err := playback.readPCM(pcm, buffer)
		if n != step.read || !bytes.Equal(buffer, step.want) || err != nil {
			t.Fatalf("paused %t: got %v, read %d, err %v", step.paused, buffer, n, err)
		}
	}
}

func TestPlaybackPauseWaitsForResumeOrCancellation(t *testing.T) {
	playback := NewPlayback()
	playback.SetPaused(true)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	resumed := make(chan error, 1)
	go func() { resumed <- playback.wait(ctx) }()
	select {
	case err := <-resumed:
		t.Fatalf("paused playback continued: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	playback.SetPaused(false)
	if err := <-resumed; err != nil {
		t.Fatal(err)
	}
	playback.SetPaused(true)
	cancel()
	if err := playback.wait(ctx); err != context.Canceled {
		t.Fatalf("canceled playback wait returned %v", err)
	}
}

func TestSentenceQueueSynthesizesInOrderWhilePlaying(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	synthesized := make(chan int, 10)
	var played []int
	next := 0
	err := playSentenceQueue(ctx, cancel, func() (tts.Sentence, bool) {
		next++
		return tts.Sentence{}, next <= 6
	}, func(index int, _ tts.Sentence) (sentenceAudio, error) {
		synthesized <- index
		return sentenceAudio{index: index}, nil
	}, func(clip sentenceAudio) error {
		played = append(played, clip.index)
		if clip.index == 0 {
			for want := 0; want <= sentenceLookahead; want++ {
				select {
				case got := <-synthesized:
					if got != want {
						t.Errorf("synthesized %d at position %d", got, want)
					}
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			select {
			case index := <-synthesized:
				t.Errorf("synthesized %d beyond the lookahead limit", index)
			case <-time.After(20 * time.Millisecond):
			}
		}
		return nil
	})
	if err != nil || !reflect.DeepEqual(played, []int{0, 1, 2, 3, 4, 5}) {
		t.Fatalf("played %v, err %v", played, err)
	}
}
