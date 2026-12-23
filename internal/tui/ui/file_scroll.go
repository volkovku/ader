package ui

import (
	"time"
	"unicode/utf8"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

const (
	FileScrollPause = 900 * time.Millisecond
	FileScrollStep  = 140 * time.Millisecond
)

type FileScroll struct {
	Path, Text string
	Width      int
	Offset     int
	Timer      *time.Timer
	generation uint64
}

func (s *FileScroll) AtEnd() bool {
	return runewidth.StringWidth(s.Text[s.Offset:]) <= s.Width
}

func (s *FileScroll) Advance() {
	if s.AtEnd() {
		s.Offset = 0
		return
	}
	_, size := utf8.DecodeRuneInString(s.Text[s.Offset:])
	s.Offset += size
	for s.Offset < len(s.Text) {
		ch, size := utf8.DecodeRuneInString(s.Text[s.Offset:])
		if runewidth.RuneWidth(ch) != 0 {
			break
		}
		s.Offset += size
	}
}

func StopFileScroll(state **FileScroll) {
	PauseFileScroll(*state)
	*state = nil
}

func PauseFileScroll(s *FileScroll) {
	if s != nil && s.Timer != nil {
		s.Timer.Stop()
		s.Timer = nil
		s.generation++
	}
}

func ResetFileScroll(state **FileScroll, path, text string, width int) {
	if s := *state; s != nil && s.Path == path && s.Text == text && s.Width == width {
		return
	}
	StopFileScroll(state)
	if width > 0 && runewidth.StringWidth(text) > width {
		*state = &FileScroll{Path: path, Text: text, Width: width}
	}
}

func ScheduleFileScroll(g *gocui.Gui, state **FileScroll) {
	s := *state
	if s == nil || s.Timer != nil {
		return
	}
	delay := FileScrollStep
	if s.Offset == 0 || s.AtEnd() {
		delay = FileScrollPause
	}
	generation := s.generation
	s.Timer = time.AfterFunc(delay, func() {
		g.Update(func(*gocui.Gui) error {
			// Ignore a tick already queued when focus or display mode changed.
			if *state == s && s.generation == generation {
				s.Timer = nil
				s.Advance()
			}
			return nil
		})
	})
}
