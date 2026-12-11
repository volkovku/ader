package tui

import (
	"fmt"
	"strings"

	"ader/internal/book"

	"github.com/jroimartin/gocui"
)

type reader struct {
	loaded      bool
	text        string
	lines       []line
	pageWidth   int
	pageRows    int
	visible     int
	spread      bool
	light       bool
	currentPage int
	totalPages  int
}

func Run(b *book.Book) error {
	g, err := gocui.NewGui(gocui.OutputNormal)
	if err != nil {
		return err
	}
	defer g.Close()

	r := &reader{spread: true}
	if b != nil {
		r.loaded = true
		r.text = readingText(b)
	}
	g.SetManagerFunc(r.layout)
	for _, key := range []any{'q', gocui.KeyCtrlC} {
		if err := g.SetKeybinding("", key, gocui.ModNone, quit); err != nil {
			return err
		}
	}
	if err := g.SetKeybinding("", 'l', gocui.ModNone, r.toggleLayout); err != nil {
		return err
	}
	if err := g.SetKeybinding("", 't', gocui.ModNone, r.toggleTheme); err != nil {
		return err
	}
	for _, key := range []gocui.Key{gocui.KeyArrowRight, gocui.KeyPgdn, gocui.KeyArrowLeft, gocui.KeyPgup} {
		step := 1
		if key == gocui.KeyArrowLeft || key == gocui.KeyPgup {
			step = -1
		}
		if err := g.SetKeybinding("", key, gocui.ModNone, func(*gocui.Gui, *gocui.View) error {
			if r.currentPage > 0 {
				next := max(1, r.currentPage+step*r.visible)
				if next <= r.totalPages {
					r.currentPage = next
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	if err := g.MainLoop(); err != gocui.ErrQuit {
		return err
	}
	return nil
}

func quit(*gocui.Gui, *gocui.View) error { return gocui.ErrQuit }

func (r *reader) toggleLayout(*gocui.Gui, *gocui.View) error {
	r.spread = !r.spread
	return nil
}

func (r *reader) toggleTheme(*gocui.Gui, *gocui.View) error {
	r.light = !r.light
	return nil
}

func (r *reader) layout(g *gocui.Gui) error {
	w, h := g.Size()
	g.FgColor, g.BgColor = gocui.ColorWhite, gocui.ColorBlack
	if r.light {
		g.FgColor, g.BgColor = gocui.ColorBlack, gocui.ColorWhite
	}

	const footerHeight = 3
	pageHeight := h - footerHeight
	pages := 1
	if r.spread && w >= 12 {
		pages = 2
	}
	if w < 5 || pageHeight < 3 {
		pages = 0
	}
	if r.loaded && pages > 0 {
		width := min(72, w-2)
		if pages == 2 {
			width = w / 2
		}
		r.paginate(width-2, pageHeight-2, pages)
	}
	names := []string{"left", "right"}
	for i, name := range names {
		if i >= pages {
			for _, view := range []string{name, name + "-frame"} {
				if err := g.DeleteView(view); err != nil && err != gocui.ErrUnknownView {
					return err
				}
			}
			continue
		}
		width := min(72, w-2)
		x := (w - width) / 2
		if pages == 2 {
			x = i * w / 2
			width = (i+1)*w/2 - x
		}
		if err := drawPageFrame(g, name+"-frame", x, width, pageHeight); err != nil {
			return err
		}
		v, err := g.SetView(name, x, 0, x+width-1, pageHeight-1)
		if err != nil && err != gocui.ErrUnknownView {
			return err
		}
		v.Frame = false
		v.FgColor, v.BgColor = g.FgColor, g.BgColor
		if r.loaded {
			v.Clear()
			fmt.Fprint(v, r.pageText(r.currentPage+i))
		} else if i == 0 && err == gocui.ErrUnknownView {
			fmt.Fprint(v, "No book open")
		}
	}

	status, err := g.SetView("status", -1, max(0, pageHeight)-1, w, h)
	if err != nil && err != gocui.ErrUnknownView {
		return err
	}
	status.Frame = false
	status.FgColor, status.BgColor = g.FgColor, g.BgColor
	status.Clear()
	if w < 3 || h < footerHeight {
		fmt.Fprint(status, r.footerLine(w))
		return nil
	}
	innerWidth := w - 2
	edge := strings.Repeat("─", innerWidth)
	fmt.Fprintf(status, "╭%s╮\n│%s│\n╰%s╯", edge, r.footerLine(innerWidth), edge)
	return nil
}

func (r *reader) footerLine(width int) string {
	controls := "l Layout  t Theme  q Quit"
	if r.loaded {
		controls = "PgUp/PgDn Turn  " + controls
	}
	progress := ""
	if r.totalPages > 0 {
		progress = fmt.Sprintf("[%d/%d]", r.currentPage, r.totalPages)
		if len(progress) > width {
			progress = ""
		}
	}
	leftWidth := width - len(progress)
	labelWidth := leftWidth
	if progress != "" {
		labelWidth = max(0, leftWidth-1)
	}
	return fmt.Sprintf("%-*.*s%s", leftWidth, labelWidth, controls, progress)
}

func drawPageFrame(g *gocui.Gui, name string, x, width, height int) error {
	v, err := g.SetView(name, x-1, -1, x+width, height)
	if err != nil && err != gocui.ErrUnknownView {
		return err
	}
	v.Frame = false
	v.FgColor, v.BgColor = g.FgColor, g.BgColor
	v.Clear()
	edge := strings.Repeat("─", width-2)
	middle := "│" + strings.Repeat(" ", width-2) + "│\n"
	fmt.Fprintf(v, "╭%s╮\n%s╰%s╯", edge, strings.Repeat(middle, height-2), edge)
	return nil
}
