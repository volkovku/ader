package translation

import (
	"context"

	"ader/internal/translation"
)

const TranslationPane = "translation"

// Result contains the translated text and source and target language codes.
type Result = translation.Result

// TranslateFunc translates the selected source text.
type TranslateFunc func(context.Context, string) (Result, error)

// State describes the current request and the outcome available to the view.
type State struct {
	Loading bool
	Result  Result
	Err     error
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

func (*TranslationPresenter) Suspend() {}
func (*TranslationPresenter) Resume()  {}

func (p *TranslationPresenter) Exit() {
	if p.cancel != nil {
		p.cancel()
	}
	p.cancel, p.state = nil, State{}
}
