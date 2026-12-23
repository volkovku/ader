package reader

import "github.com/jroimartin/gocui"

func (view *ReaderView) DrawTextCaret(g *gocui.Gui, r *ReaderPresenter) error {
	if !r.active {
		return nil
	}
	state := r.selectionCaret()
	if !state.Active {
		if g.Cursor {
			return view.Focus(g, r)
		}
		return nil
	}
	v, err := g.SetCurrentView(ReadingPageViews[state.Page-r.CurrentPage])
	if err != nil {
		return err
	}
	width, _ := v.Size()
	x := state.Column
	if x == width {
		s := r.selection
		row := s.row(s.Caret.Row)
		x = row.Stops[min(s.Caret.Stop, len(row.Stops)-1)-1].Column
	}
	g.Cursor = true
	return v.SetCursor(x, state.Row)
}

func (v *ReaderView) BindSelection(bind func(string, any, gocui.Modifier, func(*gocui.Gui, *gocui.View) error) error, start, stop func(*gocui.Gui, *gocui.View) error, act func(SelectionAction, bool)) error {
	if err := bind("", 'v', gocui.ModNone, start); err != nil {
		return err
	}
	move := func(action SelectionAction, extend bool) func(*gocui.Gui, *gocui.View) error {
		return func(*gocui.Gui, *gocui.View) error {
			act(action, extend)
			return nil
		}
	}
	if err := bind("", gocui.KeyEsc, gocui.ModNone, stop); err != nil {
		return err
	}
	for _, key := range [...]gocui.Key{gocui.KeyArrowUp, gocui.KeyArrowDown, gocui.KeyArrowLeft, gocui.KeyArrowRight} {
		arrow := SelectionArrow(key)
		control := arrow
		switch key {
		case gocui.KeyArrowLeft:
			control = SelectionWordLeft
		case gocui.KeyArrowRight:
			control = SelectionWordRight
		default:
			if err := bind("", key, gocui.ModNone, move(arrow, false)); err != nil {
				return err
			}
		}
		for _, shortcut := range []struct {
			mod    gocui.Modifier
			action SelectionAction
			extend bool
		}{
			{gocui.ModShift, arrow, true},
			{gocui.ModCtrl, control, false},
			{gocui.ModCtrl | gocui.ModShift, control, true},
		} {
			if err := bind("", key, shortcut.mod, move(shortcut.action, shortcut.extend)); err != nil {
				return err
			}
		}
	}
	for _, shortcut := range []struct {
		key    any
		mod    gocui.Modifier
		action SelectionAction
		extend bool
	}{
		{'[', gocui.ModNone, SelectionParagraphStart, false},
		{']', gocui.ModNone, SelectionParagraphEnd, false},
		{'[', gocui.ModShift, SelectionParagraphStart, true},
		{']', gocui.ModShift, SelectionParagraphEnd, true},
		{'{', gocui.ModNone, SelectionParagraphStart, true},
		{'}', gocui.ModNone, SelectionParagraphEnd, true},
		{gocui.KeyHome, gocui.ModNone, SelectionLineStart, false},
		{gocui.KeyEnd, gocui.ModNone, SelectionLineEnd, false},
		{gocui.KeyHome, gocui.ModShift, SelectionLineStart, true},
		{gocui.KeyEnd, gocui.ModShift, SelectionLineEnd, true},
	} {
		if err := bind("", shortcut.key, shortcut.mod, move(shortcut.action, shortcut.extend)); err != nil {
			return err
		}
	}
	return nil
}

func SelectionArrow(key gocui.Key) SelectionAction {
	switch key {
	case gocui.KeyArrowLeft:
		return SelectionLeft
	case gocui.KeyArrowRight:
		return SelectionRight
	case gocui.KeyArrowUp:
		return SelectionUp
	default:
		return SelectionDown
	}
}
