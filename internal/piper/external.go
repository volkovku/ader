//go:build !linux || !amd64 || !cgo

package piper

import (
	"context"
	"os/exec"
	"strconv"
	"time"
)

const managed = false

func playAudio(ctx context.Context, playback *Playback, path string, ready func(), position func(time.Duration)) error {
	var offset time.Duration
	for {
		if err := playback.wait(ctx); err != nil {
			return err
		}
		next, err := playExternalAudio(ctx, playback, path, offset, ready, position)
		if err != nil || next == 0 {
			return err
		}
		offset = next
		ready = func() {}
	}
}

// ffplay has no pause control in headless mode. Resume by seeking into the
// same WAV using the elapsed playback clock for this clip.
func playExternalAudio(ctx context.Context, playback *Playback, path string, offset time.Duration, ready func(), position func(time.Duration)) (time.Duration, error) {
	clip, cancel := context.WithCancel(ctx)
	defer cancel()
	seek := strconv.FormatFloat(offset.Seconds(), 'f', 6, 64)
	cmd := exec.CommandContext(clip, "ffplay", "-nodisp", "-autoexit", "-nostats", "-loglevel", "error", "-ss", seek, "-i", path)
	done := make(chan error, 1)
	go func() { done <- run(clip, cmd, "ffplay") }()
	start := time.Now()
	ready()
	position(offset)
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case err := <-done:
			return 0, err
		case <-ctx.Done():
			cancel()
			<-done
			return 0, ctx.Err()
		case <-playback.changed:
			if playback.Paused() {
				pausedAt := offset + time.Since(start)
				cancel()
				<-done
				return pausedAt, nil
			}
		case <-ticker.C:
			if !playback.Paused() {
				position(offset + time.Since(start))
			}
		}
	}
}
