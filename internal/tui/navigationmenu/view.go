package navigationmenu

import (
	"ader/internal/tui/navigation"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
)

var entries = [...]ui.MenuItem{
	Chapters:    {Label: "Chapters", Shortcut: 'c'},
	Bookmarks:   {Label: "Bookmarks", Shortcut: 'B'},
	RecentBooks: {Label: "Recent books", Shortcut: 'r'},
	FileSystem:  {Label: "File System", Shortcut: 'f'},
	Library:     {Label: "Library", Shortcut: 'L'},
	Themes:      {Label: "Themes", Shortcut: 't'},
	Exit:        {Label: "Exit", Shortcut: 'q'},
}

type NavigationMenuView struct {
	navigation.View
	Presenter *NavigationMenuPresenter
}

func (v NavigationMenuView) Draw(g *gocui.Gui, theme ui.Theme) error {
	w, h := g.Size()
	if !Fits(w, h) {
		return nil
	}
	width, height := min(w, 28), min(h, len(entries)+3)
	menu := &v.Presenter.menu
	viewport := menu.Fit(min(len(entries), height-2))
	footer := viewport.Footer(v.Presenter.message, width-2)
	view, err := ui.InsetDialogPane(g, Pane, "", footer, (w-width)/2, (h-height)/2,
		width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor, 0, viewport.Scrollbar())
	if err != nil {
		return err
	}
	// Keep the full label and shortcut visible even in the narrowest menu.
	layout := ui.MenuLayout{Left: min(1, width-MinWidth), DividerColor: theme.FocusColor}
	layout.Right = min(1, width-MinWidth-layout.Left)
	if height > len(entries)+2 {
		layout.DividerAfter = int(Exit)
	}
	menu.Draw(view, layout, viewport, theme.FocusColor)
	return nil
}

func (v NavigationMenuView) Focus(g *gocui.Gui, theme ui.Theme) error {
	if err := v.Draw(g, theme); err != nil {
		return err
	}
	_, err := g.SetCurrentView(Pane)
	return err
}

func (v NavigationMenuView) Clear(g *gocui.Gui) error { return ui.DeleteDialogPane(g, Pane) }

// BindShortcuts uses the same keys in the reader and in the open menu.
func BindShortcuts(bind ui.Bind, pane string, open func(*gocui.Gui, Destination) error) error {
	for i, entry := range entries {
		destination := Destination(i)
		// The reader handles t and q separately during text selection.
		if pane == "" && (destination == Themes || destination == Exit) {
			continue
		}
		if err := bind(pane, entry.Shortcut, gocui.ModNone, func(g *gocui.Gui, _ *gocui.View) error {
			return open(g, destination)
		}); err != nil {
			return err
		}
	}
	return nil
}

func (v NavigationMenuView) Bind(bind ui.Bind, input func(*gocui.Gui, Action) error) error {
	return ui.BindMenu(bind, Pane, input, ui.MenuActions[Action]{
		Previous: Previous, Next: Next, Choose: Choose, Dismiss: Dismiss,
	})
}
