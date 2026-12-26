package reader

import (
	"bytes"
	"fmt"
	"image"
	"strconv"
	"strings"

	"ader/internal/history"
	"ader/internal/tts"
	"ader/internal/tui/navigation"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
)

// Presentation carries display effects that are supplied by other features.
type Presentation struct {
	Link        history.Bookmark
	PreviewPage int
	Match       history.Bookmark
	// Matches returns the ordered source ranges intersecting [start, end).
	Matches      func(start, end int) []history.Bookmark
	HideArt      bool
	SpeechActive bool
	Speech       tts.Span
	SpeechStyle  gocui.Attribute
}

// ReaderView owns the terminal rendering and image cache for the reader.
type ReaderView struct {
	navigation.View
	Graphics      *TerminalGraphics
	imageRevision uint64
	imageArt      map[PageImage][]string
}

// Draw lays out the reader's panes and returns image placements for the flush.
func (view *ReaderView) Draw(g *gocui.Gui, r *ReaderPresenter, w, h int, theme ui.Theme, presentation Presentation) ([]ImagePlacement, error) {
	var placements []ImagePlacement
	pages, pageHeight, _ := r.ReadingViewport(w, h)
	firstPage := r.CurrentPage
	if presentation.PreviewPage > 0 {
		firstPage = presentation.PreviewPage
	}
	for i, name := range ReadingPageViews {
		if i >= pages {
			for _, view := range []string{name, name + "-frame", name + "-number"} {
				if err := g.DeleteView(view); err != nil && err != gocui.ErrUnknownView {
					return nil, err
				}
			}
			continue
		}
		x, width, left, right, top, bottom, showNumber := r.PageGeometry(w, pages, i, pageHeight, theme)
		if err := drawPageFrame(g, name+"-frame", x, width, pageHeight, theme); err != nil {
			return nil, err
		}
		v, err := g.SetView(name, left, top, right, bottom)
		if err != nil && err != gocui.ErrUnknownView {
			return nil, err
		}
		v.Frame = false
		v.FgColor, v.BgColor = theme.PageText, theme.PageBackground
		page := firstPage + i
		if r.Loaded {
			textWidth, _ := v.Size()
			v.Clear()
			text := view.PageText(r, page, textWidth, presentation)
			if strings.HasPrefix(text, "\n") {
				// gocui needs an initial cell to retain the first blank row.
				fmt.Fprint(v, " ")
			}
			fmt.Fprint(v, text)
			if view.Graphics != nil {
				placements = r.PageImages(placements, page, left+1, top+1, textWidth)
			}
		} else if i == 0 && err == gocui.ErrUnknownView {
			fmt.Fprint(v, "No book open")
		}
		numberView := name + "-number"
		if !showNumber || page > r.TotalPages {
			if err := g.DeleteView(numberView); err != nil && err != gocui.ErrUnknownView {
				return nil, err
			}
			continue
		}
		number, err := g.SetView(numberView, left, pageHeight-3, right, pageHeight-1)
		if err != nil && err != gocui.ErrUnknownView {
			return nil, err
		}
		number.Frame = false
		number.FgColor, number.BgColor = theme.PageNumberColor, theme.PageBackground
		number.Clear()
		numberWidth, _ := number.Size()
		label := strconv.Itoa(page)
		if len(label) <= numberWidth {
			if pages == 1 || i == 1 {
				fmt.Fprintf(number, "%*s", numberWidth, label)
			} else {
				fmt.Fprint(number, label)
			}
		}
	}

	if err := view.DrawTextCaret(g, r); err != nil {
		return nil, err
	}
	return placements, nil
}

func (r *ReaderPresenter) pageRowColor(row Line) gocui.Attribute {
	switch {
	case row.TitleRole != OrdinaryText:
		return r.TitleStyle(row.TitleRole).Color
	case row.Chapter:
		return r.ChapterStyle.Color
	case row.Separator:
		return r.PageTheme.QuotationColor
	case row.Subheading:
		return r.PageTheme.SubheadingColor
	case row.Quotation:
		return r.PageTheme.QuotationColor
	case row.Paragraph:
		return r.ParagraphStyle.Color
	default:
		return gocui.ColorDefault
	}
}

func (v *ReaderView) PageText(r *ReaderPresenter, page, width int, presentation Presentation) string {
	readingRows := r.ReadingRows(page, width)
	if len(readingRows) == 0 {
		return ""
	}
	var rows []string
	first := r.PageStarts[page-1]
	visible := r.visibleMatches(page, presentation)
	var muted, linkForeground gocui.Attribute
	if len(visible) > 0 {
		muted = ui.InputBackground(r.PageTheme.PageText, r.PageTheme.PageBackground)
	}
	showArt := v.Graphics == nil && !presentation.HideArt
	for i := 0; i < len(readingRows); i++ {
		line := r.Lines[first+i]
		if showArt && line.Image.Rows > 0 {
			art := v.renderImageArt(r, line.Image)
			if len(art) > 0 {
				margin := strings.Repeat(" ", (width-line.Image.Cols)/2)
				for _, row := range art {
					rows = append(rows, margin+row)
				}
				i += len(art) - 1
				continue
			}
		}
		text, color := readingRows[i], r.pageRowColor(line)
		var highlights []TextStyle
		if presentation.SpeechActive {
			style := presentation.SpeechStyle
			if style == 0 {
				style = gocui.AttrReverse
			}
			highlights = line.SpeechStyles(presentation.Speech, style)
		}
		start, end := 0, 0
		if r.Selecting() {
			start, end = r.SelectionSpan(first + i)
		}
		var match []TextStyle
		if presentation.PreviewPage > 0 {
			match = r.bookmarkStyles(line, []history.Bookmark{presentation.Match})
		}
		secondary := r.bookmarkStyles(line, visible)
		if presentation.Link.End > presentation.Link.Start {
			secondary = line.SpeechStyles(tts.Span{Start: presentation.Link.Start, End: presentation.Link.End}, gocui.AttrUnderline)
			muted = r.PageTheme.LinkColor()
			linkForeground = r.PageTheme.PageBackground
		}
		text = styledLine(text, line, color, r.PageTheme.PageText, highlights, start, end, lineMarks{
			linkForeground: linkForeground,
			match:          match, secondary: secondary, muted: muted,
			bookmarks: r.bookmarkStyles(line, r.bookmarks), focus: r.PageTheme.FocusColor,
			links: r.linkStyles(line),
		})
		rows = append(rows, ui.PaneCells(text))
	}
	return strings.Join(rows, "\n")
}
func (v *ReaderView) renderImageArt(r *ReaderPresenter, placement PageImage) []string {
	if v.imageRevision != r.ImageRevision {
		v.imageRevision = r.ImageRevision
		v.imageArt = nil
	}
	if rows, ok := v.imageArt[placement]; ok {
		return rows
	}
	var rows []string
	pixels, _, err := image.Decode(bytes.NewReader(r.Images[placement.ID].Data))
	if err == nil {
		bg := ui.XtermPalette[max(0, int(r.PageTheme.PageBackground)-1)]
		rows = ImageArtRows(pixels, placement.Cols, placement.Rows, bg)
	}
	if v.imageArt == nil {
		v.imageArt = make(map[PageImage][]string)
	}
	v.imageArt[placement] = rows
	return rows
}
func (r *ReaderPresenter) PageImages(placements []ImagePlacement, page, x, y, width int) []ImagePlacement {
	if page >= 1 && page <= r.TotalPages {
		for i, row := range r.Lines[r.PageStarts[page-1]:r.PageStarts[page]] {
			if row.Image.Rows != 0 {
				placements = append(placements, ImagePlacement{row.Image, x + (width-row.Image.Cols)/2, y + i})
			}
		}
	}
	return placements
}
func drawPageFrame(g *gocui.Gui, name string, x, width, height int, theme ui.Theme) error {
	v, err := g.SetView(name, x-1, -1, x+width, height)
	if err != nil && err != gocui.ErrUnknownView {
		return err
	}
	v.Frame = false
	v.FgColor, v.BgColor = theme.PageBorder, theme.PageBackground
	v.Clear()
	edge := strings.Repeat("─", width-2)
	middle := "│" + strings.Repeat(" ", width-2) + "│\n"
	fmt.Fprintf(v, "╭%s╮\n%s╰%s╯", edge, strings.Repeat(middle, height-2), edge)
	return nil
}

// Focus restores the reader or selection caret when the reader becomes active.
func (view *ReaderView) Focus(g *gocui.Gui, r *ReaderPresenter) error {
	if r.active && r.Selecting() {
		return view.DrawTextCaret(g, r)
	}
	g.Cursor = false
	_, err := g.SetCurrentView("status")
	if err == gocui.ErrUnknownView {
		return nil
	}
	return err
}
