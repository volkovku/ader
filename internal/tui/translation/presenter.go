package translation

import (
	"context"
	"time"

	"ader/internal/translation"
)

const TranslationPane = "translation"

const spinnerFrames = "|/-\\"

// Result contains the translated text and source and target language codes.
type Result = translation.Result

// TranslateFunc translates the selected source text.
type TranslateFunc func(context.Context, string) (Result, error)

// State describes the current request and the outcome available to the view.
type State struct {
	Loading      bool
	SpinnerFrame int
	Result       Result
	Err          error
}

// TranslationPresenter owns a translation request for one selected passage.
type TranslationPresenter struct {
	text      string
	translate TranslateFunc
	post      func(func())
	cancel    context.CancelFunc
	state     State
}

func NewPresenter(text string, translate TranslateFunc, post func(func())) *TranslationPresenter {
	return &TranslationPresenter{text: text, translate: translate, post: post}
}

func (p *TranslationPresenter) State() State { return p.state }

// Retry requests the same passage again after a failed attempt.
func (p *TranslationPresenter) Retry() {
	if p.state.Err != nil {
		p.start()
	}
}

func (p *TranslationPresenter) Enter() { p.start() }

func (p *TranslationPresenter) start() {
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel, p.state = cancel, State{Loading: true}
	go p.animate(ctx)
	go func() {
		result, err := p.translate(ctx, p.text)
		p.post(func() {
			if ctx.Err() != nil {
				return
			}
			cancel()
			p.cancel, p.state = nil, State{Result: result, Err: err}
		})
	}()
}

func (p *TranslationPresenter) animate(ctx context.Context) {
	ticker := time.NewTicker(120 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			p.post(func() {
				if ctx.Err() == nil {
					p.state.SpinnerFrame = (p.state.SpinnerFrame + 1) % len(spinnerFrames)
				}
			})
		}
	}
}

func (*TranslationPresenter) Suspend() {}
func (*TranslationPresenter) Resume()  {}

func (p *TranslationPresenter) Exit() {
	if p.cancel != nil {
		p.cancel()
	}
	p.cancel, p.state = nil, State{}
}
