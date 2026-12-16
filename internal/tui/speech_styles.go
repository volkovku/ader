package tui

import (
	"unicode/utf8"

	"ader/internal/tts"
	"github.com/jroimartin/gocui"
)

// A speech run maps bytes in a wrapped line to the logical reading text.
// A run with different lengths represents one rune whose case changed.
type speechRun struct {
	display, source tts.Span
}

func appendSpeechRun(runs []speechRun, displayStart, displayEnd, sourceStart, sourceEnd int) []speechRun {
	if sourceStart == sourceEnd {
		return runs
	}
	if len(runs) > 0 {
		last := &runs[len(runs)-1]
		if last.display.End == displayStart && last.source.End == sourceStart &&
			last.display.End-last.display.Start == last.source.End-last.source.Start &&
			displayEnd-displayStart == sourceEnd-sourceStart {
			last.display.End, last.source.End = displayEnd, sourceEnd
			return runs
		}
	}
	return append(runs, speechRun{
		display: tts.Span{Start: displayStart, End: displayEnd},
		source:  tts.Span{Start: sourceStart, End: sourceEnd},
	})
}

func (row sourceLine) speechRuns(start, end, padding, base int) *[]speechRun {
	if len(row.insertions) == 0 {
		runs := appendSpeechRun(nil, padding, padding+end-start, base+start, base+end)
		return &runs
	}
	var runs []speechRun
	for i, ch := range row.text[start:end] {
		size := utf8.RuneLen(ch)
		runs = appendSpeechRun(runs, padding+i, padding+i+size,
			base+row.logicalOffset(start+i), base+row.logicalOffset(start+i+size))
	}
	return &runs
}

func cropSpeechRuns(runs []speechRun, start, end, padding int) *[]speechRun {
	var result []speechRun
	for _, run := range runs {
		from, to := max(start, run.display.Start), min(end, run.display.End)
		if from >= to {
			continue
		}
		source := run.source
		if run.display.End-run.display.Start == source.End-source.Start {
			source.Start += from - run.display.Start
			source.End -= run.display.End - to
		}
		result = appendSpeechRun(result, from-start+padding, to-start+padding, source.Start, source.End)
	}
	if len(result) == 0 {
		return nil
	}
	return &result
}

func (row line) speechStyles(span tts.Span, attrs gocui.Attribute) []textStyle {
	if row.speech == nil || span.End <= span.Start {
		return nil
	}
	var styles []textStyle
	for _, run := range *row.speech {
		from, to := max(span.Start, run.source.Start), min(span.End, run.source.End)
		if from >= to {
			continue
		}
		display := run.display
		if display.End-display.Start == run.source.End-run.source.Start {
			display.Start += from - run.source.Start
			display.End -= run.source.End - to
		}
		styles = appendStyle(styles, display.Start, display.End, attrs)
	}
	return styles
}
