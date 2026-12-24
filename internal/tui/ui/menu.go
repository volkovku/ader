package ui

import (
	"fmt"
	"strings"

	"github.com/jroimartin/gocui"
)

type MenuItem struct {
	Label    string
	Shortcut rune
	Disabled bool
}

type Menu struct {
	Items     []MenuItem
	Selection OpenList
	Fixed     int
}

func (m *Menu) Move(step int) {
	count := len(m.Items)
	index := m.Selection.Selected
	for i := 0; i < count; i++ {
		index = (index + step + count) % count
		if !m.Items[index].Disabled {
			m.Selection.Selected = index
			if index < m.Fixed {
				m.Selection.Top = 0
			}
			return
		}
	}
}

// Fit scrolls only the items after the fixed prefix.
func (m *Menu) Fit(rows int) VerticalViewport {
	count := len(m.Items) - m.Fixed
	list := OpenList{Selected: m.Selection.Selected - m.Fixed, Top: m.Selection.Top}
	list.Fit(count, rows)
	m.Selection.Top = list.Top
	return VerticalViewport{Count: count, Rows: rows, Top: list.Top}
}

type MenuLayout struct {
	Left, Right                      int
	DividerAfter, SecondDividerAfter int
	DividerPadding                   int
	DividerColor                     gocui.Attribute
}

func (m *Menu) Draw(view *gocui.View, layout MenuLayout, viewport VerticalViewport, focus gocui.Attribute) {
	columns, _ := view.Size()
	isDivider := func(index, after int) bool {
		if after > 0 && after == m.Fixed {
			after += viewport.Top
		}
		return index > 0 && index == after
	}
	draw := func(index int) {
		if isDivider(index, layout.DividerAfter) || isDivider(index, layout.SecondDividerAfter) {
			rule := "─"
			if PaneTextWidth(rule) > 1 {
				rule = "-"
			}
			padding := strings.Repeat(" ", layout.DividerPadding)
			line := padding + strings.Repeat(rule, columns-2*layout.DividerPadding) + padding
			fmt.Fprintln(view, AnsiText(line, layout.DividerColor))
		}
		item := m.Items[index]
		shortcut := ""
		if item.Shortcut != 0 {
			shortcut = string(item.Shortcut)
		}
		width := columns - layout.Left - layout.Right - PaneTextWidth(shortcut)
		label := TruncatePaneText(item.Label, width, "…")
		prefix := strings.Repeat(" ", layout.Left) + label + strings.Repeat(" ", width-PaneTextWidth(label))
		suffix := strings.Repeat(" ", layout.Right)
		row := prefix + shortcut + suffix
		switch {
		case item.Disabled:
			row = AnsiText(row, view.FgColor|gocui.AttrItalic)
		case index == m.Selection.Selected:
			row = AnsiText(row, view.FgColor|gocui.AttrReverse)
		default:
			row = prefix + AnsiText(shortcut, focus) + suffix
		}
		fmt.Fprintln(view, PaneCells(row))
	}
	for i := 0; i < m.Fixed; i++ {
		draw(i)
	}
	for i := viewport.Top; i < min(viewport.Count, viewport.Top+viewport.Rows); i++ {
		draw(m.Fixed + i)
	}
}

type MenuActions[A any] struct {
	Previous, Next, Choose, Dismiss A
}

func BindMenu[A any](bind Bind, pane string, input func(*gocui.Gui, A) error, actions MenuActions[A]) error {
	return BindActions(bind, pane, input, []KeyAction[A]{
		{Key: gocui.KeyArrowUp, Action: actions.Previous},
		{Key: gocui.KeyArrowDown, Action: actions.Next},
		{Key: gocui.KeyEnter, Action: actions.Choose},
		{Key: gocui.KeyEsc, Action: actions.Dismiss},
	})
}
