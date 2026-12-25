package filepicker

import (
	"fmt"
	"path/filepath"
	"strings"

	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

// DirectoryBinding describes a host shortcut for the current directory.
// The picker reserves c and h for launch and home navigation.
type DirectoryBinding struct {
	Key             rune
	Hint, ShortHint string
}

// FilePickerView draws a picker into a host-owned pane.
type FilePickerView[T any] struct {
	Covered bool
	Picker  *FilePickerPresenter[T]
	Pane    string
	Actions Actions
	// Favorites enables shortcuts for hosts that bind before opening the picker.
	Favorites bool
	// NewDirectory reserves A for hosts that bind before supplying actions.
	NewDirectory bool
	Current      *DirectoryBinding
	Title        string
	Empty        string
	ExtraHint    string
	Footer       string
	// Label returns a file label and an optional fixed suffix.
	Label func(entry Entry[T]) (string, string)
}

func pickerFits(width, height int) bool {
	return width >= ui.ListDialogMinWidth && height >= ui.ListDialogMinHeight
}

func (v FilePickerView[T]) Draw(g *gocui.Gui, theme ui.Theme) error {
	w, h := g.Size()
	p := v.Picker
	if !pickerFits(w, h) {
		p.StopFileScroll()
		p.Input(Cancel, v.Actions)
		return ui.DeleteDialogPane(g, v.Pane)
	}
	width, _ := ui.ListDialogSize(w, h)
	footer := v.footer(width)
	if v.NewDirectory || v.Actions.NewDirectory != nil {
		viewport := ui.VerticalViewport{Rows: ui.ListDialogRows(h, p.Diagnostic), Top: p.FilesList.Top, Count: len(p.Files)}
		room := width - 2 - ui.PaneTextWidth(viewport.Indicators())
		withHint := strings.TrimSpace(footer) + "  A New"
		if ui.PaneTextWidth(withHint) > room {
			withHint = strings.Replace(withHint, "Esc Close", "Esc", 1)
		}
		if ui.PaneTextWidth(withHint) <= room {
			footer = withHint
		}
	}
	empty := v.Empty
	if empty == "" {
		empty = "No files or folders"
		if p.policy.FoldersOnly {
			empty = "No folders"
		}
	}
	list := ui.ListDialog{
		Pane: v.Pane, Title: v.title(width), Footer: footer, Empty: empty,
		Diagnostic: p.Diagnostic, List: &p.FilesList, Count: len(p.Files),
		Row: func(index, width int, selected bool) string {
			line := v.fileLine(g, index, width)
			if selected {
				return ui.AnsiText(runewidth.FillRight(line, width), theme.FooterText|gocui.AttrReverse)
			}
			return line
		},
	}
	if v.Covered {
		visible := p.FilesList
		list.List = &visible
	}
	if len(p.Files) == 0 {
		p.StopFileScroll()
	}
	return list.Draw(g, theme)
}

func (v FilePickerView[T]) footer(width int) string {
	if v.Footer != "" {
		return v.Footer
	}
	if v.Picker.policy.Favorites && v.Current != nil {
		if width < 40 && v.Current.ShortHint != "" {
			return fmt.Sprintf("%c %s", v.Current.Key, v.Current.ShortHint)
		}
		extra := ""
		if v.ExtraHint != "" {
			extra = v.ExtraHint + "  "
		}
		return fmt.Sprintf(" %c %s  b Favorite  B Favorites  Enter Open  %sEsc Close ", v.Current.Key, v.Current.Hint, extra)
	}
	navigation := " Enter Open  c Launch dir  h Home  Esc Close "
	if v.ExtraHint != "" {
		navigation += " " + v.ExtraHint + " "
	}
	if v.Current == nil {
		return navigation
	}
	hint := fmt.Sprintf(" %c %s", v.Current.Key, v.Current.Hint)
	if v.Current.ShortHint != "" && ui.PaneTextWidth(hint) > width-2 {
		hint = fmt.Sprintf(" %c %s", v.Current.Key, v.Current.ShortHint)
	}
	return hint + " " + navigation
}

func (v FilePickerView[T]) title(width int) string {
	title := v.Title
	if title == "" {
		title = "Files"
		if v.Picker.policy.FoldersOnly {
			title = "Folders"
		}
	}
	title = "[" + title + "]"
	room := width - 2 - ui.PaneTextWidth(title) - 1
	if v.Picker.Dir == "" || room <= 0 {
		return title
	}
	dir := ui.DisplayText(ui.SanitizeText(v.Picker.Dir))
	if ui.PaneTextWidth(dir) > room {
		dir = "…" + string(filepath.Separator) + ui.DisplayText(ui.SanitizeText(filepath.Base(v.Picker.Dir)))
	}
	return title + " " + ui.TruncatePaneText(dir, room, "…")
}

func (v FilePickerView[T]) Bind(bind ui.Bind) error {
	return v.BindNavigation(bind, func(g *gocui.Gui, action Action) error {
		width, height := g.Size()
		// Deleting a pane can leave gocui's focus pointing at the old view.
		pane, err := g.View(v.Pane)
		if err != nil || pane != g.CurrentView() || !pickerFits(width, height) {
			return nil
		}
		host := v.Actions
		host.Rows = ui.ListDialogRows(height, v.Picker.Diagnostic)
		v.Picker.Input(action, host)
		return nil
	})
}

// BindNavigation lets hosts with their own routing dispatch the same keys.
func (v FilePickerView[T]) BindNavigation(bind ui.Bind, input func(*gocui.Gui, Action) error) error {
	keys := []ui.KeyAction[Action]{
		{Key: gocui.KeyEsc, Action: Cancel},
		{Key: gocui.KeyArrowUp, Action: Previous},
		{Key: gocui.KeyArrowDown, Action: Next},
		{Key: gocui.KeyPgup, Action: PreviousPage},
		{Key: gocui.KeyPgdn, Action: NextPage},
		{Key: gocui.KeyEnter, Action: Select},
		{Key: 'c', Action: Launch},
		{Key: 'h', Action: Home},
		{Key: gocui.KeyBackspace, Action: Parent},
		{Key: gocui.KeyBackspace2, Action: Parent},
	}
	if v.Favorites || (v.Picker != nil && v.Picker.policy.Favorites) {
		keys = append(keys, ui.KeyAction[Action]{Key: 'b', Action: AddFavorite}, ui.KeyAction[Action]{Key: 'B', Action: ShowFavorites})
	}
	if v.NewDirectory || v.Actions.NewDirectory != nil {
		keys = append(keys, ui.KeyAction[Action]{Key: 'A', Action: NewDirectory})
	}
	if v.Current != nil {
		for _, key := range keys {
			if key.Key == v.Current.Key {
				return fmt.Errorf("current directory shortcut %q is reserved for navigation", v.Current.Key)
			}
		}
		keys = append(keys, ui.KeyAction[Action]{Key: v.Current.Key, Action: CurrentDirectory})
	}
	return ui.BindActions(bind, v.Pane, input, keys)
}

func (v FilePickerView[T]) FileLine(index, width int) string {
	return v.fileLine(nil, index, width)
}

func (v FilePickerView[T]) fileLine(g *gocui.Gui, index, width int) string {
	p := v.Picker
	entry := p.Files[index]
	title, suffix := v.LabelFor(entry)
	title, suffix = ui.DisplayText(title), ui.DisplayText(suffix)
	labelWidth := FileLabelWidth(width, suffix)
	if g != nil && p.Active && index == p.FilesList.Selected {
		ui.ResetFileScroll(&p.FileScroll, entry.Path, title, labelWidth)
		ui.ScheduleFileScroll(g, &p.FileScroll)
	}
	if p.FileScroll != nil && index == p.FilesList.Selected {
		title = runewidth.Truncate(p.FileScroll.Text[p.FileScroll.Offset:], labelWidth, "")
	} else if labelWidth > 0 {
		title = runewidth.Truncate(title, labelWidth, "…")
	} else {
		title = ""
	}
	if suffix == "" {
		return title
	}
	if room := width - runewidth.StringWidth(suffix); room > 0 {
		return runewidth.FillRight(title, room) + suffix
	}
	return runewidth.Truncate(suffix, width, "")
}

// LabelFor preserves the host's label for selection state. Only drawing and
// scrolling need the cell-safe representation.
func (v FilePickerView[T]) LabelFor(entry Entry[T]) (string, string) {
	if entry.Directory {
		return ui.SanitizeText(entry.Name) + string(filepath.Separator), ""
	}
	if v.Label == nil {
		return ui.SanitizeText(entry.Name), ""
	}
	label, suffix := v.Label(entry)
	return ui.SanitizeText(label), ui.SanitizeText(suffix)
}

func FileLabelWidth(width int, suffix string) int {
	if suffix == "" {
		return width
	}
	return max(0, width-runewidth.StringWidth(suffix)-1)
}
