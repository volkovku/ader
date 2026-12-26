package ui

import (
	"slices"

	"github.com/jroimartin/gocui"
)

// Padding measures the space inside a page border in terminal cells.
type Padding struct {
	Top, Bottom int
	Left, Right int
}

// fit keeps at least one text cell in each dimension.
func (p Padding) Fit(width, height int) Padding {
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

func (s TitleStyle) EdgeIndent(width int) int {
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

// Theme defines the appearance of the reader.
type Theme struct {
	ID, Name           string
	Author, BookTitle  TitleStyle
	Chapter            ChapterStyle
	ChapterListPadding Padding
	Paragraph          ParagraphStyle
	PagePadding        Padding
	ParagraphIndent    int // Terminal cells before the first line of a paragraph.
	ParagraphSpacing   int // Blank rows between paragraphs.
	ShowPageNumbers    bool
	PageNumberColor    gocui.Attribute
	Background         gocui.Attribute
	PageBackground     gocui.Attribute
	PageText           gocui.Attribute
	PageBorder         gocui.Attribute
	FocusColor         gocui.Attribute
	SubheadingColor    gocui.Attribute
	QuotationColor     gocui.Attribute
	FooterBackground   gocui.Attribute
	FooterText         gocui.Attribute
}

// themePalette contains zero-based xterm-256 indices for the reader's color roles.
type themePalette struct {
	background, panel, border  uint8
	text, secondary, muted     uint8
	heading, subheading, focus uint8
}

func Xterm(index uint8) gocui.Attribute { return gocui.Attribute(index) + 1 }

// LinkColor keeps the blue label legible on both light and dark pages.
func (t Theme) LinkColor() gocui.Attribute {
	if t.PageBackground > 0 && t.PageBackground <= 256 {
		bg := XtermPalette[t.PageBackground-1]
		luma := (299*bg[0] + 587*bg[1] + 114*bg[2]) / 1000
		if luma >= 128 {
			return Xterm(25)
		}
	}
	return Xterm(75)
}

func makeTheme(id, name string, p themePalette) Theme {
	heading := Xterm(p.heading) | gocui.AttrBold
	return Theme{
		ID:                 id,
		Name:               name,
		ChapterListPadding: Padding{Top: 1, Bottom: 1, Left: 1, Right: 1},
		Author:             TitleStyle{Indent: 3, Alignment: AlignCenter, Color: Xterm(p.secondary)},
		BookTitle:          TitleStyle{Indent: 3, Alignment: AlignCenter, Color: heading},
		Chapter: ChapterStyle{Color: heading, Uppercase: true, Alignment: AlignCenter,
			Prefix: "--== ", Suffix: " ==--", SpaceAbove: 2, SpaceBelow: 1},
		Paragraph:        ParagraphStyle{Alignment: AlignJustify},
		ParagraphSpacing: 1, ParagraphIndent: 2,
		PagePadding:     Padding{Top: 1, Bottom: 1, Left: 1, Right: 1},
		ShowPageNumbers: true, PageNumberColor: Xterm(p.muted),
		Background: Xterm(p.background), PageBackground: Xterm(p.background),
		PageText: Xterm(p.text), PageBorder: Xterm(p.border), FocusColor: Xterm(p.focus),
		FooterBackground: Xterm(p.panel), FooterText: Xterm(p.secondary),
		SubheadingColor: Xterm(p.subheading) | gocui.AttrBold, QuotationColor: Xterm(p.muted),
	}
}

const DefaultThemeID = "gruvbox-dark"

// Keep the presets ordered by their display names for the picker.
var Themes = [...]Theme{
	makeTheme("catppuccin-frappe", "Catppuccin Frappé", themePalette{
		background: 237, panel: 239, border: 60, text: 189, secondary: 146, muted: 109,
		heading: 182, subheading: 111, focus: 216,
	}),
	makeTheme("catppuccin-latte", "Catppuccin Latte", themePalette{
		background: 255, panel: 254, border: 249, text: 240, secondary: 60, muted: 102,
		heading: 99, subheading: 27, focus: 202,
	}),
	makeTheme("catppuccin-macchiato", "Catppuccin Macchiato", themePalette{
		background: 236, panel: 238, border: 60, text: 189, secondary: 146, muted: 103,
		heading: 183, subheading: 111, focus: 216,
	}),
	makeTheme("catppuccin-mocha", "Catppuccin Mocha", themePalette{
		background: 234, panel: 237, border: 241, text: 189, secondary: 146, muted: 103,
		heading: 183, subheading: 111, focus: 216,
	}),
	makeTheme("cyberdream", "Cyberdream", themePalette{
		background: 234, panel: 235, border: 238, text: 231, secondary: 87, muted: 102,
		heading: 83, subheading: 75, focus: 207,
	}),
	makeTheme("darcula", "Darcula", themePalette{
		background: 237, panel: 238, border: 239, text: 252, secondary: 250, muted: 244,
		heading: 221, subheading: 107, focus: 173,
	}),
	makeTheme("everforest", "Everforest", themePalette{
		background: 236, panel: 238, border: 59, text: 187, secondary: 247, muted: 245,
		heading: 144, subheading: 109, focus: 174,
	}),
	makeTheme(DefaultThemeID, "Gruvbox Dark", themePalette{
		background: 235, panel: 237, border: 241, text: 223, secondary: 144, muted: 245,
		heading: 142, subheading: 214, focus: 208,
	}),
	makeTheme("gruvbox-light", "Gruvbox Light", themePalette{
		background: 229, panel: 223, border: 144, text: 237, secondary: 241, muted: 243,
		heading: 100, subheading: 136, focus: 130,
	}),
	makeTheme("kanagawa-wave", "Kanagawa Wave", themePalette{
		background: 235, panel: 236, border: 59, text: 187, secondary: 180, muted: 242,
		heading: 110, subheading: 107, focus: 215,
	}),
	makeTheme("moonfly", "Moonfly", themePalette{
		background: 232, panel: 234, border: 238, text: 250, secondary: 251, muted: 244,
		heading: 111, subheading: 116, focus: 141,
	}),
	makeTheme("nightfox", "Nightfox", themePalette{
		background: 235, panel: 234, border: 239, text: 252, secondary: 145, muted: 66,
		heading: 74, subheading: 80, focus: 215,
	}),
	makeTheme("nord", "Nord", themePalette{
		background: 237, panel: 238, border: 240, text: 254, secondary: 109, muted: 66,
		heading: 110, subheading: 109, focus: 186,
	}),
	makeTheme("nordic", "Nordic", themePalette{
		background: 235, panel: 234, border: 240, text: 251, secondary: 109, muted: 66,
		heading: 109, subheading: 144, focus: 139,
	}),
	makeTheme("one-dark", "One Dark", themePalette{
		background: 236, panel: 237, border: 238, text: 249, secondary: 245, muted: 243,
		heading: 75, subheading: 176, focus: 180,
	}),
	makeTheme("rose-pine", "Rosé Pine", themePalette{
		background: 234, panel: 235, border: 240, text: 189, secondary: 103, muted: 60,
		heading: 181, subheading: 152, focus: 182,
	}),
	makeTheme("tokyo-night", "Tokyo Night", themePalette{
		background: 234, panel: 233, border: 239, text: 153, secondary: 146, muted: 67,
		heading: 141, subheading: 117, focus: 111,
	}),
}

func ThemeIndexForID(id string) int {
	return slices.IndexFunc(Themes[:], func(theme Theme) bool { return theme.ID == id })
}
