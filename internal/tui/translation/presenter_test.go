package translation_test

import (
	"context"
	"testing"
	"time"

	"ader/internal/tui/translation"
)

func TestTranslationExitDiscardsQueuedCompletion(t *testing.T) {
	queue := make(chan func(), 1)
	p := translation.NewPresenter("Good morning", func(context.Context, string) (translation.Result, error) {
		return translation.Result{Text: "Доброе утро", Source: "en", Target: "ru"}, nil
	}, func(event func()) { queue <- event })
	p.Enter()
	select {
	case complete := <-queue:
		p.Exit()
		complete()
	case <-time.After(time.Second):
		t.Fatal("translation did not deliver a completion")
	}
	if got := p.State().Result.Text; got != "" {
		t.Fatalf("closed route accepted a queued result: %q", got)
	}
}
