package libraryui

import (
	"ader/internal/library"
	"ader/internal/tui/bookdialog"
	"ader/internal/tui/ui"
	"time"
)

const (
	LibraryBookPrefixWidth   = 8
	LibraryBookMinBodyWidth  = 4
	LibraryBookNoRatingColor = 240 // Zero-based xterm-256 dark gray.
)

type LibraryResultScroll struct {
	Entry        library.EntryID
	Label        library.BookLabel
	Width        int // Width of the body only.
	Offset, Last int // Indices into clusters, never UTF-8 byte offsets.
	Display      []rune
	Clusters     []LibraryLabelCluster
	Matched      []bool // Prepared match flags, indexed by display cluster; nil when unmarked.
	TotalWidth   int
	Timer        *time.Timer
}

func (s *LibrarySearchPresenter) ResetResultScroll(entry library.EntryID, label library.BookLabel, width int) {
	if s == nil {
		return
	}
	if scroll := s.ResultScroll; scroll != nil &&
		scroll.Entry == entry && scroll.Label.Text == label.Text && scroll.Width == width {
		return
	}
	s.StopResultScroll()
	if width <= 0 {
		return
	}
	display, clusters := LibraryLabelDisplayRunes(bookdialog.DisplayOpenText(label.Text))
	if len(clusters) == 0 {
		return
	}
	total := LibraryLabelClustersWidth(display, clusters)
	scroll := &LibraryResultScroll{
		Entry:      entry,
		Label:      label,
		Width:      width,
		Offset:     0,
		Display:    display,
		Clusters:   clusters,
		TotalWidth: total,
	}
	if total > width {
		scroll.Matched = LibraryMatchedClusters(label, clusters)
		last := len(clusters) - 1
		remaining := total
		for start := 0; start < len(clusters); start++ {
			if remaining <= width {
				last = start
				break
			}
			remaining -= LibraryLabelClusterWidth(display, clusters[start])
		}
		scroll.Last = last
	}
	s.ResultScroll = scroll
}

func (s *LibrarySearchPresenter) StopResultScroll() {
	if s == nil {
		return
	}
	if scroll := s.ResultScroll; scroll != nil {
		if scroll.Timer != nil {
			scroll.Timer.Stop()
			scroll.Timer = nil
		}
		s.ResultScroll = nil
	}
}

func (s *LibrarySearchPresenter) ScheduleResultScroll(enqueue func(func())) {
	if s == nil || (s.catalog != nil && !s.active) {
		return
	}
	scroll := s.ResultScroll
	if scroll == nil || scroll.Last <= 0 || scroll.Timer != nil {
		return
	}
	if enqueue == nil {
		enqueue = func(func()) {}
	}
	delay := ui.FileScrollStep
	if scroll.Offset == 0 || scroll.Offset >= scroll.Last {
		delay = ui.FileScrollPause
	}
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		enqueue(func() {
			if s.ResultScroll != scroll || scroll.Timer != timer {
				return
			}
			scroll.Timer = nil
			scroll.Advance()
		})
	})
	scroll.Timer = timer
}

func (scroll *LibraryResultScroll) Advance() {
	if scroll == nil {
		return
	}
	if scroll.Last <= 0 || scroll.Offset >= scroll.Last || scroll.Offset < 0 {
		scroll.Offset = 0
		return
	}
	scroll.Offset++
}
