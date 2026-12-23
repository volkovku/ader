package narration

// NarrationPromptPresenter owns the lifetime of a speech confirmation or synthesis prompt.
type NarrationPromptPresenter struct{ cancel func() }

// NewPrompt accepts the cleanup for work owned by the prompt.
func NewPrompt(cancel func()) *NarrationPromptPresenter {
	return &NarrationPromptPresenter{cancel: cancel}
}

func (p *NarrationPromptPresenter) Enter()   {}
func (p *NarrationPromptPresenter) Suspend() {}
func (p *NarrationPromptPresenter) Resume()  {}
func (p *NarrationPromptPresenter) Exit() {
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
}
