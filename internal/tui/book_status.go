package tui

import (
	"fmt"
	"runtime/debug"
	"strings"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

func buildVersion() string {
	info, _ := debug.ReadBuildInfo()
	if info == nil {
		return "dev"
	}
	if version := info.Main.Version; version != "" && version != "(devel)" {
		return version
	}
	var revision string
	var modified bool
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			revision = setting.Value
		case "vcs.modified":
			modified = setting.Value == "true"
		}
	}
	if revision == "" {
		return "dev"
	}
	version := "dev-" + revision[:min(7, len(revision))]
	if modified {
		version += "-dirty"
	}
	return version
}

func bookStatusLabel(author, title, filename string) string {
	title = strings.TrimSpace(displayOpenText(title))
	if title == "" {
		title = displayOpenText(filename)
	}
	author = strings.TrimSpace(displayOpenText(author))
	if author == "" {
		return title
	}
	return author + " · " + title
}

func (r *reader) drawBookStatus(g *gocui.Gui, theme Theme, show bool) error {
	const name = "book-status"
	if !show {
		if err := g.DeleteView(name); err != nil && err != gocui.ErrUnknownView {
			return err
		}
		return nil
	}
	w, h := g.Size()
	view, err := g.SetView(name, -1, h-2, w, h)
	if err != nil && err != gocui.ErrUnknownView {
		return err
	}
	view.Frame = false
	view.FgColor, view.BgColor = theme.QuotationColor, theme.Background
	view.Clear()
	fmt.Fprint(view, paneCells(r.bookStatusLine(w)))
	return nil
}

func (r *reader) bookStatusLine(width int) string {
	if r.narration.status != "" {
		return runewidth.Truncate(r.narration.status, width, "…")
	}
	if job := r.narration.job; job != nil && job.playing {
		state, action := "playing", "Pause"
		if job.playback.Paused() {
			state, action = "paused", "Resume"
		}
		keys := "s Stop · Space " + action + " · Tab/Shift+Tab"
		label := "TTS: " + state + " · " + keys + " Next/Prev"
		if runewidth.StringWidth(label) <= width {
			return label
		}
		return runewidth.Truncate(keys, width, "…")
	}
	const hint = "? - help"
	version := "Adre " + r.version
	if width < len(hint)+2 {
		version = runewidth.Truncate(version, width, "…")
		return strings.Repeat(" ", width-runewidth.StringWidth(version)) + version
	}
	center := (width - len(hint)) / 2
	hintEnd := center + len(hint)
	label := runewidth.Truncate(r.bookLabel, max(0, center-1), "…")
	version = runewidth.Truncate(version, max(0, width-hintEnd-1), "…")
	return runewidth.FillRight(label, center) + hint +
		strings.Repeat(" ", width-hintEnd-runewidth.StringWidth(version)) + version
}
