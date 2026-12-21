package tui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"ader/internal/book"
	"ader/internal/history"
	"ader/internal/piper"
	"ader/internal/tts"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
)

const narrationDialogView = "narration-dialog"
const synthesisSpinner = "|/-\\"
const (
	narrationSelectionDelay = 800 * time.Millisecond
	narrationSelectionFade  = 250 * time.Millisecond
)

type narration struct {
	engine  piper.Engine
	options tts.Options
	job     *narrationJob
	status  string
	workers sync.WaitGroup
}

type narrationJob struct {
	cancel           context.CancelFunc
	download         *narrationDownload
	spinnerFrame     int
	playing          bool
	playback         *piper.Playback
	previewStyle     gocui.Attribute
	previewReady     bool
	previewDeferred  bool
	previewScheduled bool
	previewDone      <-chan struct{}
	highlight        tts.Span
	highlightUpdate  uint64
	phraseOffset     int
}

func (job *narrationJob) synthesisMessage() string {
	return fmt.Sprintf("%c Synthesizing speech…", synthesisSpinner[job.spinnerFrame])
}

type narrationDownload struct {
	confirmation chan bool
	message      string
	progress     piper.DownloadProgress
}

func (d *narrationDownload) content(width, height int) []string {
	lines := make([]string, (height-1)/2)
	if d.progress.Total == 0 {
		return append(lines, d.message)
	}
	progress := d.progress
	percent := clampDownloadPercent(progress)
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

func clampDownloadPercent(progress piper.DownloadProgress) int {
	return int(min(100, max(0, progress.Received*100/progress.Total)))
}

func (n *narration) modal() bool {
	return n.job != nil && !n.job.playing && n.job.previewStyle == 0
}

func (r *reader) withoutNarrationModal(handler func(*gocui.Gui, *gocui.View) error) func(*gocui.Gui, *gocui.View) error {
	return func(g *gocui.Gui, v *gocui.View) error {
		if r.libraryScreen == nil && r.opener.libraryAdd == nil && (r.narration.modal() || (v != nil && v.Name() == narrationDialogView)) {
			return nil
		}
		return handler(g, v)
	}
}

func (r *reader) answerNarrationDownload(allow bool) {
	if !r.narration.modal() {
		return
	}
	download := r.narration.job.download
	if download != nil && download.confirmation != nil {
		download.confirmation <- allow
		download.confirmation = nil
		download.message = "Preparing download…"
	}
}

func (r *reader) bindNarrationDialog(g *gocui.Gui) error {
	for _, binding := range []struct {
		key    any
		action func()
	}{
		{'y', func() { r.answerNarrationDownload(true) }},
		{'n', func() { r.answerNarrationDownload(false) }},
		{gocui.KeyEsc, r.narration.stop},
		{gocui.KeyCtrlC, r.narration.stop},
	} {
		action := binding.action
		if err := g.SetKeybinding(narrationDialogView, binding.key, gocui.ModNone, func(*gocui.Gui, *gocui.View) error {
			action()
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func (r *reader) drawNarrationDialog(g *gocui.Gui, theme Theme) error {
	if !r.narration.modal() {
		if current := g.CurrentView(); current != nil && current.Name() == narrationDialogView {
			if _, err := g.SetCurrentView("status"); err != nil {
				return err
			}
		}
		return deleteDialogPane(g, narrationDialogView)
	}
	job := r.narration.job
	title := "[Speech]"
	content := narrationDownload{}
	if job.download == nil {
		content.message = job.synthesisMessage()
	} else {
		title = "[Speech resources]"
		content = *job.download
	}
	footer := " Esc Cancel "
	if content.confirmation != nil {
		footer = " y Download  n Decline  Esc Cancel "
	}
	w, h := g.Size()
	width, height := min(w, 54), min(h, 5)
	if content.progress.Total > 0 {
		height = min(h, 6)
		width = min(w, 76)
	}
	var view *gocui.View
	var err error
	padding := ""
	if width < 12 || height < 4 {
		if err := deleteDialogPane(g, narrationDialogView); err != nil {
			return err
		}
		view, err = g.SetView(narrationDialogView, -1, -1, w, h)
		if err != nil && err != gocui.ErrUnknownView {
			return err
		}
		view.Frame = false
		view.FgColor, view.BgColor = theme.FooterText, theme.FooterBackground
		content.message = strings.TrimSpace(footer) + " · " + content.message
	} else {
		view, err = dialogPane(g, narrationDialogView, title, footer,
			(w-width)/2, (h-height)/2, width, height, theme.FooterText, theme.FooterBackground, theme.FocusColor)
		if err != nil {
			return err
		}
		padding = " "
	}
	columns, rows := view.Size()
	lines := content.content(columns, rows)
	for i, line := range lines {
		if content.progress.Total == 0 || i != len(lines)-1 {
			line = padding + line
		}
		fmt.Fprintln(view, paneCells(runewidth.Truncate(line, columns, "")))
	}
	_, err = g.SetCurrentView(narrationDialogView)
	return err
}

func (n *narration) stop() {
	if n.job != nil {
		n.job.cancel()
		n.job = nil
	}
	n.status = ""
}

func (r *reader) toggleNarration(g *gocui.Gui, _ *gocui.View) error {
	n := &r.narration
	if n.job != nil {
		n.stop()
		return nil
	}
	if r.currentPage < 1 || r.visible < 1 {
		return nil
	}
	first := r.nextNarratableLine(r.pageStarts[r.currentPage-1])
	if first == len(r.lines) {
		n.status = "TTS: no text from this page"
		return nil
	}
	offset := r.lines[first].offset
	r.startNarration(g, offset, offset)
	return nil
}

func (r *reader) toggleNarrationPause(g *gocui.Gui, v *gocui.View) error {
	if r.libraryScreen != nil {
		r.editLibraryScreen(gocui.KeySpace, 0, g)
		return nil
	}
	if modal := r.opener.libraryAdd; modal != nil {
		modal.edit(gocui.KeySpace, 0)
		return nil
	}
	if r.chapterModal != nil {
		if !r.helpOpen && !r.narration.modal() {
			r.editChapterSearch(v, gocui.KeySpace, 0, gocui.ModNone)
		}
		return nil
	}
	if r.opener.active {
		return nil
	}
	job := r.narration.job
	if job != nil && job.playing && !r.helpOpen && r.themePicker == nil {
		job.playback.SetPaused(!job.playback.Paused())
	}
	return nil
}

func (r *reader) narrationOptions() tts.Options {
	options := r.narration.options
	options.Language = r.bookLanguage
	if options.Language == "" {
		options.Language = "und"
	}
	return options
}

func (r *reader) seekNarration(g *gocui.Gui, step int) error {
	job := r.narration.job
	if job == nil || job.download != nil || r.opener.active || r.chapterModal != nil || r.helpOpen || r.themePicker != nil {
		return nil
	}
	phrase, ok := narrationPhrase(r.sourceLines, job.phraseOffset, step, r.narrationOptions())
	if !ok {
		return nil
	}
	position := history.Position{Offset: phrase.Start}
	page := r.pageAtPosition(position)
	if page < r.currentPage || page >= r.currentPage+r.visible {
		if err := r.setReadingPage(page, position); err != nil {
			return err
		}
	}
	r.previewNarration(g, phrase)
	return nil
}

func (r *reader) previewNarration(g *gocui.Gui, phrase tts.Span) {
	n := &r.narration
	n.stop()
	ctx, cancel := context.WithCancel(context.Background())
	job := &narrationJob{
		cancel: cancel, phraseOffset: phrase.Start, highlight: phrase, previewStyle: gocui.AttrReverse,
		previewDone: ctx.Done(),
	}
	n.job = job

	n.workers.Add(1)
	go func() {
		defer n.workers.Done()
		timer := time.NewTimer(narrationSelectionDelay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		g.Update(func(*gocui.Gui) error {
			if n.job == job {
				job.previewStyle = gocui.AttrUnderline
			}
			return nil
		})
		timer.Reset(narrationSelectionFade)
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		g.Update(func(*gocui.Gui) error {
			if n.job == job {
				job.previewReady = true
			}
			return nil
		})
	}()
}

func (r *reader) narrationPreviewEligible() bool {
	return r.chapterModal == nil && !r.opener.active && r.opener.libraryAdd == nil &&
		r.libraryScreen == nil && r.themePicker == nil && !r.helpOpen && !r.narration.modal()
}

func (r *reader) attemptNarrationPreview(g *gocui.Gui, job *narrationJob) {
	n := &r.narration
	if g == nil || n.job != job || !job.previewReady || job.previewStyle == 0 {
		return
	}
	if !r.narrationPreviewEligible() {
		job.previewDeferred = true
		return
	}
	if job.previewDeferred {
		r.scheduleNarrationPreview(g, job)
		return
	}
	r.startNarrationPreview(g, job)
}

func (r *reader) scheduleNarrationPreview(g *gocui.Gui, job *narrationJob) {
	if job.previewScheduled {
		return
	}
	job.previewScheduled = true
	n := &r.narration
	n.workers.Add(1)
	go func() {
		defer n.workers.Done()
		timer := time.NewTimer(narrationSelectionFade)
		defer timer.Stop()
		select {
		case <-job.previewDone:
			return
		case <-timer.C:
		}
		g.Update(func(*gocui.Gui) error {
			if n.job != job {
				return nil
			}
			job.previewScheduled = false
			if !job.previewReady || job.previewStyle == 0 || !r.narrationPreviewEligible() {
				if job.previewReady && job.previewStyle != 0 {
					job.previewDeferred = true
				}
				return nil
			}
			r.startNarrationPreview(g, job)
			return nil
		})
	}()
}

func (r *reader) startNarrationPreview(g *gocui.Gui, job *narrationJob) {
	n := &r.narration
	if g == nil || n.job != job || !job.previewReady || job.previewStyle == 0 || !r.narrationPreviewEligible() {
		return
	}
	job.previewScheduled = false
	job.previewReady, job.previewDeferred = false, false
	phrase := job.highlight
	n.stop()
	_, rowStart := narrationSourceRow(r.sourceLines, phrase.Start)
	r.startNarration(g, rowStart, phrase.Start)
}

func (r *reader) startNarration(g *gocui.Gui, rowOffset, phraseOffset int) {
	n := &r.narration
	ctx, cancel := context.WithCancel(context.Background())
	job := &narrationJob{cancel: cancel, phraseOffset: phraseOffset, playback: piper.NewPlayback()}
	n.job, n.status = job, ""
	options := r.narrationOptions()
	sentences := narrationSentences(r.sourceLines, rowOffset, options)
	next := func() (tts.Sentence, bool) {
		for {
			sentence, ok := sentences()
			if !ok || sentence.Source.End > phraseOffset {
				return sentence, ok
			}
		}
	}
	animation, stopAnimation := context.WithCancel(ctx)
	n.workers.Add(2)
	go func() {
		defer n.workers.Done()
		ticker := time.NewTicker(120 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-animation.Done():
				return
			case <-ticker.C:
				g.Update(func(*gocui.Gui) error {
					if animation.Err() == nil && n.job == job && job.download == nil {
						job.spinnerFrame = (job.spinnerFrame + 1) % len(synthesisSpinner)
					}
					return nil
				})
			}
		}
	}()
	go func() {
		defer n.workers.Done()
		defer cancel()
		defer stopAnimation()
		engine := n.engine
		engine.Download = piper.DownloadUI{
			Confirm: func(ctx context.Context, size int64) bool {
				answer := make(chan bool, 1)
				g.Update(func(*gocui.Gui) error {
					if n.job == job {
						job.download = &narrationDownload{confirmation: answer,
							message: fmt.Sprintf("Download %.1f MiB for TTS?", float64(size)/(1<<20))}
					}
					return nil
				})
				select {
				case <-ctx.Done():
					return false
				case allow := <-answer:
					return allow
				}
			},
			Progress: func(update piper.DownloadProgress) {
				g.Update(func(*gocui.Gui) error {
					if n.job == job && job.download != nil {
						job.download.progress = update
					}
					return nil
				})
			},
			Completed: func() {
				g.Update(func(*gocui.Gui) error {
					if n.job == job {
						job.download = nil
					}
					return nil
				})
			},
		}
		var highlightUpdate uint64
		err := engine.Play(ctx, job.playback, options.Language, phraseOffset, next, func() {
			stopAnimation()
			g.Update(func(*gocui.Gui) error {
				if n.job == job {
					job.download = nil
					job.playing = true
				}
				return nil
			})
		}, func(source tts.Source) {
			highlightUpdate++
			update := highlightUpdate
			g.Update(func(*gocui.Gui) error {
				if n.job == job && update > job.highlightUpdate {
					job.highlightUpdate = update
					r.updateNarrationHighlight(source.Span)
				}
				return nil
			})
		})
		if ctx.Err() != nil {
			return
		}
		g.Update(func(*gocui.Gui) error {
			if n.job == job {
				n.stop()
				if err != nil {
					n.status = "TTS: " + displayOpenText(err.Error())
				}
			}
			return nil
		})
	}()
}

// Build one logical source row at a time. The playback queue asks for the
// next sentence only when it has room to synthesize it.
func narrationSentences(rows []sourceLine, start int, options tts.Options) func() (tts.Sentence, bool) {
	var pending []tts.Sentence
	offset := 0
	return func() (tts.Sentence, bool) {
		for len(pending) == 0 && len(rows) > 0 {
			row := rows[0]
			rows = rows[1:]
			span := row.span()
			base := offset
			offset += span
			from := max(0, start-base)
			text := row.narrationText(from, span-1)
			if strings.TrimSpace(text) == "" {
				continue
			}
			kind := book.Paragraph
			switch {
			case row.chapter || row.subheading || row.titleRole != ordinaryText:
				kind = book.Heading
			case row.preformatted:
				kind = book.Preformatted
			}
			passage := &book.Book{
				Contents: []book.Block{{Kind: kind, Inlines: []book.Inline{{Text: text}}}},
			}
			pending = tts.Build(passage, options).Sentences
			for i := range pending {
				pending[i].Source = tts.Source{Span: tts.Span{
					Start: base + from + pending[i].Source.Start,
					End:   base + from + pending[i].Source.End,
				}}
			}
		}
		if len(pending) == 0 {
			return tts.Sentence{}, false
		}
		sentence := pending[0]
		pending = pending[1:]
		return sentence, true
	}
}

func (r *reader) updateNarrationHighlight(span tts.Span) {
	if span.End > span.Start {
		r.narration.job.phraseOffset = span.Start
		position := history.Position{Offset: span.Start}
		page := r.pageAtPosition(position)
		if page >= r.currentPage+r.visible && page <= r.totalPages {
			if err := r.setReadingPage(page, position); err != nil {
				r.narration.stop()
				r.narration.status = "TTS: " + displayOpenText(err.Error())
				return
			}
		}
	}
	r.narration.job.highlight = span
}

func narrationSourceRow(rows []sourceLine, offset int) (index, base int) {
	for index < len(rows) {
		span := rows[index].span()
		if offset < base+span {
			break
		}
		base += span
		index++
	}
	return index, base
}

func narrationPhrase(rows []sourceLine, from, step int, options tts.Options) (tts.Span, bool) {
	index, base := narrationSourceRow(rows, from)
	for index >= 0 && index < len(rows) {
		next := narrationSentences(rows[index:index+1], 0, options)
		var previous tts.Span
		for sentence, ok := next(); ok; sentence, ok = next() {
			for _, relative := range piper.PhraseSpans(sentence) {
				phrase := tts.Span{Start: base + relative.Start, End: base + relative.End}
				if step > 0 && phrase.Start > from {
					return phrase, true
				}
				if step < 0 && phrase.Start < from {
					previous = phrase
				}
			}
		}
		if previous.End > previous.Start {
			return previous, true
		}
		if step > 0 {
			base += rows[index].span()
			index++
		} else {
			index--
			if index >= 0 {
				base -= rows[index].span()
			}
		}
	}
	return tts.Span{}, false
}

func (r *reader) nextNarratableLine(index int) int {
	for index < len(r.lines) && !narratable(r.lines[index]) {
		index++
	}
	return index
}

func narratable(row line) bool {
	return !row.separator && strings.TrimSpace(row.text) != ""
}

func (row sourceLine) narrationText(start, end int) string {
	if start >= end {
		return ""
	}
	if len(row.insertions) == 0 {
		return row.text[start:end]
	}
	var text strings.Builder
	for i, r := range row.text {
		pos := row.logicalOffset(i)
		if pos >= end {
			break
		}
		size := utf8.RuneLen(r)
		logicalSize := row.logicalOffset(i+size) - pos
		if pos >= start && logicalSize > 0 {
			if logicalSize != size && unicode.IsSpace(r) {
				text.WriteByte(' ')
			} else {
				text.WriteRune(r)
			}
		}
	}
	return text.String()
}
