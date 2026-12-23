package narration_test

import (
	"testing"

	"ader/internal/tui/narration"
	"ader/internal/tui/navigation"
)

func TestPromptCancelsOnlyOnPermanentExit(t *testing.T) {
	canceled := 0
	prompt := narration.NewPrompt(func() { canceled++ })
	var stack navigation.Stack
	stack.Push(&navigation.Route{Presenter: prompt})
	stack.Push(&navigation.Route{Presenter: narration.NewPrompt(func() {})})
	if canceled != 0 {
		t.Fatal("suspension canceled speech work")
	}
	stack.Pop()
	if canceled != 0 {
		t.Fatal("resuming the prompt canceled speech work")
	}
	stack.Pop()
	stack.Close()
	if canceled != 1 {
		t.Fatalf("prompt exit canceled its work %d times, want one", canceled)
	}
}
