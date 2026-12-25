package exportui

import (
	"fmt"
	"strings"

	"ader/internal/tui/filepicker"
	"ader/internal/tui/libraryui"
	"ader/internal/tui/libraryui/registration"
	"ader/internal/tui/navigation"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
	"github.com/rivo/uniseg"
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
		{Key: 'b', Action: libraryui.ExportAddFavorite},
		{Key: 'B', Action: libraryui.ExportShowFavorites},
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
		picker := filepicker.FilePickerView[struct{}]{Picker: &p.picker, Covered: !p.picker.Active, Pane: Pane, Footer: " Ctrl+Enter/F2 Select  Enter Open  c Launch dir  h Home  Esc Close "}
		if p.Favorites != nil {
			picker.Footer = " Ctrl+Enter/F2 Select  b Favorite  B Favorites  Enter Open  Esc Close "
		}
		if w < 32 {
			picker.Footer = "F2 Select"
		}
		if p.loading {
			picker.Footer = " Loading…  Esc Cancel "
		}
		return picker.Draw(g, theme)
	}
	if p.op.exporter == nil {
		const title = "[Export]"
		footer := " Enter Select  Esc Cancel "
		columns := max(ui.PaneTextWidth(title), ui.PaneTextWidth(footer))
		for _, item := range p.menu.Items {
			columns = max(columns, ui.PaneTextWidth(item.Label)+2)
		}
		width, height := min(w, columns+2), min(h, len(p.menu.Items)+2)
		if width-2 < ui.PaneTextWidth(footer) {
			footer = "Enter Esc"
		}
		view, err := ui.DialogPane(g, Pane, title, footer,
			(w-width)/2, (h-height)/2, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor)
		if err != nil {
			return err
		}
		p.menu.Draw(view, ui.MenuLayout{Left: 1}, p.menu.Fit(height-2), theme.FocusColor)
		_, err = g.SetCurrentView(Pane)
		return err
	}
	if !formFits(w, h) {
		width := min(w, formMinWidth)
		view, err := ui.DialogPane(g, Pane, "[Export]", "Esc Cancel",
			(w-width)/2, (h-3)/2, width, 3, theme.FooterText, theme.FooterBackground, theme.FocusColor)
		if err != nil {
			return err
		}
		view.Editable = false
		message := fmt.Sprintf(" Enlarge to %dx%d", formMinWidth, formMinHeight)
		if len(message) > width-2 {
			message = fmt.Sprintf(" %dx%d", formMinWidth, formMinHeight)
		}
		fmt.Fprint(view, message)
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
		v.bindEditor(g, view)
		// The presenter ignores edits during confirmation. Keep its editor live
		// so a key queued immediately after n reaches the restored form.
		fmt.Fprint(view, " \n "+ui.PaneCells(ui.TruncatePaneText(p.op.filename(), width-4, "…")))
		_, err = g.SetCurrentView(Pane)
		return err
	}
	width, height := min(w, 75), formMinHeight
	footer := " Ctrl+Enter/F2 Save  Tab/Shift+Tab Move  Esc Cancel "
	if width < 54 {
		footer = "F2 Save"
	}
	title := "[Export " + p.op.exporter.Format().Name + "]"
	if p.diagnostic != "" && width < 32 {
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
	labelWidth := 15
	if width < 34 {
		labelWidth = 7
	}
	space := width - 3 - labelWidth
	folder := visibleFolder(ui.SanitizeText(p.op.directory), space)
	active := registration.LibraryInputBackground(theme.FooterText, theme.FooterBackground)
	quiet := theme.Background
	if quiet == active {
		quiet = theme.FooterBackground
	}
	fmt.Fprintln(view, " ")
	drawField(view, labelWidth, space, "Folder", folder, quiet)
	cursor := 0
	for i, field := range p.op.fields {
		label := string(field)
		if labelWidth == 7 && field == "Series Number" {
			label = "Number"
		}
		value := p.op.values[i]
		if i == 0 {
			value = p.op.filename()
		}
		value = ui.SanitizeText(value)
		background := quiet
		if i == p.focused {
			value, cursor = visibleField(value, min(len(value), p.caret), space)
			background = active
		} else {
			value = ui.TruncatePaneText(value, space, "…")
		}
		fmt.Fprintln(view, " ")
		drawField(view, labelWidth, space, label, value, background)
	}
	if p.diagnostic != "" {
		fmt.Fprintln(view, " ")
		fmt.Fprint(view, ui.PaneCells(ui.TruncatePaneText(ui.SanitizeText(p.diagnostic), width-2, "…")))
	}
	g.Cursor = p.save == nil
	v.bindEditor(g, view)
	return view.SetCursor(labelWidth+1+cursor, 3+2*p.focused)
}

func drawField(view *gocui.View, labelWidth, space int, label, value string, background gocui.Attribute) {
	padding := strings.Repeat(" ", space-ui.PaneTextWidth(value))
	fmt.Fprintf(view, " %-*s\x1b[48;5;%dm%s%s\x1b[0m\n", labelWidth, label, background-1, ui.PaneCells(value), padding)
}

func (v ExportView) bindEditor(g *gocui.Gui, view *gocui.View) {
	view.Editable = true
	view.Editor = gocui.EditorFunc(func(_ *gocui.View, key gocui.Key, ch rune, mod gocui.Modifier) {
		if key == gocui.KeySpace {
			ch = ' '
		}
		if mod == gocui.ModNone && ch != 0 {
			w, h := g.Size()
			v.Presenter.Input(libraryui.EditLibraryText, ch, w, h)
		}
	})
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

func visibleFolder(path string, width int) string {
	remaining := ui.PaneTextWidth(path)
	if remaining <= width {
		return path
	}
	width -= ui.PaneTextWidth("…")
	clusters := uniseg.NewGraphemes(path)
	for clusters.Next() {
		remaining -= ui.PaneTextWidth(clusters.Str())
		if remaining <= width {
			_, end := clusters.Positions()
			return "…" + path[end:]
		}
	}
	return "…"
}

func visibleField(value string, caret, width int) (string, int) {
	left := value[:caret]
	start := 0
	remaining := ui.PaneTextWidth(left)
	if remaining >= width {
		clusters := uniseg.NewGraphemes(left)
		for clusters.Next() {
			_, start = clusters.Positions()
			remaining -= ui.PaneTextWidth(clusters.Str())
			if remaining+ui.PaneTextWidth("…") < width {
				break
			}
		}
	}
	prefix := ""
	if start > 0 {
		prefix = "…"
	}
	visible := prefix + value[start:]
	return ui.TruncatePaneText(visible, width, "…"), ui.PaneTextWidth(prefix + left[start:])
}
