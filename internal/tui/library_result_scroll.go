package tui

import (
	"time"

	"ader/internal/library"
)

const (
	libraryBookPrefixWidth   = 8
	libraryBookMinBodyWidth  = 4
	libraryBookNoRatingColor = 240 // Zero-based xterm-256 dark gray.
)

type libraryResultScroll struct {
	entry        library.EntryID
	label        library.BookLabel
	width        int // Width of the body only.
	offset, last int // Indices into clusters, never UTF-8 byte offsets.
	display      []rune
	clusters     []libraryLabelCluster
	matched      []bool // Prepared match flags, indexed by display cluster; nil when unmarked.
	totalWidth   int
	timer        *time.Timer
}

func (s *libraryScreen) resetResultScroll(entry library.EntryID, label library.BookLabel, width int) {
	if s == nil {
		return
	}
	if scroll := s.resultScroll; scroll != nil &&
		scroll.entry == entry && scroll.label.Text == label.Text && scroll.width == width {
		return
	}
	s.stopResultScroll()
	if width <= 0 {
		return
	}
	display, clusters := libraryLabelDisplayRunes(displayOpenText(label.Text))
	if len(clusters) == 0 {
		return
	}
	total := libraryLabelClustersWidth(display, clusters)
	scroll := &libraryResultScroll{
		entry:      entry,
		label:      label,
		width:      width,
		offset:     0,
		display:    display,
		clusters:   clusters,
		totalWidth: total,
	}
	if total > width {
		scroll.matched = libraryMatchedClusters(label, clusters)
		last := len(clusters) - 1
		remaining := total
		for start := 0; start < len(clusters); start++ {
			if remaining <= width {
				last = start
				break
			}
			remaining -= libraryLabelClusterWidth(display, clusters[start])
		}
		scroll.last = last
	}
	s.resultScroll = scroll
}

func (s *libraryScreen) stopResultScroll() {
	if s == nil {
		return
	}
	if scroll := s.resultScroll; scroll != nil {
		if scroll.timer != nil {
			scroll.timer.Stop()
			scroll.timer = nil
		}
		s.resultScroll = nil
	}
}

func (s *libraryScreen) scheduleResultScroll(enqueue func(func())) {
	if s == nil {
		return
	}
	scroll := s.resultScroll
	if scroll == nil || scroll.last <= 0 || scroll.timer != nil {
		return
	}
	if enqueue == nil {
		enqueue = func(func()) {}
	}
	delay := fileScrollStep
	if scroll.offset == 0 || scroll.offset >= scroll.last {
		delay = fileScrollPause
	}
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		enqueue(func() {
			if s.resultScroll != scroll || scroll.timer != timer {
				return
			}
			scroll.timer = nil
			scroll.advance()
		})
	})
	scroll.timer = timer
}

func (scroll *libraryResultScroll) advance() {
	if scroll == nil {
		return
	}
	if scroll.last <= 0 || scroll.offset >= scroll.last || scroll.offset < 0 {
		scroll.offset = 0
		return
	}
	scroll.offset++
}
