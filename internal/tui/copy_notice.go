package tui

import (
	"image"
	"io"
	"strings"
	"time"

	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
)

const (
	copyNoticeView      = "copy-notice"
	copyNoticeText      = "Text copied to clipboard"
	copyNoticeWidth     = len(copyNoticeText) + 6
	copyNoticeHeight    = 3
	copyNoticeHold      = time.Second
	copyNoticeFadeSteps = 5
	copyNoticeFrameTime = 100 * time.Millisecond
	copyNoticeLifetime  = copyNoticeHold + copyNoticeFadeSteps*copyNoticeFrameTime
)

// Termbox paints the rounded border glyphs at one cell each.
var copyNoticePanel = func() string {
	edge := strings.Repeat("─", copyNoticeWidth-2)
	return "╭" + edge + "╮\n│  " + copyNoticeText + "  │\n╰" + edge + "╯"
}()

type copyNotice struct {
	timer   *time.Timer
	expires time.Time
	fg, bg  gocui.Attribute
}

func (r *terminalView) showCopyNotice(theme ui.Theme) {
	r.dismissCopyNotice()
	started := time.Now()
	expires := started.Add(copyNoticeLifetime)
	var timer *time.Timer
	timer = time.AfterFunc(copyNoticeHold, func() {
		r.post(func() {
			// A timer that already posted cannot change a dismissed or replaced notice.
			if r.copyNotice.timer != timer {
				return
			}
			now := time.Now()
			if !now.Before(expires) {
				r.dismissCopyNotice()
				return
			}
			step := int((now.Sub(started)-copyNoticeHold)/copyNoticeFrameTime) + 1
			r.copyNotice.fg = copyNoticeShade(r.copyNotice.fg, theme.PageText, theme.FooterBackground, step)
			next := started.Add(copyNoticeHold + time.Duration(step)*copyNoticeFrameTime)
			timer.Reset(time.Until(next))
		})
	})
	r.copyNotice = copyNotice{timer: timer, expires: expires, fg: theme.PageText, bg: theme.FooterBackground}
}

func copyNoticeShade(current, text, backdrop gocui.Attribute, step int) gocui.Attribute {
	const parts = copyNoticeFadeSteps + 1
	from := ui.XtermPalette[max(0, int(text)-1)]
	to := ui.XtermPalette[max(0, int(backdrop)-1)]
	var rgb ui.XtermRGB
	for i := range rgb {
		rgb[i] = (from[i]*(parts-step) + to[i]*step) / parts
	}
	shade := ui.NearestXtermColor(rgb)
	// Quantization may round to an equally bright or brighter color, or to the
	// backdrop itself. Keep the last dimmer shade until the whole panel goes away.
	distance := func(color ui.XtermRGB) int {
		r, g, b := color[0]-to[0], color[1]-to[1], color[2]-to[2]
		return r*r + g*g + b*b
	}
	if contrast := distance(ui.XtermPalette[shade]); contrast > 0 && contrast < distance(ui.XtermPalette[max(0, int(current)-1)]) {
		return ui.Xterm(uint8(shade))
	}
	return current
}

func (r *terminalView) dismissCopyNotice() {
	if r.copyNotice.timer != nil {
		r.copyNotice.timer.Stop()
		r.copyNotice = copyNotice{}
	}
}

func (r *terminalView) drawCopyNotice(g *gocui.Gui, w, h int) (image.Rectangle, error) {
	if r.copyNotice.timer != nil && !time.Now().Before(r.copyNotice.expires) {
		r.dismissCopyNotice()
	}
	if r.copyNotice.timer == nil || w < copyNoticeWidth || h < copyNoticeHeight {
		err := g.DeleteView(copyNoticeView)
		if err == gocui.ErrUnknownView {
			err = nil
		}
		return image.Rectangle{}, err
	}
	x, y := (w-copyNoticeWidth)/2, h/2-copyNoticeHeight/2
	v, err := g.SetView(copyNoticeView, x-1, y-1, x+copyNoticeWidth, y+copyNoticeHeight)
	if err == gocui.ErrUnknownView {
		v.Frame = false
		v.ClipWideUnderlay = true
		io.WriteString(v, copyNoticePanel)
	} else if err != nil {
		return image.Rectangle{}, err
	}
	v.FgColor, v.BgColor = r.copyNotice.fg, r.copyNotice.bg
	_, err = g.SetViewOnTop(copyNoticeView)
	return image.Rect(x, y, x+copyNoticeWidth, y+copyNoticeHeight), err
}
