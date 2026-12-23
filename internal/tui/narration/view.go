package narration

import (
	"fmt"
	"strings"

	"ader/internal/piper"
	"ader/internal/tui/navigation"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

const NarrationDialogView = "narration-dialog"

type NarrationView struct {
	navigation.View
}

func (job *Job) SynthesisMessage() string {
	return fmt.Sprintf("%c Synthesizing speech…", SynthesisSpinner[job.SpinnerFrame])
}

func (d *Download) Content(width, height int) []string {
	lines := make([]string, (height-1)/2)
	if d.Progress.Total == 0 {
		return append(lines, d.Message)
	}
	progress := d.Progress
	percent := ClampDownloadPercent(progress)
	suffix := fmt.Sprintf(" %d%%", percent)
	cells := max(0, width-len(suffix)-2)
	filled := cells * percent / 100
	bar := " " + strings.Repeat("▓", filled) + strings.Repeat("░", cells-filled) + suffix + " "
	if height == 1 {
		return []string{bar}
	}
	title := "Downloading Piper"
	if progress.Installing {
		title = "Installing Piper"
	}
	status := fmt.Sprintf("%s (%.1f/%.1f MiB)", title, float64(progress.Received)/(1<<20), float64(progress.Total)/(1<<20))
	if estimate := progress.TransferEstimate(); estimate != "" {
		switch {
		case width >= runewidth.StringWidth(status)+runewidth.StringWidth(estimate)+4:
			status += " · " + estimate
		case width >= runewidth.StringWidth(title)+runewidth.StringWidth(estimate)+4:
			status = title + " · " + estimate
		default:
			status = estimate
		}
	}
	return append(lines[:min(1, len(lines))], status, bar)
}

func ClampDownloadPercent(progress piper.DownloadProgress) int {
	return int(min(100, max(0, progress.Received*100/progress.Total)))
}

func (v NarrationView) Draw(g *gocui.Gui, theme ui.Theme, n *NarrationPresenter) error {
	if !n.Modal() {
		if current := g.CurrentView(); current != nil && current.Name() == NarrationDialogView {
			if _, err := g.SetCurrentView("status"); err != nil {
				return err
			}
		}
		return ui.DeleteDialogPane(g, NarrationDialogView)
	}
	job := n.Job
	title := "[Speech]"
	content := Download{}
	if job.Download == nil {
		content.Message = job.SynthesisMessage()
	} else {
		title = "[Speech resources]"
		content = *job.Download
	}
	footer := " Esc Cancel "
	if content.Confirmation != nil {
		footer = " y Download  n Decline  Esc Cancel "
	}
	w, h := g.Size()
	width, height := min(w, 54), min(h, 5)
	if content.Progress.Total > 0 {
		height = min(h, 6)
		width = min(w, 76)
	}
	var view *gocui.View
	var err error
	padding := ""
	if width < 12 || height < 4 {
		if err := ui.DeleteDialogPane(g, NarrationDialogView); err != nil {
			return err
		}
		view, err = g.SetView(NarrationDialogView, -1, -1, w, h)
		if err != nil && err != gocui.ErrUnknownView {
			return err
		}
		view.Frame = false
		view.FgColor, view.BgColor = theme.FooterText, theme.FooterBackground
		content.Message = strings.TrimSpace(footer) + " · " + content.Message
	} else {
		view, err = ui.DialogPane(g, NarrationDialogView, title, footer,
			(w-width)/2, (h-height)/2, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor)
		if err != nil {
			return err
		}
		padding = " "
	}
	columns, rows := view.Size()
	lines := content.Content(columns, rows)
	for i, line := range lines {
		if content.Progress.Total == 0 || i != len(lines)-1 {
			line = padding + line
		}
		fmt.Fprintln(view, ui.PaneCells(runewidth.Truncate(line, columns, "")))
	}
	_, err = g.SetCurrentView(NarrationDialogView)
	return err
}

func (v NarrationView) Bind(bind ui.Bind, input func(NarrationAction) error) error {
	return ui.BindActions(bind, NarrationDialogView, func(_ *gocui.Gui, action NarrationAction) error {
		return input(action)
	}, []ui.KeyAction[NarrationAction]{
		{Key: 'y', Action: AllowNarrationDownload},
		{Key: 'n', Action: DeclineNarrationDownload},
		{Key: gocui.KeyEsc, Action: CancelNarration},
		{Key: gocui.KeyCtrlC, Action: CancelNarration},
	})
}

func (v NarrationView) BindPlayback(bind ui.Bind, input func(NarrationAction) error) error {
	return ui.BindActions(bind, "", func(_ *gocui.Gui, action NarrationAction) error {
		return input(action)
	}, []ui.KeyAction[NarrationAction]{
		{Key: 's', Action: ToggleNarration},
		{Key: gocui.KeySpace, Action: ToggleNarrationPause},
		{Key: gocui.KeyTab, Action: NextNarrationPhrase},
		{Key: gocui.KeyBacktab, Action: PreviousNarrationPhrase},
	})
}
