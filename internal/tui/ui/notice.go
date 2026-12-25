package ui

import (
	"image"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jroimartin/gocui"
)

const (
	noticePane      = "notice"
	noticeHold      = time.Second
	noticeFadeSteps = 5
	noticeFrameTime = 100 * time.Millisecond
	noticeLifetime  = noticeHold + noticeFadeSteps*noticeFrameTime
)

// NoticeClock supplies both the animation time and its scheduled updates.
type NoticeClock interface {
	Now() time.Time
	AfterFunc(time.Duration, func()) NoticeTimer
}

// NoticeTimer has the reset and cancellation behavior of a time.AfterFunc timer.
type NoticeTimer interface {
	Stop() bool
	Reset(time.Duration) bool
}

type systemNoticeClock struct{}

func (systemNoticeClock) Now() time.Time { return time.Now() }

func (systemNoticeClock) AfterFunc(d time.Duration, f func()) NoticeTimer {
	return time.AfterFunc(d, f)
}

// Each display has a distinct identity even if a clock reuses timer handles.
type noticeAnimation struct {
	clock   NoticeClock
	timer   NoticeTimer
	expires time.Time
}

// Notice is a temporary, non-interactive overlay owned by the UI thread.
type Notice struct {
	Clock         NoticeClock // Optional. The zero value uses the system clock.
	animation     *noticeAnimation
	fg, bg        gocui.Attribute
	width, height int
	panel         string
	dirty         bool
}

// Show replaces the message. Each argument is one display line. The scheduler
// posts timer updates to the UI thread. Empty messages and nil schedulers dismiss it.
func (n *Notice) Show(theme Theme, post func(func()), lines ...string) {
	n.Dismiss()
	if post == nil {
		return
	}
	rows := make([]string, len(lines))
	width := 0
	for i, line := range lines {
		rows[i] = PaneCells(DisplayText(SanitizeText(line)))
		width = max(width, utf8.RuneCountInString(rows[i]))
	}
	if width == 0 {
		return
	}
	// Termbox paints the rounded border glyphs at one cell each.
	edge := strings.Repeat("─", width+4)
	var panel strings.Builder
	panel.WriteString("╭" + edge + "╮\n")
	for _, row := range rows {
		padding := strings.Repeat(" ", width-utf8.RuneCountInString(row))
		panel.WriteString("│  " + row + padding + "  │\n")
	}
	panel.WriteString("╰" + edge + "╯")

	clock := n.Clock
	if clock == nil {
		clock = systemNoticeClock{}
	}
	started := clock.Now()
	animation := &noticeAnimation{clock: clock, expires: started.Add(noticeLifetime)}
	animation.timer = clock.AfterFunc(noticeHold, func() {
		post(func() {
			// A timer that already posted cannot change a dismissed or replaced notice.
			if n.animation != animation {
				return
			}
			now := clock.Now()
			if !now.Before(animation.expires) {
				n.Dismiss()
				return
			}
			step := int((now.Sub(started)-noticeHold)/noticeFrameTime) + 1
			n.fg = noticeShade(n.fg, theme.PageText, theme.FooterBackground, step)
			next := started.Add(noticeHold + time.Duration(step)*noticeFrameTime)
			animation.timer.Reset(next.Sub(clock.Now()))
		})
	})
	*n = Notice{
		Clock: n.Clock, animation: animation,
		fg: theme.PageText, bg: theme.FooterBackground,
		width: width + 6, height: len(lines) + 2,
		panel: panel.String(), dirty: true,
	}
}

func noticeShade(current, text, backdrop gocui.Attribute, step int) gocui.Attribute {
	const parts = noticeFadeSteps + 1
	from := XtermPalette[max(0, int(text)-1)]
	to := XtermPalette[max(0, int(backdrop)-1)]
	var rgb XtermRGB
	for i := range rgb {
		rgb[i] = (from[i]*(parts-step) + to[i]*step) / parts
	}
	shade := NearestXtermColor(rgb)
	// Quantization may round to an equally bright or brighter color, or to the
	// backdrop itself. Keep the last dimmer shade until the whole panel goes away.
	distance := func(color XtermRGB) int {
		r, g, b := color[0]-to[0], color[1]-to[1], color[2]-to[2]
		return r*r + g*g + b*b
	}
	if contrast := distance(XtermPalette[shade]); contrast > 0 && contrast < distance(XtermPalette[max(0, int(current)-1)]) {
		return Xterm(uint8(shade))
	}
	return current
}

// Dismiss cancels the notice and any pending updates.
func (n *Notice) Dismiss() {
	if n.animation != nil {
		n.animation.timer.Stop()
		*n = Notice{Clock: n.Clock}
	}
}

// Draw paints the notice if it fits and returns its visible terminal bounds.
func (n *Notice) Draw(g *gocui.Gui, w, h int) (image.Rectangle, error) {
	if a := n.animation; a != nil && !a.clock.Now().Before(a.expires) {
		n.Dismiss()
	}
	if n.animation == nil || w < n.width || h < n.height {
		err := g.DeleteView(noticePane)
		if err == gocui.ErrUnknownView {
			err = nil
		}
		return image.Rectangle{}, err
	}
	x, y := (w-n.width)/2, h/2-n.height/2
	v, err := g.SetView(noticePane, x-1, y-1, x+n.width, y+n.height)
	if err == gocui.ErrUnknownView {
		v.Frame = false
		v.ClipWideUnderlay = true
	} else if err != nil {
		return image.Rectangle{}, err
	}
	v.FgColor, v.BgColor = n.fg, n.bg
	if err == gocui.ErrUnknownView || n.dirty {
		v.Clear()
		io.WriteString(v, n.panel)
		n.dirty = false
	}
	_, err = g.SetViewOnTop(noticePane)
	return image.Rect(x, y, x+n.width, y+n.height), err
}
