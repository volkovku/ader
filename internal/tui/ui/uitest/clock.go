// Package uitest provides test controls for the terminal UI.
package uitest

import (
	"slices"
	"time"

	"ader/internal/tui/ui"
)

// Clock runs on the same thread as the notice. Advance fires due timers
// synchronously. The test controls when the UI consumes the posted updates.
type Clock struct {
	now    time.Time
	timers []*timer
}

type timer struct {
	clock *Clock
	due   time.Time
	fire  func()
}

func (c *Clock) Now() time.Time { return c.now }

func (c *Clock) AfterFunc(d time.Duration, fire func()) ui.NoticeTimer {
	t := &timer{clock: c, fire: fire}
	t.Reset(d)
	return t
}

func (t *timer) Stop() bool {
	c := t.clock
	i := slices.Index(c.timers, t)
	if i < 0 {
		return false
	}
	c.timers = slices.Delete(c.timers, i, i+1)
	return true
}

func (t *timer) Reset(d time.Duration) bool {
	active := t.Stop()
	t.due = t.clock.now.Add(d)
	t.clock.timers = append(t.clock.timers, t)
	return active
}

func (c *Clock) Advance(d time.Duration) {
	c.now = c.now.Add(d)
	for _, t := range slices.Clone(c.timers) {
		if !t.due.After(c.now) && t.Stop() {
			t.fire()
		}
	}
}
