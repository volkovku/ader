package reader

import (
	"unicode/utf8"

	"ader/internal/tts"

	"github.com/jroimartin/gocui"
)

// A speech run maps bytes in a wrapped line to the logical reading text.
// A run with different lengths represents one rune whose case changed.
type SpeechRun struct {
	Display, Source tts.Span
}

func appendSpeechRun(runs []SpeechRun, displayStart, displayEnd, sourceStart, sourceEnd int) []SpeechRun {
	if sourceStart == sourceEnd {
		return runs
	}
	if len(runs) > 0 {
		last := &runs[len(runs)-1]
		if last.Display.End == displayStart && last.Source.End == sourceStart &&
			last.Display.End-last.Display.Start == last.Source.End-last.Source.Start &&
			displayEnd-displayStart == sourceEnd-sourceStart {
			last.Display.End, last.Source.End = displayEnd, sourceEnd
			return runs
		}
	}
	return append(runs, SpeechRun{
		Display: tts.Span{Start: displayStart, End: displayEnd},
		Source:  tts.Span{Start: sourceStart, End: sourceEnd},
	})
}

func (row SourceLine) SpeechRuns(start, end, padding, base int) *[]SpeechRun {
	if len(row.Insertions) == 0 {
		runs := appendSpeechRun(nil, padding, padding+end-start, base+start, base+end)
		return &runs
	}
	var runs []SpeechRun
	for i, ch := range row.Text[start:end] {
		size := utf8.RuneLen(ch)
		runs = appendSpeechRun(runs, padding+i, padding+i+size,
			base+row.LogicalOffset(start+i), base+row.LogicalOffset(start+i+size))
	}
	return &runs
}

func CropSpeechRuns(runs []SpeechRun, start, end, padding int) *[]SpeechRun {
	var result []SpeechRun
	for _, run := range runs {
		from, to := max(start, run.Display.Start), min(end, run.Display.End)
		if from >= to {
			continue
		}
		source := run.Source
		if run.Display.End-run.Display.Start == source.End-source.Start {
			source.Start += from - run.Display.Start
			source.End -= run.Display.End - to
		}
		result = appendSpeechRun(result, from-start+padding, to-start+padding, source.Start, source.End)
	}
	if len(result) == 0 {
		return nil
	}
	return &result
}

func (row Line) SpeechStyles(span tts.Span, attrs gocui.Attribute) []TextStyle {
	if row.Speech == nil || span.End <= span.Start {
		return nil
	}
	var styles []TextStyle
	for _, run := range *row.Speech {
		from, to := max(span.Start, run.Source.Start), min(span.End, run.Source.End)
		if from >= to {
			continue
		}
		display := run.Display
		if display.End-display.Start == run.Source.End-run.Source.Start {
			display.Start += from - run.Source.Start
			display.End -= run.Source.End - to
		}
		styles = AppendStyle(styles, display.Start, display.End, attrs)
	}
	return styles
}
