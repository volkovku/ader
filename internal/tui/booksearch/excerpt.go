package booksearch

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"ader/internal/history"
	"ader/internal/tui/ui"

	"github.com/rivo/uniseg"
)

func (s *SearchPresenter) excerpt(text string, match history.Bookmark) {
	const limit = 256
	selected := text[match.Start:match.End]
	start := match.Start + len(selected) - len(strings.TrimLeftFunc(selected, unicode.IsSpace))
	end := match.Start + len(strings.TrimRightFunc(selected, unicode.IsSpace))
	left, right := start, end
	for left > 0 && start-left < limit && text[left-1] != '\n' {
		left--
	}
	for left < start && !utf8.RuneStart(text[left]) {
		left++
	}
	for right < len(text) && right-end < limit && text[right] != '\n' {
		right++
	}
	for right > end && right < len(text) && !utf8.RuneStart(text[right]) {
		right--
	}
	// A regular expression can hit part of a cluster. Extend only the
	// displayed emphasis to the same boundaries used by the reader.
	clusters := uniseg.NewGraphemes(text[left:right])
	for clusters.Next() {
		from, to := clusters.Positions()
		from, to = left+from, left+to
		if from < start && to > start {
			start = from
		}
		if to >= end {
			end = to
			break
		}
		if from >= start && to-start >= limit {
			end, right = to, to
			break
		}
	}
	before, after := text[left:start], text[end:right]
	s.before = strings.Join(strings.Fields(before), " ")
	s.selected = strings.Join(strings.Fields(text[start:end]), " ")
	s.after = strings.Join(strings.Fields(after), " ")
	if s.before != "" && strings.TrimRightFunc(before, unicode.IsSpace) != before {
		s.before += " "
	}
	if s.after != "" && strings.TrimLeftFunc(after, unicode.IsSpace) != after {
		s.after = " " + s.after
	}
	s.state.Excerpt = s.before + s.selected + s.after
}

// Keep the match visible and share remaining cells between nearby context.
func (s *SearchPresenter) visibleExcerpt(width int) (before, selected, after string) {
	selected = ui.TruncatePaneText(ui.SanitizeText(s.selected), width, "…")
	room := width - ui.PaneTextWidth(selected)
	before = ui.SanitizeText(s.before)
	after = ui.SanitizeText(s.after)
	left := min(ui.PaneTextWidth(before), room/2)
	right := min(ui.PaneTextWidth(after), room-left)
	left = min(ui.PaneTextWidth(before), room-right)
	if ui.PaneTextWidth(before) > left {
		const marker = "…"
		available := left - ui.PaneTextWidth(marker)
		if available <= 0 {
			before = ""
		} else {
			clusters := uniseg.NewGraphemes(before)
			remaining := ui.PaneTextWidth(before)
			for clusters.Next() {
				remaining -= ui.PaneTextWidth(clusters.Str())
				if remaining <= available {
					_, start := clusters.Positions()
					before = marker + before[start:]
					break
				}
			}
		}
	}
	after = ui.TruncatePaneText(after, room-ui.PaneTextWidth(before), "…")
	return before, selected, after
}
