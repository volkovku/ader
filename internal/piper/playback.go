package piper

import (
	"context"
	"io"
	"sync/atomic"
)

// Playback controls playback for a narration session, including between clips.
type Playback struct {
	paused  atomic.Bool
	changed chan struct{}
}

func NewPlayback() *Playback {
	return &Playback{changed: make(chan struct{}, 1)}
}

func (p *Playback) Paused() bool { return p.paused.Load() }

// readPCM supplies silence during a pause without advancing the audio reader.
func (p *Playback) readPCM(source io.Reader, output []byte) (n int, err error) {
	if !p.Paused() {
		n, err = io.ReadFull(source, output)
	}
	clear(output[n:])
	return n, err
}

func (p *Playback) SetPaused(paused bool) {
	if p.paused.Swap(paused) == paused {
		return
	}
	select {
	case p.changed <- struct{}{}:
	default:
	}
}

func (p *Playback) wait(ctx context.Context) error {
	for p.Paused() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-p.changed:
		}
	}
	return ctx.Err()
}
