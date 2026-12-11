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

var defaultTitleStyle = TitleStyle{Indent: 3, Color: gocui.ColorYellow, Alignment: AlignCenter}

type ChapterStyle struct {
	Color                  gocui.Attribute
	Uppercase              bool
	Alignment              Alignment
	Prefix, Suffix         string
	SpaceAbove, SpaceBelow int // Blank rows around the complete chapter title.
}

var defaultChapterStyle = ChapterStyle{
	Color: gocui.ColorYellow, Uppercase: true, Alignment: AlignCenter,
	Prefix: "--== ", Suffix: " ==--",
	SpaceAbove: 2, SpaceBelow: 1,
}

// Theme defines the appearance of the reader.
type Theme struct {
	Author, BookTitle TitleStyle
	Chapter           ChapterStyle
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
	FooterBackground  gocui.Attribute
	FooterText        gocui.Attribute // Also used for the footer border.
}

// The 256-color palette uses one-based color attributes in gocui.
const darkGray gocui.Attribute = 1 + 240 // #585858

// The reader starts with the first theme and cycles through the rest with t.
var themes = [...]Theme{
	{
		Author: defaultTitleStyle, BookTitle: defaultTitleStyle,
		Chapter:         defaultChapterStyle,
		Paragraph:       ParagraphStyle{Alignment: AlignJustify},
		ShowPageNumbers: true, PageNumberColor: darkGray,
		ParagraphSpacing: 1,
		ParagraphIndent:  2,
		PagePadding:      Padding{Top: 1, Bottom: 1, Left: 1, Right: 1},
		Background:       gocui.ColorBlack, PageBackground: gocui.ColorBlack,
		PageText: gocui.ColorWhite, PageBorder: gocui.ColorWhite,
		FooterBackground: gocui.ColorBlack, FooterText: gocui.ColorWhite,
	},
	{
		Author: defaultTitleStyle, BookTitle: defaultTitleStyle,
		Chapter:         defaultChapterStyle,
		Paragraph:       ParagraphStyle{Alignment: AlignJustify},
		ShowPageNumbers: true, PageNumberColor: darkGray,
		ParagraphSpacing: 1,
		ParagraphIndent:  2,
		PagePadding:      Padding{Top: 1, Bottom: 1, Left: 1, Right: 1},
		Background:       gocui.ColorWhite, PageBackground: gocui.ColorWhite,
		PageText: gocui.ColorBlack, PageBorder: gocui.ColorBlack,
		FooterBackground: gocui.ColorWhite, FooterText: gocui.ColorBlack,
	},
}
