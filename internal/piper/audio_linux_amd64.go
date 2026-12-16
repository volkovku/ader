//go:build cgo

package piper

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"sync/atomic"
	"time"

	"github.com/gen2brain/malgo"
)

const managed = true

func playAudio(ctx context.Context, playback *Playback, path string, ready func(), position func(time.Duration)) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	// The Piper worker writes a canonical 44-byte WAV header for mono PCM.
	var header [44]byte
	if _, err := io.ReadFull(file, header[:]); err != nil {
		return err
	}
	if string(header[:4]) != "RIFF" || string(header[8:16]) != "WAVEfmt " ||
		binary.LittleEndian.Uint32(header[16:]) != 16 || binary.LittleEndian.Uint16(header[20:]) != 1 ||
		binary.LittleEndian.Uint16(header[22:]) != 1 || binary.LittleEndian.Uint16(header[34:]) != 16 ||
		string(header[36:40]) != "data" {
		return fmt.Errorf("Piper did not produce a mono 16-bit PCM WAV")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	audio, err := malgo.InitContext([]malgo.Backend{malgo.BackendPulseaudio, malgo.BackendAlsa, malgo.BackendJack}, malgo.ContextConfig{}, nil)
	if err != nil {
		return fmt.Errorf("open system audio: %w", err)
	}
	defer audio.Free()
	defer audio.Uninit()
	config := malgo.DefaultDeviceConfig(malgo.Playback)
	config.Playback.Format, config.Playback.Channels = malgo.FormatS16, 1
	config.SampleRate = binary.LittleEndian.Uint32(header[24:])
	if config.SampleRate == 0 {
		return fmt.Errorf("Piper WAV has no sample rate")
	}
	config.PeriodSizeInMilliseconds = 25
	pcm := io.LimitReader(file, int64(binary.LittleEndian.Uint32(header[40:])))
	done := make(chan error, 1)
	finished := false
	var frames atomic.Int64
	device, err := malgo.InitDevice(audio.Context, config, malgo.DeviceCallbacks{Data: func(output, _ []byte, _ uint32) {
		n, err := playback.readPCM(pcm, output)
		if n != 0 {
			frames.Add(int64(n / 2))
		}
		if err != nil && !finished {
			finished = true
			done <- err
		}
	}})
	if err != nil {
		return fmt.Errorf("open system audio device: %w", err)
	}
	defer device.Uninit()
	if err := device.Start(); err != nil {
		return fmt.Errorf("start audio: %w", err)
	}
	ready()
	position(0)
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
playback:
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if !playback.Paused() {
				position(time.Duration(frames.Load()) * time.Second / time.Duration(config.SampleRate))
			}
		case err := <-done:
			if err != io.EOF && err != io.ErrUnexpectedEOF {
				return err
			}
			break playback
		}
	}
	// Allow the valid samples in the last callback to reach the audio device.
	timer := time.NewTimer(100 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
