package narration

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"ader/internal/book"
	"ader/internal/history"
	"ader/internal/piper"
	"ader/internal/tts"
	"ader/internal/tui/reader"
	"ader/internal/tui/ui"

	"github.com/jroimartin/gocui"
)

// NarrationPlayer plays prepared sentences and reports progress to the presenter.
type NarrationPlayer func(ctx context.Context, playback *piper.Playback, language string, fromOffset int,
	next func() (tts.Sentence, bool), ready func(), highlight func(tts.Source), download piper.DownloadUI) error

// NarrationAction describes playback and download confirmation controls.
type NarrationAction uint8

const (
	ToggleNarration NarrationAction = iota
	ToggleNarrationPause
	PreviousNarrationPhrase
	NextNarrationPhrase
	AllowNarrationDownload
	DeclineNarrationDownload
	CancelNarration
)

// NarrationState describes playback and the current download prompt.
type NarrationState struct {
	Active, Playing, Paused, AwaitingDownload bool
	Status, DownloadPrompt                    string
	Download                                  piper.DownloadProgress
	Highlight                                 tts.Span
}

const SynthesisSpinner = "|/-\\"
const (
	NarrationSelectionDelay = 800 * time.Millisecond
	NarrationSelectionFade  = 250 * time.Millisecond
)

type NarrationPresenter struct {
	reader      *reader.ReaderPresenter
	post        func(func())
	eligible    func() bool
	onPrompt    func(*NarrationPromptPresenter)
	followPages func() bool
	Language    string
	Engine      piper.Engine
	Play        NarrationPlayer
	Options     tts.Options
	Job         *Job
	Status      string
	Workers     sync.WaitGroup
}

func (n *NarrationPresenter) Available() bool {
	return n.Play != nil || n.Engine.Available()
}

type Job struct {
	Cancel           context.CancelFunc
	Download         *Download
	SpinnerFrame     int
	Playing          bool
	Playback         *piper.Playback
	PreviewStyle     gocui.Attribute
	PreviewReady     bool
	PreviewDeferred  bool
	PreviewScheduled bool
	PreviewDone      <-chan struct{}
	Highlight        tts.Span
	HighlightUpdate  uint64
	PhraseOffset     int
}

type Download struct {
	Confirmation chan bool
	Message      string
	Progress     piper.DownloadProgress
}

func (n *NarrationPresenter) Modal() bool {
	return n.Job != nil && !n.Job.Playing && n.Job.PreviewStyle == 0
}

func (n *NarrationPresenter) AnswerDownload(allow bool) {
	if !n.Modal() {
		return
	}
	download := n.Job.Download
	if download != nil && download.Confirmation != nil {
		download.Confirmation <- allow
		download.Confirmation = nil
		download.Message = "Preparing download…"
	}
}

func (n *NarrationPresenter) Stop() {
	if n.Job != nil {
		n.Job.Cancel()
		n.setJob(nil)
	}
	n.Status = ""
}

func (n *NarrationPresenter) Toggle() {
	if n.Job != nil {
		n.Stop()
		return
	}
	if n.reader.CurrentPage < 1 || n.reader.Visible < 1 {
		return
	}
	first := n.nextNarratableLine(n.reader.PageStarts[n.reader.CurrentPage-1])
	if first == len(n.reader.Lines) {
		n.Status = "TTS: no text from this page"
		return
	}
	offset := n.reader.Lines[first].Offset
	n.startNarration(offset, offset)
}

func (n *NarrationPresenter) TogglePause() {
	if job := n.Job; job != nil && job.Playing {
		job.Playback.SetPaused(!job.Playback.Paused())
	}
}
func (n *NarrationPresenter) SpeechOptions() tts.Options {
	options := n.Options
	options.Language = n.Language
	if options.Language == "" {
		options.Language = "und"
	}
	return options
}

func (n *NarrationPresenter) MovePhrase(step int) error {
	job := n.Job
	if job == nil || job.Download != nil {
		return nil
	}
	phrase, ok := NarrationPhrase(n.reader.SourceLines, job.PhraseOffset, step, n.SpeechOptions())
	if !ok {
		return nil
	}
	position := history.Position{Offset: phrase.Start}
	page := n.reader.PageAtPosition(position)
	if page < n.reader.CurrentPage || page >= n.reader.CurrentPage+n.reader.Visible {
		if err := n.reader.SetReadingPage(page, position); err != nil {
			return err
		}
	}
	n.previewNarration(phrase)
	return nil
}

func (n *NarrationPresenter) previewNarration(phrase tts.Span) {
	n.Stop()
	ctx, cancel := context.WithCancel(context.Background())
	job := &Job{
		Cancel: cancel, PhraseOffset: phrase.Start, Highlight: phrase, PreviewStyle: gocui.AttrReverse,
		PreviewDone: ctx.Done(),
	}
	n.setJob(job)

	n.Workers.Add(1)
	go func() {
		defer n.Workers.Done()
		timer := time.NewTimer(NarrationSelectionDelay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		n.post(func() {
			if n.Job == job {
				job.PreviewStyle = gocui.AttrUnderline
			}
		})
		timer.Reset(NarrationSelectionFade)
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		n.post(func() {
			if n.Job == job {
				job.PreviewReady = true
			}
		})
	}()
}

func (n *NarrationPresenter) attemptNarrationPreview(job *Job) {
	if n.Job != job || !job.PreviewReady || job.PreviewStyle == 0 {
		return
	}
	if !n.eligible() || n.Modal() {
		job.PreviewDeferred = true
		return
	}
	if job.PreviewDeferred {
		n.scheduleNarrationPreview(job)
		return
	}
	n.startNarrationPreview(job)
}

func (n *NarrationPresenter) scheduleNarrationPreview(job *Job) {
	if job.PreviewScheduled {
		return
	}
	job.PreviewScheduled = true
	n.Workers.Add(1)
	go func() {
		defer n.Workers.Done()
		timer := time.NewTimer(NarrationSelectionFade)
		defer timer.Stop()
		select {
		case <-job.PreviewDone:
			return
		case <-timer.C:
		}
		n.post(func() {
			if n.Job != job {
				return
			}
			job.PreviewScheduled = false
			if !job.PreviewReady || job.PreviewStyle == 0 || (!n.eligible() || n.Modal()) {
				if job.PreviewReady && job.PreviewStyle != 0 {
					job.PreviewDeferred = true
				}
				return
			}
			n.startNarrationPreview(job)
		})
	}()
}

func (n *NarrationPresenter) startNarrationPreview(job *Job) {
	if n.Job != job || !job.PreviewReady || job.PreviewStyle == 0 || (!n.eligible() || n.Modal()) {
		return
	}
	job.PreviewScheduled = false
	job.PreviewReady, job.PreviewDeferred = false, false
	phrase := job.Highlight
	n.Stop()
	_, rowStart := NarrationSourceRow(n.reader.SourceLines, phrase.Start)
	n.startNarration(rowStart, phrase.Start)
}

func (n *NarrationPresenter) startNarration(rowOffset, phraseOffset int) {
	ctx, cancel := context.WithCancel(context.Background())
	job := &Job{Cancel: cancel, PhraseOffset: phraseOffset, Playback: piper.NewPlayback()}
	n.Status = ""
	n.setJob(job)
	options := n.SpeechOptions()
	sentences := NarrationSentences(n.reader.SourceLines, rowOffset, options)
	next := func() (tts.Sentence, bool) {
		for {
			sentence, ok := sentences()
			if !ok || sentence.Source.End > phraseOffset {
				return sentence, ok
			}
		}
	}
	animation, stopAnimation := context.WithCancel(ctx)
	n.Workers.Add(2)
	go func() {
		defer n.Workers.Done()
		ticker := time.NewTicker(120 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-animation.Done():
				return
			case <-ticker.C:
				n.post(func() {
					if animation.Err() == nil && n.Job == job && job.Download == nil {
						job.SpinnerFrame = (job.SpinnerFrame + 1) % len(SynthesisSpinner)
					}
				})
			}
		}
	}()
	go func() {
		defer n.Workers.Done()
		defer cancel()
		defer stopAnimation()
		download := piper.DownloadUI{
			Confirm: func(ctx context.Context, size int64) bool {
				answer := make(chan bool, 1)
				n.post(func() {
					if n.Job == job {
						job.Download = &Download{Confirmation: answer,
							Message: fmt.Sprintf("Download %.1f MiB for TTS?", float64(size)/(1<<20))}
					}
				})
				select {
				case <-ctx.Done():
					return false
				case allow := <-answer:
					return allow
				}
			},
			Progress: func(update piper.DownloadProgress) {
				n.post(func() {
					if n.Job == job && job.Download != nil {
						job.Download.Progress = update
					}
				})
			},
			Completed: func() {
				n.post(func() {
					if n.Job == job {
						job.Download = nil
					}
				})
			},
		}
		player := n.Play
		if player == nil {
			player = playWithPiper(n.Engine)
		}
		var highlightUpdate uint64
		err := player(ctx, job.Playback, options.Language, phraseOffset, next, func() {
			stopAnimation()
			n.post(func() {
				if n.Job == job {
					job.Download = nil
					wasModal := n.Modal()
					job.Playing = true
					n.notifyPrompt(wasModal)
				}
			})
		}, func(source tts.Source) {
			highlightUpdate++
			update := highlightUpdate
			n.post(func() {
				if n.Job == job && update > job.HighlightUpdate {
					job.HighlightUpdate = update
					n.UpdateHighlight(source.Span)
				}
			})
		}, download)
		if ctx.Err() != nil {
			return
		}
		n.post(func() {
			if n.Job == job {
				n.Stop()
				if err != nil {
					n.Status = "TTS: " + ui.SanitizeText(err.Error())
				}
			}
		})
	}()
}

func playWithPiper(engine piper.Engine) NarrationPlayer {
	return func(ctx context.Context, playback *piper.Playback, language string, offset int,
		next func() (tts.Sentence, bool), ready func(), highlight func(tts.Source), download piper.DownloadUI) error {
		engine.Download = download
		return engine.Play(ctx, playback, language, offset, next, ready, highlight)
	}
}

// Build one logical source row at a time. The playback queue asks for the
// next sentence only when it has room to synthesize it.
func NarrationSentences(rows []reader.SourceLine, start int, options tts.Options) func() (tts.Sentence, bool) {
	var pending []tts.Sentence
	offset := 0
	return func() (tts.Sentence, bool) {
		for len(pending) == 0 && len(rows) > 0 {
			row := rows[0]
			rows = rows[1:]
			span := row.Span()
			base := offset
			offset += span
			from := max(0, start-base)
			text := row.NarrationText(from, span-1)
			if strings.TrimSpace(text) == "" {
				continue
			}
			kind := book.Paragraph
			switch {
			case row.Chapter || row.Subheading || row.TitleRole != reader.OrdinaryText:
				kind = book.Heading
			case row.Preformatted:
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

func (n *NarrationPresenter) UpdateHighlight(span tts.Span) {
	if span.End > span.Start {
		n.Job.PhraseOffset = span.Start
		position := history.Position{Offset: span.Start}
		page := n.reader.PageAtPosition(position)
		if page >= n.reader.CurrentPage+n.reader.Visible && page <= n.reader.TotalPages &&
			(n.followPages == nil || n.followPages()) {
			if err := n.reader.SetReadingPage(page, position); err != nil {
				n.Stop()
				n.Status = "TTS: " + ui.SanitizeText(err.Error())
				return
			}
		}
	}
	n.Job.Highlight = span
}

func NarrationSourceRow(rows []reader.SourceLine, offset int) (index, base int) {
	for index < len(rows) {
		span := rows[index].Span()
		if offset < base+span {
			break
		}
		base += span
		index++
	}
	return index, base
}

func NarrationPhrase(rows []reader.SourceLine, from, step int, options tts.Options) (tts.Span, bool) {
	index, base := NarrationSourceRow(rows, from)
	for index >= 0 && index < len(rows) {
		next := NarrationSentences(rows[index:index+1], 0, options)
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
			base += rows[index].Span()
			index++
		} else {
			index--
			if index >= 0 {
				base -= rows[index].Span()
			}
		}
	}
	return tts.Span{}, false
}

func (n *NarrationPresenter) nextNarratableLine(index int) int {
	for index < len(n.reader.Lines) && !narratable(n.reader.Lines[index]) {
		index++
	}
	return index
}

func narratable(row reader.Line) bool {
	return !row.Separator && strings.TrimSpace(row.Text) != ""
}

// Narration returns the current playback state.
func (n *NarrationPresenter) State() NarrationState {
	state := NarrationState{Status: n.Status}
	if job := n.Job; job != nil {
		state.Active, state.Playing, state.Highlight = true, job.Playing, job.Highlight
		if job.Playing {
			state.Paused = job.Playback.Paused()
		}
		if job.Download != nil {
			state.AwaitingDownload = job.Download.Confirmation != nil
			state.DownloadPrompt, state.Download = job.Download.Message, job.Download.Progress
		}
	}
	return state
}

// Connect supplies the reader, event queue, and navigation policy for playback.
// A nil followPages callback permits normal page following.
func (n *NarrationPresenter) Connect(r *reader.ReaderPresenter, post func(func()), eligible func() bool,
	onPrompt func(*NarrationPromptPresenter), followPages func() bool) {
	if n.reader != nil {
		return
	}
	n.reader, n.post, n.eligible, n.onPrompt, n.followPages = r, post, eligible, onPrompt, followPages
}

func (n *NarrationPresenter) AdvancePreview() {
	if n.Job != nil {
		n.attemptNarrationPreview(n.Job)
	}
}

func (n *NarrationPresenter) Prompt() *NarrationPromptPresenter {
	job := n.Job
	return NewPrompt(func() {
		if n.Job == job && n.Modal() {
			n.Stop()
		}
	})
}

func (n *NarrationPresenter) setJob(job *Job) {
	wasModal := n.Modal()
	n.Job = job
	n.notifyPrompt(wasModal)
}

func (n *NarrationPresenter) notifyPrompt(wasModal bool) {
	modal := n.Modal()
	if n.onPrompt == nil || wasModal == modal {
		return
	}
	if modal {
		n.onPrompt(n.Prompt())
	} else {
		n.onPrompt(nil)
	}
}
