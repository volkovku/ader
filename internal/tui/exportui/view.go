package exportui

import (
	"fmt"
	"strings"

	"ader/internal/tui/filepicker"
	"ader/internal/tui/libraryui"
	"ader/internal/tui/navigation"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
)

type ExportView struct {
	navigation.View
	Presenter *ExportPresenter
}

func (v ExportView) Bind(bind ui.Bind, input func(*gocui.Gui, libraryui.LibraryAction) error) error {
	if err := ui.BindMenu(bind, Pane, input, ui.MenuActions[libraryui.LibraryAction]{
		Previous: libraryui.PreviousLibraryResult, Next: libraryui.NextLibraryResult,
		Choose: libraryui.SelectLibraryResult, Dismiss: libraryui.DismissLibrary,
	}); err != nil {
		return err
	}
	return ui.BindActions(bind, Pane, input, []ui.KeyAction[libraryui.LibraryAction]{
		{Key: gocui.KeyF2, Action: libraryui.SaveLibraryExport},
		{Key: gocui.KeyCtrlEnter, Action: libraryui.SaveLibraryExport},
		{Key: gocui.KeyTab, Action: libraryui.NextLibraryTab},
		{Key: gocui.KeyArrowLeft, Action: libraryui.ExportLeft},
		{Key: gocui.KeyArrowRight, Action: libraryui.ExportRight},
		{Key: gocui.KeyHome, Action: libraryui.ExportStart},
		{Key: gocui.KeyEnd, Action: libraryui.ExportEnd},
		{Key: gocui.KeyDelete, Action: libraryui.ExportDelete},
		{Key: gocui.KeyBacktab, Action: libraryui.PreviousLibraryTab},
		{Key: gocui.KeyPgup, Action: libraryui.ExportPreviousPage},
		{Key: gocui.KeyPgdn, Action: libraryui.ExportNextPage},
		{Key: gocui.KeyBackspace, Action: libraryui.ExportParent},
		{Key: gocui.KeyBackspace2, Action: libraryui.ExportParent},
		{Key: 'c', Action: libraryui.ExportLaunch},
		{Key: 'h', Action: libraryui.ExportHome},
		{Key: 'y', Action: libraryui.ExportReplace},
		{Key: 'n', Action: libraryui.ExportEdit},
	})
}

func (v ExportView) Draw(g *gocui.Gui, theme ui.Theme) error {
	p := v.Presenter
	g.Cursor = false
	w, h := g.Size()
	if w < libraryui.LibraryScreenMinWidth || h < libraryui.LibraryScreenMinHeight {
		return nil
	}
	if p.op.exporter != nil && p.op.document.Book == nil {
		picker := filepicker.FilePickerView[struct{}]{Picker: &p.picker, Pane: Pane, Footer: " Ctrl+Enter/F2 Select  Enter Open  c Launch dir  h Home  Esc Close "}
		if w < 32 {
			picker.Footer = "F2 Select"
		}
		if p.loading {
			picker.Footer = " Loading…  Esc Cancel "
		}
		return picker.Draw(g, theme)
	}
	if p.op.exporter == nil {
		width, height := min(w, 32), len(p.menu.Items)+2
		footer := " Enter Select  Esc Cancel "
		if width < 28 {
			footer = "Enter Esc"
		}
		view, err := ui.DialogPane(g, Pane, "[Export]", footer,
			(w-width)/2, (h-height)/2, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor)
		if err != nil {
			return err
		}
		p.menu.Draw(view, ui.MenuLayout{Left: 1}, p.menu.Fit(height-2), theme.FocusColor)
		_, err = g.SetCurrentView(Pane)
		return err
	}
	if p.replace != nil {
		width := min(w, 54)
		title, footer := "[Replace file?]", " y Replace  n Edit  Esc Cancel "
		if width < 34 {
			title, footer = "[Replace?]", "y n Esc"
		}
		view, err := ui.DialogPane(g, Pane, title, footer, (w-width)/2, (h-5)/2, width, 5, theme.FooterText, theme.FooterBackground, theme.FocusColor)
		if err != nil {
			return err
		}
		// The presenter ignores edits during confirmation. Keep its editor live
		// so a key queued immediately after n reaches the restored form.
		fmt.Fprint(view, " \n "+ui.PaneCells(ui.TruncatePaneText(p.op.filename(), width-4, "…")))
		_, err = g.SetCurrentView(Pane)
		return err
	}
	width, height := min(w, 60), min(h, len(p.op.fields)+4)
	footer := " Ctrl+Enter/F2 Save  Tab/Shift+Tab Move  Esc Cancel "
	if width < 54 {
		footer = "F2 Save"
	}
	title := "[Export " + p.op.exporter.Format().Name + "]"
	if width < 24 {
		title = "[" + p.op.exporter.Format().Name + "]"
	}
	if p.diagnostic != "" && (height == len(p.op.fields)+2 || width < 32) {
		title = compactError(p.diagnostic)
	}
	view, err := ui.DialogPane(g, Pane, title, footer,
		(w-width)/2, (h-height)/2, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	if _, err := g.SetCurrentView(Pane); err != nil {
		return err
	}
	start := 0
	if height > len(p.op.fields)+2 && (p.diagnostic == "" || height > len(p.op.fields)+3) {
		start = 1
		fmt.Fprintln(view, " ")
	}
	labelWidth := 15
	if width < 26 {
		labelWidth = 2
	}
	cursor := 0
	for i, field := range p.op.fields {
		label := string(field)
		if labelWidth == 2 {
			label = string(label[0])
			if field == "Series Number" {
				label = "#"
			}
		}
		prefix := " " + label + strings.Repeat(" ", labelWidth-len(label))
		value := p.op.values[i]
		if i == 0 {
			value = p.op.filename()
		}
		value = ui.SanitizeText(value)
		space := width - 2 - len(prefix)
		if i == p.focused {
			value, cursor = visibleField(value, min(len(value), p.caret), space)
		} else {
			value = ui.TruncatePaneText(value, space, "…")
		}
		if i == p.focused {
			prefix = ui.AnsiText(prefix, theme.FooterText|gocui.AttrReverse)
		}
		fmt.Fprintln(view, prefix+ui.PaneCells(value))
	}
	if p.diagnostic != "" && height > len(p.op.fields)+2 {
		fmt.Fprint(view, ui.PaneCells(ui.TruncatePaneText(ui.SanitizeText(p.diagnostic), width-2, "…")))
	}
	g.Cursor = p.save == nil
	view.Editable = true
	view.Editor = gocui.EditorFunc(func(_ *gocui.View, key gocui.Key, ch rune, mod gocui.Modifier) {
		if key == gocui.KeySpace {
			ch = ' '
		}
		if mod == gocui.ModNone && ch != 0 {
			p.Input(libraryui.EditLibraryText, ch, h)
		}
	})
	return view.SetCursor(labelWidth+1+cursor, start+p.focused)
}

func compactError(message string) string {
	switch {
	case strings.Contains(message, "filename"), strings.Contains(message, "source"):
		return "[Bad File]"
	case strings.Contains(message, "title"):
		return "[Title?]"
	case strings.Contains(message, "author"):
		return "[Author?]"
	case strings.Contains(message, "number"), strings.Contains(message, "position"):
		return "[Number?]"
	case strings.Contains(message, "series"):
		return "[Series?]"
	default:
		return "[Save err]"
	}
}
