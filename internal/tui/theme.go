package tui

import "github.com/jroimartin/gocui"

// Padding measures the space inside a page border in terminal cells.
type Padding struct {
	Top, Bottom int
	Left, Right int
}

// fit keeps at least one text cell in each dimension.
func (p Padding) fit(width, height int) Padding {
	p.Left = min(max(0, p.Left), width-1)
	p.Right = min(max(0, p.Right), width-1-p.Left)
	p.Top = min(max(0, p.Top), height-1)
	p.Bottom = min(max(0, p.Bottom), height-1-p.Top)
	return p
}

type Alignment uint8

const (
	AlignLeft Alignment = iota
	AlignCenter
	AlignRight
	AlignJustify
)

type ParagraphStyle struct {
	Color     gocui.Attribute // ColorDefault inherits the page text color.
	Alignment Alignment
}

type TitleStyle struct {
	Indent    int // Cells from the aligned edge. Centered text uses the full width.
	Color     gocui.Attribute
	Alignment Alignment
}

func (s TitleStyle) edgeIndent(width int) int {
	if s.Alignment == AlignLeft || s.Alignment == AlignRight {
		return min(max(0, s.Indent), max(0, width-1))
	}
	return 0
}

type ChapterStyle struct {
	Color                  gocui.Attribute
	Uppercase              bool
	Alignment              Alignment
	Prefix, Suffix         string
	SpaceAbove, SpaceBelow int // Blank rows around the complete chapter title.
}

// ChaptersStyle sizes the dialog relative to one reader page.
type ChaptersStyle struct {
	WidthPercent, HeightPercent int
	Padding                     Padding
}

// Theme defines the appearance of the reader.
type Theme struct {
	Author, BookTitle TitleStyle
	Chapter           ChapterStyle
	Chapters          ChaptersStyle
	Paragraph         ParagraphStyle
	PagePadding       Padding
	ParagraphIndent   int // Terminal cells before the first line of a paragraph.
	ParagraphSpacing  int // Blank rows between paragraphs.
	ShowPageNumbers   bool
	PageNumberColor   gocui.Attribute
	Background        gocui.Attribute
	PageBackground    gocui.Attribute
	PageText          gocui.Attribute
	PageBorder        gocui.Attribute
	FocusColor        gocui.Attribute
	SubheadingColor   gocui.Attribute
	QuotationColor    gocui.Attribute
	FooterBackground  gocui.Attribute
	FooterText        gocui.Attribute // Also used for the footer border.
}

// Gruvbox medium contrast, approximated using the fixed xterm-256 palette.
// The title and chapter use the Markdown H1/H2 group; subheadings use H3.
type gruvboxPalette struct {
	bg0, bg1, bg3, fg1, fg3, gray, green, yellow, orange uint8
}

func xterm(index uint8) gocui.Attribute { return gocui.Attribute(index) + 1 }

func gruvbox(p gruvboxPalette) Theme {
	heading := xterm(p.green) | gocui.AttrBold
	return Theme{
		Chapters:  ChaptersStyle{WidthPercent: 90, HeightPercent: 90, Padding: Padding{Top: 1, Bottom: 1, Left: 1, Right: 1}},
		Author:    TitleStyle{Indent: 3, Alignment: AlignCenter, Color: xterm(p.fg3)},
		BookTitle: TitleStyle{Indent: 3, Alignment: AlignCenter, Color: heading},
		Chapter: ChapterStyle{Color: heading, Uppercase: true, Alignment: AlignCenter,
			Prefix: "--== ", Suffix: " ==--", SpaceAbove: 2, SpaceBelow: 1},
		Paragraph:        ParagraphStyle{Alignment: AlignJustify},
		ParagraphSpacing: 1, ParagraphIndent: 2,
		PagePadding:     Padding{Top: 1, Bottom: 1, Left: 1, Right: 1},
		ShowPageNumbers: true, PageNumberColor: xterm(p.gray),
		Background: xterm(p.bg0), PageBackground: xterm(p.bg0),
		PageText: xterm(p.fg1), PageBorder: xterm(p.bg3), FocusColor: xterm(p.orange),
		FooterBackground: xterm(p.bg1), FooterText: xterm(p.fg3),
		SubheadingColor: xterm(p.yellow) | gocui.AttrBold, QuotationColor: xterm(p.gray),
	}
}

var themes = [...]Theme{
	gruvbox(gruvboxPalette{bg0: 235, bg1: 237, bg3: 241, fg1: 223, fg3: 144, gray: 245, green: 142, yellow: 214, orange: 208}),
	gruvbox(gruvboxPalette{bg0: 229, bg1: 223, bg3: 144, fg1: 237, fg3: 241, gray: 243, green: 100, yellow: 136, orange: 130}),
}
