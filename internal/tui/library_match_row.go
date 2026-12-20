package tui

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"ader/internal/library"

	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
	"github.com/rivo/uniseg"
	"golang.org/x/text/unicode/norm"
)

type libraryLabelCluster struct {
	sanitizedStart int
	sanitizedEnd   int
	displayStart   int
	displayEnd     int
}

func libraryMatchedBookRow(label library.BookLabel, width int, selected bool, normal, accent gocui.Attribute) string {
	oldRow := func() string {
		return libraryDisplayRow(label.Text, width, selected, normal)
	}
	if len(label.Matches) == 0 {
		return oldRow()
	}

	sanitized := displayOpenText(label.Text)
	displayRunes, clusters := libraryLabelDisplayRunes(sanitized)
	displayText := string(displayRunes)
	truncated := runewidth.Truncate(displayText, width, "…")
	truncRunes := []rune(truncated)
	kept := len(truncRunes)
	if truncated != displayText {
		if len(truncRunes) > 0 && truncRunes[len(truncRunes)-1] == '…' {
			prefix := len(truncRunes) - 1
			if prefix <= len(displayRunes) && string(displayRunes[:prefix]) == string(truncRunes[:prefix]) {
				kept = prefix
			}
		}
	}
	accentRunes := make([]bool, len(truncRunes))
	visible := false
	for _, span := range label.Matches {
		if span.Start < 0 {
			span.Start = 0
		}
		if span.End > len(label.Text) {
			span.End = len(label.Text)
		}
		if span.Start >= span.End {
			continue
		}
		startRune := utf8.RuneCountInString(label.Text[:span.Start])
		endRune := utf8.RuneCountInString(label.Text[:span.End])
		if startRune >= endRune {
			continue
		}
		for _, cluster := range clusters {
			if cluster.sanitizedEnd <= startRune || cluster.sanitizedStart >= endRune {
				continue
			}
			displayStart, displayEnd := cluster.displayStart, cluster.displayEnd
			if displayStart < 0 || displayEnd <= displayStart {
				continue
			}
			if displayStart >= kept || displayEnd > kept {
				continue
			}
			for index := displayStart; index < displayEnd && index < len(accentRunes); index++ {
				accentRunes[index] = true
				visible = true
			}
		}
	}
	if !visible {
		return oldRow()
	}

	logical := truncated
	if selected {
		logical = runewidth.FillRight(logical, width)
	}
	var styled strings.Builder
	if selected {
		fmt.Fprintf(&styled, "\x1b[38;5;%d;7m", normal-1)
	}
	accentActive := false
	for index, ch := range []rune(logical) {
		wantAccent := index < len(accentRunes) && accentRunes[index]
		if wantAccent != accentActive {
			if selected {
				color := normal
				if wantAccent {
					color = accent
				}
				fmt.Fprintf(&styled, "\x1b[38;5;%d;7m", color-1)
			} else if wantAccent {
				fmt.Fprintf(&styled, "\x1b[38;5;%dm", accent-1)
			} else {
				styled.WriteString("\x1b[39m")
			}
			accentActive = wantAccent
		}
		styled.WriteRune(ch)
	}
	styled.WriteString("\x1b[0m")
	return " " + paneCells(styled.String())
}

// libraryLabelDisplayRunes mirrors libraryDisplayText while retaining cluster
// boundaries so original byte matches can map to visible rune regions.
func libraryLabelDisplayRunes(sanitized string) ([]rune, []libraryLabelCluster) {
	var display []rune
	var clusters []libraryLabelCluster
	sanitizedRune := 0
	rest, state := sanitized, -1
	for rest != "" {
		cluster, next, _, newState := uniseg.FirstGraphemeClusterInString(rest, state)
		clusterRunes := utf8.RuneCountInString(cluster)
		start := len(display)
		for _, ch := range norm.NFC.String(cluster) {
			if runewidth.RuneWidth(ch) == 0 {
				for _, expanded := range []rune(fmt.Sprintf("<%U>", ch)) {
					display = append(display, expanded)
				}
			} else {
				display = append(display, ch)
			}
		}
		clusters = append(clusters, libraryLabelCluster{
			sanitizedStart: sanitizedRune,
			sanitizedEnd:   sanitizedRune + clusterRunes,
			displayStart:   start,
			displayEnd:     len(display),
		})
		sanitizedRune += clusterRunes
		rest = next
		state = newState
	}
	return display, clusters
}
