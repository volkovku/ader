package tui

import (
	"ader/internal/tui/reader"
	"ader/internal/tui/ui"
)

type Reader = reader.ReaderPresenter
type ImagePlacement = reader.ImagePlacement
type TerminalGraphics = reader.TerminalGraphics
type Theme = ui.Theme

var OpenGraphicsTTY = reader.OpenGraphicsTTY

var Themes = ui.Themes
var ThemeIndexForID = ui.ThemeIndexForID

const DefaultThemeID = ui.DefaultThemeID

var PaneCells = ui.PaneCells

type SelectionAction = reader.SelectionAction
type SelectionState = reader.SelectionState

const (
	StartSelection          = reader.StartSelection
	EndSelection            = reader.EndSelection
	SelectionLeft           = reader.SelectionLeft
	SelectionRight          = reader.SelectionRight
	SelectionUp             = reader.SelectionUp
	SelectionDown           = reader.SelectionDown
	SelectionWordLeft       = reader.SelectionWordLeft
	SelectionWordRight      = reader.SelectionWordRight
	SelectionParagraphStart = reader.SelectionParagraphStart
	SelectionParagraphEnd   = reader.SelectionParagraphEnd
	SelectionLineStart      = reader.SelectionLineStart
	SelectionLineEnd        = reader.SelectionLineEnd
	ToggleSelectionShift    = reader.ToggleSelectionShift
)
