package library

import (
	"context"
	"math/bits"
)

type indexBuildProgress struct {
	ctx    context.Context
	report func(IndexProgress)
	last   uint8
}

type indexBuildSpan struct {
	progress   *indexBuildProgress
	start, end uint8
}

func (span indexBuildSpan) subspan(from, to uint8) indexBuildSpan {
	if span.progress == nil || span.start == span.end {
		return span
	}
	width := int(span.end) - int(span.start)
	start := int(span.start) + int(from)*width/100
	end := int(span.start) + int(to)*width/100
	return indexBuildSpan{
		progress: span.progress,
		start:    uint8(start),
		end:      uint8(end),
	}
}

func (span indexBuildSpan) advance(done, total int) error {
	progress := span.progress
	if progress == nil || progress.report == nil || span.start == span.end || total <= 0 || done <= 0 {
		return nil
	}
	if done != total && done&255 != 0 {
		return nil
	}
	if err := span.contextErr(); err != nil {
		return err
	}
	width := int(span.end) - int(span.start)
	if width <= 0 {
		return nil
	}
	percent := int(span.start) + scaledSpanPercent(width, done, total)
	if percent >= 100 || uint8(percent) <= progress.last {
		return nil
	}
	progress.last = uint8(percent)
	progress.report(IndexProgress{Stage: IndexBuilding, Percent: uint8(percent)})
	return span.contextErr()
}

func (span indexBuildSpan) finish() error {
	progress := span.progress
	if progress == nil || progress.report == nil || span.start == span.end {
		return nil
	}
	if err := span.contextErr(); err != nil {
		return err
	}
	percent := int(span.end)
	if percent >= 100 || uint8(percent) <= progress.last {
		return nil
	}
	progress.last = uint8(percent)
	progress.report(IndexProgress{Stage: IndexBuilding, Percent: uint8(percent)})
	return span.contextErr()
}

func (span indexBuildSpan) contextErr() error {
	if span.progress.ctx == nil {
		return nil
	}
	return span.progress.ctx.Err()
}

func scaledSpanPercent(width, done, total int) int {
	if width <= 0 || done <= 0 || total <= 0 {
		return 0
	}
	if done >= total {
		return width
	}
	hi, lo := bits.Mul64(uint64(width), uint64(done))
	quotient, _ := bits.Div64(hi, lo, uint64(total))
	return int(quotient)
}
