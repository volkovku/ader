package reader

import (
	"image"
	"sort"
	"strings"
	"unicode"

	"ader/internal/history"
	"ader/internal/tts"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
	"github.com/rivo/uniseg"
)

// sourceLink uses byte indices in the source line before wrapping.
type sourceLink struct {
	start, end int
	id         string
}

func (p *sourceText) recordLink(link string, start int) {
	end := p.text.Len()
	if end == start {
		return
	}
	if p.lastLink == link {
		p.links[len(p.links)-1].end = end
	} else {
		p.links = append(p.links, sourceLink{start, end, link[1:]})
	}
	p.lastLink = link
}

// A destination ends at the boundary of the block that introduced it.
type linkTarget struct {
	first, end int
	start      int
}

type linkTargets map[string]*linkTarget

// Move completed child ranges past inserted metadata. A containing block
// still under construction gets its end once its children have been laid out.
func (targets linkTargets) shift(first, count int) {
	if count == 0 {
		return
	}
	for _, target := range targets {
		if target.first >= first && target.end > target.first {
			target.first += count
			target.end += count
		}
	}
}

func (targets linkTargets) add(id string, first, start int) *linkTarget {
	if targets == nil || id == "" || targets[id] != nil {
		return nil
	}
	target := &linkTarget{first: first, start: start}
	targets[id] = target
	return target
}

// Link describes one occurrence and its bounded preview.
type Link struct {
	Label, Text string
	Range       history.Bookmark
	offset      int
	chapter     bool
}

type linkRange struct {
	start, end int
	id, label  string
}

func (r *ReaderPresenter) indexLinks(row SourceLine, base int) {
	if len(row.links) == 0 {
		return
	}
	text := row.LogicalText()
	for _, ref := range row.links {
		start, end := row.LogicalOffset(ref.start), row.LogicalOffset(ref.end)
		if start == end {
			continue
		}
		label := strings.TrimLeftFunc(text[start:end], unicode.IsSpace)
		start = end - len(label)
		label = strings.TrimRightFunc(label, unicode.IsSpace)
		if label != "" {
			r.links = append(r.links, linkRange{base + start, base + start + len(label), ref.id, label})
		}
	}
}

// Paint the same logical ranges used by the link picker. The speech mapping
// excludes decorations and accounts for wrapped and uppercased text.
func (r *ReaderPresenter) linkStyles(line Line) []TextStyle {
	if len(r.links) == 0 || line.Speech == nil || len(*line.Speech) == 0 {
		return nil
	}
	runs := *line.Speech
	first := sort.Search(len(r.links), func(i int) bool { return r.links[i].end > runs[0].Source.Start })
	end := runs[len(runs)-1].Source.End
	var styles []TextStyle
	for _, ref := range r.links[first:] {
		if ref.start >= end {
			break
		}
		span := tts.Span{Start: ref.start, End: ref.end}
		styles = append(styles, line.SpeechStyles(span, r.PageTheme.LinkColor()|gocui.AttrUnderline)...)
	}
	return styles
}

// VisibleLinks projects the source ranges onto rendered text, using the same
// byte mappings as speech. One occurrence can cross a line or page boundary.
func (r *ReaderPresenter) VisibleLinks() []Link {
	var visible []Link
	r.visitLinkCells(history.Bookmark{}, func(ref linkRange, _ image.Rectangle) {
		if len(visible) == 0 || visible[len(visible)-1].Range.Start != ref.start {
			visible = append(visible, r.linkPreview(ref))
		}
	})
	return visible
}

func (r *ReaderPresenter) linkPreview(ref linkRange) Link {
	link := Link{Label: ref.label, Range: history.Bookmark{Start: ref.start, End: ref.end}}
	target := r.linkTargets[ref.id]
	if target == nil {
		return link
	}
	// A full dialog fits three rows of 56 cells. Up to two separating
	// spaces can disappear at wraps. Keep the first cluster past this
	// bound so the view can distinguish an exact fit from overflow.
	const capacity = 3*56 + 2
	var text strings.Builder
	cells := 0
	for i := target.first; i < target.end; i++ {
		row := r.SourceLines[i]
		line := row.Text
		if i == target.first {
			line = line[target.start:]
		}
		line = strings.TrimLeftFunc(line, unicode.IsSpace)
		if line == "" {
			continue
		}
		start := len(row.Text) - len(line)
		if text.Len() > 0 {
			text.WriteByte('\n')
		} else {
			link.offset = row.linkOffset + row.LogicalOffset(start)
			link.chapter = row.ChapterStart && start == 0
		}
		clusters := uniseg.NewGraphemes(strings.TrimSpace(line))
		for clusters.Next() {
			cluster := clusters.Str()
			// Script delimiters and extra preformatted spaces are display
			// insertions. Skip them without materializing the entire target.
			if len(row.Insertions) != 0 {
				left, right := clusters.Positions()
				if row.LogicalOffset(start+left) == row.LogicalOffset(start+right) {
					continue
				}
			}
			text.WriteString(cluster)
			cells += ui.PaneTextWidth(ui.DisplayText(ui.SanitizeText(cluster)))
			// A separator alone can disappear at the end of the last row.
			if cells > capacity && strings.TrimSpace(cluster) != "" {
				link.Text = text.String()
				return link
			}
		}
	}
	link.Text = text.String()
	return link
}

// LinkCells returns the selected occurrence's visible row fragments in screen cells.
func (r *ReaderPresenter) LinkCells(occurrence history.Bookmark) []image.Rectangle {
	var cells []image.Rectangle
	r.visitLinkCells(occurrence, func(_ linkRange, cell image.Rectangle) { cells = append(cells, cell) })
	return cells
}

// Project only rows that intersect a reference. A wrapped label can contribute
// several fragments, including on the right page of the spread.
func (r *ReaderPresenter) visitLinkCells(occurrence history.Bookmark, visit func(linkRange, image.Rectangle)) {
	if r.CurrentPage < 1 || r.Visible < 1 || len(r.links) == 0 {
		return
	}
	pages, height, _ := r.ReadingViewport(r.Width, r.Height)
	for i := 0; i < pages && r.CurrentPage+i <= r.TotalPages; i++ {
		_, _, left, right, top, bottom, _ := r.PageGeometry(r.Width, pages, i, height, r.PageTheme)
		first := r.PageStarts[r.CurrentPage+i-1]
		end := r.PageStarts[r.CurrentPage+i]
		for y, line := range r.Lines[first:end] {
			if y >= bottom-top-1 {
				break
			}
			if line.Speech == nil || len(*line.Speech) == 0 {
				continue
			}
			runs := *line.Speech
			start, stop := runs[0].Source.Start, runs[len(runs)-1].Source.End
			if occurrence.End > 0 {
				start = max(start, occurrence.Start)
				stop = min(stop, occurrence.End)
			}
			if start >= stop {
				continue
			}
			index := sort.Search(len(r.links), func(i int) bool { return r.links[i].end > start })
			if index == len(r.links) || r.links[index].start >= stop {
				continue
			}
			text := r.ReadingRowText(line, right-left-1)
			for _, ref := range r.links[index:] {
				if ref.start >= stop {
					break
				}
				styles := line.SpeechStyles(tts.Span{Start: ref.start, End: ref.end}, gocui.AttrUnderline)
				for _, span := range line.graphemeStyles(text, projectRanges(line.Text, text, styles)) {
					x := left + 1 + line.displayWidth(text[:span.Start])
					visit(ref, image.Rect(x, top+1+y, x+line.displayWidth(text[span.Start:span.End]), top+y+2))
				}
			}
		}
	}
}

// LinkPosition resolves a captured target against the current pagination.
func (r *ReaderPresenter) LinkPosition(link Link) history.Position {
	for i := r.FirstLineAtOffset(link.offset); i < len(r.Lines) && r.Lines[i].Offset == link.offset; i++ {
		line := r.Lines[i]
		if link.chapter && line.ChapterStart {
			return r.LinePosition(i)
		}
		// Collapsed preformatted whitespace can occupy several rows at the
		// same offset. Only the row containing the target projects its text.
		if line.Speech == nil {
			continue
		}
		for _, run := range *line.Speech {
			if run.Source.Start <= link.offset && link.offset < run.Source.End {
				return r.LinePosition(i)
			}
		}
	}
	return history.Position{Offset: link.offset}
}
