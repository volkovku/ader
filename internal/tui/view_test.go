package tui

import (
	"testing"
	"time"
)

func terminalForTest(p *AppPresenter) *terminalView {
	return &terminalView{AppPresenter: p}
}

// WaitForSearch drives the same wake-and-drain loop as a terminal for
// presenter tests. A result may already be queued when the wait begins.
func WaitForSearch(t *testing.T, p *AppPresenter) SearchState {
	t.Helper()
	q := &p.events
	wake := make(chan struct{}, 1)
	q.mu.Lock()
	if q.wake != nil {
		q.mu.Unlock()
		t.Fatal("search already has an event loop")
	}
	q.wake = func() { wake <- struct{}{} }
	if len(q.pending) > 0 {
		q.wake()
	}
	q.mu.Unlock()
	defer func() {
		q.mu.Lock()
		q.wake = nil
		q.mu.Unlock()
	}()

	timeout := time.NewTimer(2 * time.Second)
	defer timeout.Stop()
	for p.SearchState().Searching {
		select {
		case <-wake:
			p.ApplyPending()
		case <-timeout.C:
			t.Fatalf("scan for %q did not finish", p.SearchState().Query)
		}
	}
	return p.SearchState()
}
