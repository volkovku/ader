package libraryui

import (
	"ader/internal/library"
	"ader/internal/tui/bookdialog"
	"ader/internal/tui/libraryui/registration"
	"ader/internal/tui/navigation"
	"ader/internal/tui/ui"
	"fmt"
	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
	"strings"
	"unicode/utf8"
)

type LibrarySearchView struct {
	Presenter *LibrarySearchPresenter
	navigation.View
}

func LibraryScreenRect(w, h int) (x, y, width, height int, ok bool) {
	if w < LibraryScreenMinWidth || h < LibraryScreenMinHeight {
		return 0, 0, 0, 0, false
	}
	width = min(w, max(LibraryScreenMinWidth, w*3/4))
	height = min(h, max(LibraryScreenMinHeight, h*3/4))
	return (w - width) / 2, (h - height) / 2, width, height, true
}

func (v LibrarySearchView) Draw(g *gocui.Gui, theme ui.Theme, s *LibrarySearchPresenter, edit func(gocui.Key, rune, *gocui.Gui)) error {
	if v.Presenter != nil {
		s = v.Presenter
	}
	if s == nil || g == nil {
		return nil
	}
	w, h := g.Size()
	x, y, width, height, ok := LibraryScreenRect(w, h)
	if !ok {
		return nil
	}
	if err := v.DrawSearchPane(g, theme, s, x, y, width, edit); err != nil {
		return err
	}
	if err := DrawLibraryResultsPane(g, theme, s, x, y+3, width, height-3); err != nil {
		return err
	}
	if s.BookMenu != nil {
		return (LibraryBookMenuView{}).Draw(g, theme, s)
	}
	if s.SortMenu == nil {
		if _, err := g.SetCurrentView(LibrarySearchPane); err != nil {
			return err
		}
		g.Cursor = !s.ResultsFocused
	} else {
		g.Cursor = false
	}
	s.ScheduleResultScroll(LibraryEnqueue(g))
	return nil
}

func (v LibrarySearchView) DrawSearchPane(g *gocui.Gui, theme ui.Theme, s *LibrarySearchPresenter, x, y, width int, edit func(gocui.Key, rune, *gocui.Gui)) error {
	frameName := LibrarySearchPane + "-frame"
	frame, err := g.SetView(frameName, x-1, y-1, x+width, y+3)
	if err != nil && err != gocui.ErrUnknownView {
		return err
	}
	frame.Frame = false
	frame.ClipWideUnderlay = true
	frame.FgColor, frame.BgColor = theme.FocusColor, theme.FooterBackground
	frame.Clear()
	inner := max(0, width-2)
	top := LibrarySearchBorder(width, s.Mode, s.Entry, theme.FocusColor, s.Group)
	middle := "│" + strings.Repeat(" ", inner) + "│"
	bottom := "╰" + strings.Repeat("─", inner) + "╯"
	fmt.Fprint(frame, top+"\n"+middle+"\n"+bottom)
	if _, err := g.SetViewOnTop(frameName); err != nil {
		return err
	}

	view, err := g.SetView(LibrarySearchPane, x, y, x+width-1, y+2)
	if err != nil && err != gocui.ErrUnknownView {
		return err
	}
	view.Frame = false
	view.FgColor, view.BgColor = theme.FooterText, theme.FooterBackground
	view.Editable = edit != nil
	view.Editor = gocui.EditorFunc(func(_ *gocui.View, key gocui.Key, ch rune, _ gocui.Modifier) {
		if edit != nil {
			edit(key, ch, g)
		}
	})
	view.Clear()
	DrawLibrarySearchLine(view, s)
	_, err = g.SetViewOnTop(LibrarySearchPane)
	return err
}

func LibrarySearchBorder(width int, mode LibrarySearchMode, entry library.RegistryEntry, highlight gocui.Attribute, group *LibraryGroupPresenter) string {
	inner := max(0, width-2)
	var border strings.Builder
	border.WriteRune('╭')
	total := 0
	if group != nil {
		prefix := "Author: "
		if group.Scope == library.BookScopeSeries {
			prefix = "Series: "
		}
		label := "[" + prefix + registration.LibraryDisplayText(bookdialog.DisplayOpenText(group.Name)) + "]"
		if runewidth.StringWidth(label) > inner {
			label = runewidth.Truncate(label, inner, "")
		}
		total = runewidth.StringWidth(label)
		border.WriteString(bookdialog.HighlightOpenRow(ui.PaneCells(label), highlight))
	} else {
		var labels [LibrarySearchModeCount]string
		total = len(labels) - 1
		for value := LibrarySearchMode(0); value < LibrarySearchModeCount; value++ {
			label := "[" + LibrarySearchModeName(value) + "]"
			labels[value] = label
			total += runewidth.StringWidth(label)
		}
		if mode < 0 || mode >= LibrarySearchModeCount {
			mode = LibrarySearchAll
		}
		if total <= inner {
			for value, label := range labels {
				if value > 0 {
					border.WriteByte(' ')
				}
				if LibrarySearchMode(value) == mode {
					border.WriteString(bookdialog.HighlightOpenRow(label, highlight))
				} else {
					border.WriteString(label)
				}
			}
		} else {
			active := runewidth.Truncate(labels[mode], inner, "")
			border.WriteString(bookdialog.HighlightOpenRow(active, highlight))
			total = runewidth.StringWidth(active)
		}
	}
	room := inner - total
	right := ""
	if room >= 4 {
		name := registration.LibraryDisplayText(bookdialog.LibraryLabel(entry))
		right = "[" + runewidth.Truncate(name, room-3, "…") + "]"
	}
	border.WriteString(strings.Repeat("─", room-runewidth.StringWidth(right)))
	border.WriteString(ui.PaneCells(right))
	border.WriteRune('╮')
	return border.String()
}

func DrawLibrarySearchLine(view *gocui.View, s *LibrarySearchPresenter) {
	columns, rows := view.Size()
	if columns <= 0 || rows <= 0 {
		return
	}
	const fullPrefix = " Search: "
	prefix := fullPrefix
	if columns-runewidth.StringWidth(prefix) < 3 {
		room := columns - 5
		label := ""
		if room > 0 {
			label = runewidth.Truncate("Find:", room, "")
		}
		if label != "" {
			prefix = " " + label + " "
		} else {
			prefix = " "
		}
		if runewidth.StringWidth(prefix) > columns {
			prefix = runewidth.Truncate(prefix, columns, "")
		}
	}
	prefixWidth := runewidth.StringWidth(prefix)
	fieldWidth := max(0, columns-prefixWidth)
	visible, cells := registration.LibraryNameLine(s.Query, max(0, fieldWidth-1))
	field := ui.PaneCells(visible) + strings.Repeat(" ", max(0, fieldWidth-cells))
	background := registration.LibraryInputBackground(view.FgColor, view.BgColor) - 1
	fmt.Fprintf(view, "%s\x1b[48;5;%dm%s\x1b[0m", prefix, background, field)
	x := prefixWidth + cells
	x = max(0, min(x, columns-1))
	if !s.ResultsFocused && s.SortMenu == nil && s.BookMenu == nil {
		_ = view.SetCursor(x, 0)
	}
}

func LibraryResultsTitle(s *LibrarySearchPresenter, cells int) string {
	title := "[" + s.Mode.SectionTitle() + "]"
	if s.Group != nil {
		title = "[Books: " + registration.LibraryDisplayText(bookdialog.DisplayOpenText(s.Group.Name)) + "]"
	}
	prefix := ""
	suffix := ""
	status := s.Results.Status
	if status.SkippedINPXFiles > 0 || status.SkippedINPXRows > 0 {
		prefix = "[!] "
		suffix = fmt.Sprintf(" INPX: %d files, %d rows skipped", status.SkippedINPXFiles, status.SkippedINPXRows)
	}
	extra := ""
	if s.Group == nil && (s.Mode == LibrarySearchAuthors || s.Mode == LibrarySearchSeries) {
		if LibraryResultsCapped(s) {
			extra = fmt.Sprintf(" Limit: %d", library.SearchResultLimit)
		}
	} else if len(s.Results.Books) > 0 && !s.Pending && s.Loading == nil && s.IndexErr == nil && s.Results.Err == nil {
		extra = fmt.Sprintf(" %d", s.Results.Total)
		if s.Results.Total > len(s.Results.Books) {
			extra += fmt.Sprintf(" · %d shown", len(s.Results.Books))
		}
	}
	if extra != "" && runewidth.StringWidth(prefix+title+extra+suffix) > cells {
		extra = ""
	}
	return prefix + title + extra + suffix
}

func LibraryResultsCapped(s *LibrarySearchPresenter) bool {
	if s.Group != nil || s.Pending || s.Loading != nil || s.IndexErr != nil || s.Results.Err != nil {
		return false
	}
	if s.Mode == LibrarySearchAuthors || s.Mode == LibrarySearchSeries {
		return len(s.Results.Names) >= library.SearchResultLimit
	}
	return len(s.Results.Books) >= library.SearchResultLimit
}

func LibraryResultsFooter(s *LibrarySearchPresenter) string {
	if s.Group != nil {
		if s.ResultsFocused {
			if s.ResultCount() > 0 {
				return " s Sort  Up/Down  Esc  Enter "
			}
			return " Up/Down  Esc  Enter "
		}
		if s.ResultCount() > 0 {
			return " Down List  Up/Down  Esc  Enter "
		}
		return " Esc  Enter "
	}
	if s.Mode == LibrarySearchAuthors || s.Mode == LibrarySearchSeries {
		return " Tab/Shift+Tab  Up/Down  Esc  Enter "
	}
	if s.ResultsFocused {
		if s.ResultCount() > 0 {
			return " s Sort  Up/Down  Tab/Shift+Tab  Esc  Enter "
		}
		return " Up/Down  Tab/Shift+Tab  Esc  Enter "
	}
	if s.ResultCount() > 0 {
		return " Down List  Up/Down  Tab/Shift+Tab  Esc  Enter "
	}
	return " Tab/Shift+Tab  Esc  Enter "
}

func DrawLibraryResultsPane(g *gocui.Gui, theme ui.Theme, s *LibrarySearchPresenter, x, y, width, height int) error {
	title := LibraryResultsTitle(s, width-2)
	footer := LibraryResultsFooter(s)
	view, err := ui.DialogPane(g, LibraryResultsView, title, footer, x, y, width, height,
		theme.FooterText, theme.FooterBackground, theme.FocusColor)
	if err != nil {
		return err
	}
	frame, err := g.View(LibraryResultsView + "-frame")
	if err != nil {
		return err
	}
	frame.ClipWideUnderlay = true
	DrawLibraryResults(view, s, theme.FocusColor)
	return nil
}

func LibraryLoadingLine(columns, frame int, sweep uint64, progress library.IndexProgress, accent gocui.Attribute) (text string, cells int) {
	frames := []rune(LibraryLoadingFrames)
	glyph := frames[frame%len(frames)]
	label := "Loading"
	fits := func(candidate string) bool {
		return 2+utf8.RuneCountInString(candidate) <= columns
	}
	switch progress.Stage {
	case library.IndexReadingINPX:
		percent := int(progress.Percent)
		full := fmt.Sprintf("Reading INPX %d%%", percent)
		medium := fmt.Sprintf("Read %d%%", percent)
		switch {
		case fits(full):
			label = full
		case fits(medium):
			label = medium
		default:
			label = fmt.Sprintf("Read%d%%", percent)
		}
	case library.IndexBuilding:
		label = LibraryIndexBuildingLabel(columns, progress.Percent)
	}
	labelRunes := []rune(label)
	labelCells := len(labelRunes)
	start := int(sweep%uint64(labelCells+1)) - 1
	var styled strings.Builder
	accentActive := false
	for index, ch := range labelRunes {
		wantAccent := index >= start && index < start+2
		if wantAccent && !accentActive {
			fmt.Fprintf(&styled, "\x1b[38;5;%dm", accent-1)
			accentActive = true
		} else if !wantAccent && accentActive {
			styled.WriteString("\x1b[39m")
			accentActive = false
		}
		styled.WriteRune(ch)
	}
	if accentActive {
		styled.WriteString("\x1b[39m")
	}
	prefix := string(glyph) + " "
	return prefix + styled.String(), utf8.RuneCountInString(prefix) + labelCells
}

func LibraryIndexBuildingLabel(columns int, percent uint8) string {
	fits := func(label string) bool {
		return 2+utf8.RuneCountInString(label) <= columns
	}
	if label := fmt.Sprintf("Indexing %d%%", percent); fits(label) {
		return label
	}
	if label := fmt.Sprintf("Index %d%%", percent); fits(label) {
		return label
	}
	return fmt.Sprintf("Idx %d%%", percent)
}

func DrawLibraryResultsScrollbar(rows, top, count int) []string {
	if rows <= 0 {
		return nil
	}
	bar := make([]string, rows)
	if count <= rows {
		return bar
	}
	thumbHeight := max(1, rows*rows/count)
	maxTop := count - rows
	thumbTop := 0
	if maxTop > 0 {
		thumbTop = top * (rows - thumbHeight) / maxTop
	}
	for row := 0; row < rows; row++ {
		if row >= thumbTop && row < thumbTop+thumbHeight {
			bar[row] = "▓"
		} else {
			bar[row] = "░"
		}
	}
	return bar
}

func LibraryStyledCellCount(text string) int {
	cells := 0
	for i := 0; i < len(text); {
		if text[i] == '\x1b' && i+1 < len(text) && text[i+1] == '[' {
			end := i + 2
			for end < len(text) && text[end] != 'm' {
				end++
			}
			if end < len(text) {
				i = end + 1
				continue
			}
		}
		_, size := utf8.DecodeRuneInString(text[i:])
		cells++
		i += size
	}
	return cells
}

func LibraryScrollbarRow(line, cell string, columns int, fg gocui.Attribute) string {
	if cell == "" {
		return line
	}
	if pad := columns - 1 - LibraryStyledCellCount(line); pad > 0 {
		line += strings.Repeat(" ", pad)
	}
	return line + fmt.Sprintf("\x1b[0m\x1b[38;5;%dm%s\x1b[0m", int(fg)-1, cell)
}

func DrawLibraryResults(view *gocui.View, s *LibrarySearchPresenter, accent gocui.Attribute) {
	columns, rows := view.Size()
	if columns <= 0 || rows <= 0 {
		s.StopResultScroll()
		return
	}
	if s.Loading != nil {
		s.StopResultScroll()
		line, cells := LibraryLoadingLine(columns, s.Loading.Frame, s.Loading.Sweep, s.Loading.IndexProgress(), accent)
		column := max(0, (columns-cells)/2)
		row := max(0, (rows-1)/2)
		if row > 0 {
			fmt.Fprint(view, strings.Repeat(" \n", row))
		}
		fmt.Fprintln(view, strings.Repeat(" ", column)+line)
		return
	}
	contentWidth := max(0, columns-2)
	var lines []string
	errorText := ""
	if s.IndexErr != nil {
		errorText = s.IndexErr.Error()
	} else if s.Results.Err != nil {
		errorText = s.Results.Err.Error()
	} else if s.OpenErr != nil {
		errorText = s.OpenErr.Error()
	}
	count := s.ResultCount()
	scrollKept := false
	switch {
	case s.Pending:
		lines = append(lines, LibraryDisplayRow("Searching…", contentWidth, false, view.FgColor))
	case count > 0:
		listRows := rows
		if errorText != "" && listRows > 0 {
			listRows--
		}
		visible := min(count, listRows)
		if visible > 0 {
			selected := max(0, min(s.Selection.Selected, count-1))
			maxTop := max(0, count-visible)
			top := max(0, min(s.Selection.Top, selected, maxTop))
			top = max(top, selected-visible+1)
			top = max(0, min(top, maxTop))
			s.Selection.Top = top
			bodyWidth, _ := LibraryBookBodyWidth(contentWidth)
			if bodyWidth < 0 {
				bodyWidth = 0
			}
			eligible := s.BookMode() && s.BookMenu == nil && s.SortMenu == nil &&
				s.Selection.Selected >= 0 && s.Selection.Selected < count &&
				s.Selection.Selected >= top && s.Selection.Selected < top+visible
			if eligible {
				scrollKept = true
			}
			for row := 0; row < visible; row++ {
				index := top + row
				selectedRow := index == s.Selection.Selected
				if s.BookMode() {
					entry := s.Results.Books[index]
					var label library.BookLabel
					if len(s.Results.BookLabels) == len(s.Results.Books) {
						label = s.Results.BookLabels[index]
					} else {
						label = library.BookLabel{Text: LibraryResultLabel(entry)}
					}
					var scroll *LibraryResultScroll
					if selectedRow && eligible {
						s.ResetResultScroll(entry.ID, label, bodyWidth)
						scroll = s.ResultScroll
					}
					lines = append(lines, LibraryBookResultRowWindow(entry, label, contentWidth, selectedRow, scroll, view.FgColor, accent))
				} else {
					label := bookdialog.DisplayOpenText(s.Results.Names[index])
					lines = append(lines, LibraryDisplayRow(label, contentWidth, selectedRow, view.FgColor))
				}
			}
			if errorText == "" && count > visible {
				bar := DrawLibraryResultsScrollbar(visible, top, count)
				for row := 0; row < visible; row++ {
					if row < len(lines) && row < len(bar) {
						lines[row] = LibraryScrollbarRow(lines[row], bar[row], columns, view.FgColor)
					}
				}
			}
		}
		if errorText != "" {
			lines = append(lines, LibraryDisplayRow(errorText, contentWidth, false, view.FgColor))
		}
	case errorText != "":
		lines = append(lines, LibraryDisplayRow(errorText, contentWidth, false, view.FgColor))
	case s.Group != nil || strings.TrimSpace(s.Query) != "":
		lines = append(lines, LibraryDisplayRow("No results", contentWidth, false, view.FgColor))
	case s.IndexStatus.Indexed:
		s.StopResultScroll()
		DrawLibrarySearchGuide(view, columns, rows, s.IndexStatus.BookCount)
		return
	}
	if !scrollKept {
		s.StopResultScroll()
	}
	for _, line := range lines {
		fmt.Fprintln(view, line)
	}
}

func DrawLibrarySearchGuide(view *gocui.View, columns, rows, bookCount int) {
	if columns <= 0 || rows <= 0 {
		return
	}
	unit := "books"
	if bookCount == 1 {
		unit = "book"
	}
	var countLine string
	for _, candidate := range [...]string{
		fmt.Sprintf("%d %s in this library", bookCount, unit),
		fmt.Sprintf("%d %s", bookCount, unit),
		fmt.Sprintf("%d", bookCount),
	} {
		if len(candidate) <= columns {
			countLine = candidate
			break
		}
	}
	const (
		fullPrompt    = "Type in the field above to search."
		compactPrompt = "Type above"
	)
	prompt := fullPrompt
	if len(prompt) > columns {
		prompt = compactPrompt
		if len(prompt) > columns {
			prompt = prompt[:columns]
		}
	}
	var block [10]string
	height := 0
	if countLine != "" && rows > 1 {
		block[height] = countLine
		height++
	}
	block[height] = prompt
	height++
	remaining := rows - height

	var fitting [6]string
	fittingCount := 0
	for _, hint := range [...]string{
		"Tab / Shift+Tab: Switch search tabs",
		"Up / Down: Move through results",
		"Enter: Open a group or the book menu",
		"Esc: Go back",
		"/: Return to search from the book list",
		"s: Sort books when the list is focused",
	} {
		if len(hint) <= columns {
			fitting[fittingCount] = hint
			fittingCount++
		}
	}
	if fittingCount > 0 {
		if fittingCount+1 <= remaining {
			block[height] = ""
			height++
			for index := 0; index < fittingCount; index++ {
				block[height] = fitting[index]
				height++
			}
		} else if remaining > 0 {
			take := min(remaining, fittingCount)
			for index := 0; index < take; index++ {
				block[height] = fitting[index]
				height++
			}
		}
	}

	top := (rows - height) / 2
	if top > 0 {
		fmt.Fprint(view, strings.Repeat(" \n", top))
	}
	for index := 0; index < height; index++ {
		line := block[index]
		if line == "" {
			fmt.Fprintln(view, " ")
			continue
		}
		column := (columns - len(line)) / 2
		fmt.Fprintln(view, strings.Repeat(" ", column)+line)
	}
}

func LibraryDisplayRow(text string, width int, selected bool, highlight gocui.Attribute) string {
	return " " + ui.PaneCells(LibraryDisplayRowContent(text, width, selected, highlight))
}

func LibraryDisplayRowContent(text string, width int, selected bool, highlight gocui.Attribute) string {
	text = runewidth.Truncate(registration.LibraryDisplayText(bookdialog.DisplayOpenText(text)), width, "…")
	if selected {
		text = bookdialog.HighlightOpenRow(runewidth.FillRight(text, width), highlight)
	}
	return text
}

func LibraryEnqueue(g *gocui.Gui) func(func()) {
	return func(apply func()) {
		if g == nil {
			return
		}
		g.Update(func(*gocui.Gui) error {
			apply()
			return nil
		})
	}
}

func SetLibraryCursor(g *gocui.Gui, s *LibrarySearchPresenter) {
	if g != nil && s != nil {
		g.Cursor = !s.ResultsFocused && s.SortMenu == nil && s.BookMenu == nil
	}
}

// Focus restores the editor or results focus for the active search or group.
func (v LibrarySearchView) Focus(g *gocui.Gui, s *LibrarySearchPresenter) error {
	if v.Presenter != nil {
		s = v.Presenter
	}
	if _, err := g.SetCurrentView(LibrarySearchPane); err != nil && err != gocui.ErrUnknownView {
		return err
	}
	SetLibraryCursor(g, s)
	return nil
}
