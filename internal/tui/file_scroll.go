package tui

import (
	"time"
	"unicode/utf8"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

const (
	fileScrollPause = 900 * time.Millisecond
	fileScrollStep  = 140 * time.Millisecond
)

type fileScroll struct {
	path, text string
	width      int
	offset     int
	timer      *time.Timer
}

func (s *fileScroll) atEnd() bool {
	return runewidth.StringWidth(s.text[s.offset:]) <= s.width
}

func (s *fileScroll) advance() {
	if s.atEnd() {
		s.offset = 0
		return
	}
	_, size := utf8.DecodeRuneInString(s.text[s.offset:])
	s.offset += size
	for s.offset < len(s.text) {
		ch, size := utf8.DecodeRuneInString(s.text[s.offset:])
		if runewidth.RuneWidth(ch) != 0 {
			break
		}
		s.offset += size
	}
}

func (d *bookDialog) stopFileScroll() {
	stopFileScroll(&d.fileScroll)
}

func stopFileScroll(state **fileScroll) {
	if s := *state; s != nil && s.timer != nil {
		s.timer.Stop()
	}
	*state = nil
}

func resetFileScroll(state **fileScroll, path, text string, width int) {
	if s := *state; s != nil && s.path == path && s.text == text && s.width == width {
		return
	}
	stopFileScroll(state)
	if width > 0 && runewidth.StringWidth(text) > width {
		*state = &fileScroll{path: path, text: text, width: width}
	}
}

func (d *bookDialog) updateFileScroll(g *gocui.Gui, path, text string, width int) {
	resetFileScroll(&d.fileScroll, path, text, width)
	scheduleFileScroll(g, &d.fileScroll)
}

func scheduleFileScroll(g *gocui.Gui, state **fileScroll) {
	s := *state
	if s == nil || s.timer != nil {
		return
	}
	delay := fileScrollStep
	if s.offset == 0 || s.atEnd() {
		delay = fileScrollPause
	}
	s.timer = time.AfterFunc(delay, func() {
		g.Update(func(*gocui.Gui) error {
			// Ignore a tick already queued when focus or display mode changed.
			if *state == s {
				s.timer = nil
				s.advance()
			}
			return nil
		})
	})
}
