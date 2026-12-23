package registration

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
	"golang.org/x/text/unicode/norm"
)

type LibraryRegistrationPresenter struct {
	Path, Name, Message string
	PathScroll          *ui.FileScroll
}

func (m *LibraryRegistrationPresenter) Edit(key gocui.Key, ch rune) {
	if key == gocui.KeySpace {
		ch = ' '
	}
	m.EditText(ch, key == gocui.KeyBackspace || key == gocui.KeyBackspace2)
}

func (m *LibraryRegistrationPresenter) EditText(ch rune, backspace bool) {
	switch {
	case backspace:
		if m.Name == "" {
			return
		}
		_, size := utf8.DecodeLastRuneInString(m.Name)
		m.Name = m.Name[:len(m.Name)-size]
	case unicode.IsPrint(ch):
		m.Name += string(ch)
	default:
		return
	}
	m.Message = ""
}

func (m *LibraryRegistrationPresenter) PathLine(width int) string {
	path := LibraryDisplayText(ui.SanitizeText(m.Path))
	ui.ResetFileScroll(&m.PathScroll, m.Path, path, width)
	if m.PathScroll != nil {
		path = path[m.PathScroll.Offset:]
	}
	return runewidth.Truncate(path, max(0, width), "")
}

func (m *LibraryRegistrationPresenter) DrawForm(view *gocui.View) error {
	columns, _ := view.Size()
	nameLabel, pathLabel := "Name:      ", "Directory: "
	if columns < 16 {
		nameLabel, pathLabel = "N: ", "D: "
	}
	valueStart := 1 + len(nameLabel)
	valueWidth := columns - valueStart - 1
	name, nameWidth := LibraryNameLine(m.Name, valueWidth)
	inputBackground := LibraryInputBackground(view.FgColor, view.BgColor)
	input := ui.PaneCells(name) + strings.Repeat(" ", valueWidth-nameWidth)
	path := ui.PaneCells(m.PathLine(valueWidth))
	message := ui.PaneCells(runewidth.Truncate(ui.SanitizeText(m.Message), columns-2, "…"))
	fmt.Fprintf(view, " \n %s\x1b[48;5;%dm%s\x1b[0m\n\n %s%s\n %s",
		nameLabel, inputBackground-1, input, pathLabel, path, message)
	return view.SetCursor(valueStart+nameWidth, 1)
}

func LibraryInputBackground(foreground, background gocui.Attribute) gocui.Attribute {
	if foreground >= 1 && foreground <= 256 && background >= 1 && background <= 256 {
		fg := ui.XtermPalette[foreground-1]
		bg := ui.XtermPalette[background-1]
		var shade ui.XtermRGB
		for channel := range shade {
			shade[channel] = (4*bg[channel] + fg[channel]) / 5
		}
		color := ui.NearestXtermColor(shade)
		if ui.XtermPalette[color] != bg {
			return gocui.Attribute(color + 1)
		}
	}
	const fallback = 239 + 1
	if background == fallback {
		return 237 + 1
	}
	return fallback
}

func LibraryDisplayText(text string) string {
	var display strings.Builder
	for _, ch := range norm.NFC.String(text) {
		if runewidth.RuneWidth(ch) == 0 {
			// Termbox cannot combine a zero-width rune with the preceding cell.
			fmt.Fprintf(&display, "<%U>", ch)
		} else {
			display.WriteRune(ch)
		}
	}
	return display.String()
}

func LibraryNameLine(name string, width int) (string, int) {
	line := LibraryDisplayText(name)
	start, cells := len(line), 0
	for start > 0 {
		ch, size := utf8.DecodeLastRuneInString(line[:start])
		runeWidth := runewidth.RuneWidth(ch)
		if cells+runeWidth > width {
			break
		}
		start -= size
		cells += runeWidth
	}
	if start == len(line) && start != 0 && width > 0 {
		// A wide final rune needs a one-cell marker when the field is one cell wide.
		return ">", 1
	}
	return line[start:], cells
}

func (m *LibraryRegistrationPresenter) Enter()  {}
func (m *LibraryRegistrationPresenter) Resume() {}

func (m *LibraryRegistrationPresenter) Suspend() {
	ui.PauseFileScroll(m.PathScroll)
}

func (m *LibraryRegistrationPresenter) Exit() {
	ui.StopFileScroll(&m.PathScroll)
}
