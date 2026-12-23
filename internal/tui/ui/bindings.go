package ui

import "github.com/jroimartin/gocui"

type Bind func(string, any, gocui.Modifier, func(*gocui.Gui, *gocui.View) error) error

type KeyAction[A any] struct {
	Key    any
	Action A
}

func BindActions[A any](bind Bind, pane string, input func(*gocui.Gui, A) error, keys []KeyAction[A]) error {
	for _, key := range keys {
		action := key.Action
		if err := bind(pane, key.Key, gocui.ModNone, func(g *gocui.Gui, _ *gocui.View) error {
			return input(g, action)
		}); err != nil {
			return err
		}
	}
	return nil
}
