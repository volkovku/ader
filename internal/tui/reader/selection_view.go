package reader

import "github.com/jroimartin/gocui"

func (*ReaderView) DrawTextCaret(g *gocui.Gui, r *ReaderPresenter) error {
	s := r.selection
	if s == nil {
		return nil
	}
	row := s.Rows[s.Caret.Row]
	v, err := g.SetCurrentView(ReadingPageViews[row.Page])
	if err != nil {
		return err
	}
	width, _ := v.Size()
	x := row.Stops[s.Caret.Stop].Column
	if x == width {
		x = row.Stops[s.Caret.Stop-1].Column
	}
	g.Cursor = true
	return v.SetCursor(x, row.Y)
}

func (v *ReaderView) BindSelection(bind func(string, any, gocui.Modifier, func(*gocui.Gui, *gocui.View) error) error, start, stop func(*gocui.Gui, *gocui.View) error, act func(SelectionAction, bool)) error {
	if err := bind("", 'v', gocui.ModNone, start); err != nil {
		return err
	}
	move := func(key gocui.Key, extend bool) func(*gocui.Gui, *gocui.View) error {
		return func(*gocui.Gui, *gocui.View) error {
			act(SelectionArrow(key), extend)
			return nil
		}
	}
	for _, name := range ReadingPageViews {
		if err := bind(name, gocui.KeyEsc, gocui.ModNone, stop); err != nil {
			return err
		}
		for _, key := range [...]gocui.Key{gocui.KeyArrowUp, gocui.KeyArrowDown, gocui.KeyArrowLeft, gocui.KeyArrowRight} {
			if err := bind(name, key, gocui.ModShift, move(key, true)); err != nil {
				return err
			}
			if key == gocui.KeyArrowUp || key == gocui.KeyArrowDown {
				if err := bind(name, key, gocui.ModNone, move(key, false)); err != nil {
					return err
				}
			}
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
