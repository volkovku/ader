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

var libraryBookRatingFaces = [...]string{":'(", ":-(", ":-/", ":-|", ":-)", ":-D"}
var libraryBookRatingColors = [...]int{203, 208, 178, 39, 112, 35}

func libraryBookBodyWidth(width int) (bodyWidth int, prefix bool) {
	if width >= libraryBookPrefixWidth+libraryBookMinBodyWidth {
		return width - libraryBookPrefixWidth, true
	}
	return width, false
}

func libraryBookResultRowWindow(entry library.Entry, label library.BookLabel, width int, selected bool, scroll *libraryResultScroll, normal, accent gocui.Attribute) string {
	bodyWidth, prefixPresent := libraryBookBodyWidth(width)
	if bodyWidth < 0 {
		bodyWidth = 0
	}
	var row strings.Builder
	if prefixPresent {
		score, ok := entry.LibraryRating()
		prefixColor := libraryBookNoRatingColor
		prefixText := "--- -"
		if ok && int(score) < len(libraryBookRatingFaces) {
			prefixColor = libraryBookRatingColors[score]
			prefixText = fmt.Sprintf("%s %c", libraryBookRatingFaces[score], '0'+score)
		}
		if selected {
			fmt.Fprintf(&row, "\x1b[38;5;%d;7m", prefixColor)
		} else {
			fmt.Fprintf(&row, "\x1b[38;5;%dm", prefixColor)
		}
		row.WriteString(prefixText)
		if selected {
			fmt.Fprintf(&row, "\x1b[38;5;%d;7m", normal-1)
		} else {
			fmt.Fprintf(&row, "\x1b[38;5;%dm", normal-1)
		}
		row.WriteString(" | ")
	}
	row.WriteString(libraryBookBodyContent(label, bodyWidth, selected, scroll, normal, accent))
	row.WriteString("\x1b[0m")
	return " " + paneCells(row.String())
}

func libraryBookBodyContent(label library.BookLabel, width int, selected bool, scroll *libraryResultScroll, normal, accent gocui.Attribute) string {
	if width <= 0 {
		return ""
	}
	if selected {
		if scroll != nil && len(scroll.clusters) > 0 {
			total := scroll.totalWidth
			if total <= 0 {
				total = libraryLabelClustersWidth(scroll.display, scroll.clusters)
			}
			if total > width {
				return libraryBookWindowContentPrepared(scroll.display, scroll.clusters, scroll.matched, total, width, scroll.offset, selected, normal, accent)
			}
			return libraryMatchedBookRowContentPrepared(label, scroll.display, scroll.clusters, scroll.matched, width, selected, normal, accent)
		}
		display, clusters := libraryLabelDisplayRunes(displayOpenText(label.Text))
		if len(clusters) > 0 {
			total := libraryLabelClustersWidth(display, clusters)
			if total > width {
				start, end, used, marker := libraryBookWindowRange(display, clusters, total, width, 0)
				matched := libraryMatchedClusters(label, clusters[start:end])
				return libraryBookWindowContentRange(display, clusters, matched, start, end, used, marker, width, selected, normal, accent)
			}
			return libraryMatchedBookRowContentPrepared(label, display, clusters, nil, width, selected, normal, accent)
		}
		return libraryDisplayRowContentPrepared(display, width, selected, normal)
	}
	return libraryMatchedBookRowContent(label, width, selected, normal, accent)
}

func libraryMatchedBookRow(label library.BookLabel, width int, selected bool, normal, accent gocui.Attribute) string {
	return " " + paneCells(libraryMatchedBookRowContent(label, width, selected, normal, accent))
}

func libraryMatchedBookRowContent(label library.BookLabel, width int, selected bool, normal, accent gocui.Attribute) string {
	display, clusters := libraryLabelDisplayRunes(displayOpenText(label.Text))
	return libraryMatchedBookRowContentPrepared(label, display, clusters, nil, width, selected, normal, accent)
}

func libraryMatchedBookRowContentPrepared(label library.BookLabel, display []rune, clusters []libraryLabelCluster, matched []bool, width int, selected bool, normal, accent gocui.Attribute) string {
	plain := func() string {
		return libraryDisplayRowContentPrepared(display, width, selected, normal)
	}
	if len(label.Matches) == 0 {
		return plain()
	}

	displayText := string(display)
	truncated, kept := libraryBookTruncate(displayText, width)
	truncRunes := []rune(truncated)
	accentRunes := make([]bool, len(truncRunes))
	visible := false
	markCluster := func(cluster libraryLabelCluster) {
		displayStart, displayEnd := cluster.displayStart, cluster.displayEnd
		if displayStart < 0 || displayEnd <= displayStart {
			return
		}
		if displayStart >= kept || displayEnd > kept {
			return
		}
		for index := displayStart; index < displayEnd && index < len(accentRunes); index++ {
			accentRunes[index] = true
			visible = true
		}
	}
	if matched != nil {
		for index, cluster := range clusters {
			if cluster.displayStart >= kept {
				break
			}
			if !libraryClusterMatched(matched, index) {
				continue
			}
			markCluster(cluster)
		}
	} else {
		for _, span := range label.Matches {
			start, end := span.Start, span.End
			if start < 0 {
				start = 0
			}
			if start > len(label.Text) {
				start = len(label.Text)
			}
			if end > len(label.Text) {
				end = len(label.Text)
			}
			if start >= end {
				continue
			}
			startRune := utf8.RuneCountInString(label.Text[:start])
			endRune := utf8.RuneCountInString(label.Text[:end])
			if startRune >= endRune {
				continue
			}
			for _, cluster := range clusters {
				if cluster.displayStart >= kept {
					break
				}
				if cluster.sanitizedEnd <= startRune || cluster.sanitizedStart >= endRune {
					continue
				}
				markCluster(cluster)
			}
		}
	}
	if !visible {
		return plain()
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
	return styled.String()
}

func libraryDisplayRowContentPrepared(display []rune, width int, selected bool, highlight gocui.Attribute) string {
	text, _ := libraryBookTruncate(string(display), width)
	if selected {
		text = highlightOpenRow(runewidth.FillRight(text, width), highlight)
	}
	return text
}

func libraryBookEllipsis() (string, int) {
	if runewidth.RuneWidth('…') == 2 {
		return "...", 3
	}
	return "…", 1
}

func libraryBookTruncate(text string, width int) (result string, kept int) {
	if width <= 0 {
		return "", 0
	}
	runes := []rune(text)
	if runewidth.StringWidth(text) <= width {
		return text, len(runes)
	}
	marker, markerWidth := libraryBookEllipsis()
	budget := width
	if markerWidth <= width {
		budget = width - markerWidth
	} else {
		marker = ""
	}
	used := 0
	for kept < len(runes) {
		runeWidth := runewidth.RuneWidth(runes[kept])
		if used+runeWidth > budget {
			break
		}
		used += runeWidth
		kept++
	}
	return string(runes[:kept]) + marker, kept
}

func libraryBookWindowRange(display []rune, clusters []libraryLabelCluster, total, width, offset int) (start, end, used int, marker string) {
	if width <= 0 || len(clusters) == 0 {
		return 0, 0, 0, ""
	}
	if offset <= 0 {
		if total <= width {
			return 0, len(clusters), total, ""
		}
		marker, markerWidth := libraryBookEllipsis()
		budget := width
		if markerWidth <= width {
			budget = width - markerWidth
		} else {
			marker = ""
		}
		for index, cluster := range clusters {
			clusterWidth := libraryLabelClusterWidth(display, cluster)
			if used+clusterWidth > budget {
				break
			}
			used += clusterWidth
			end = index + 1
		}
		if marker != "" {
			used += markerWidth
		}
		return 0, end, used, marker
	}
	start = min(offset, len(clusters))
	end = start
	for index := start; index < len(clusters); index++ {
		clusterWidth := libraryLabelClusterWidth(display, clusters[index])
		if used+clusterWidth > width {
			break
		}
		used += clusterWidth
		end = index + 1
	}
	return start, end, used, ""
}

func libraryBookWindowContentPrepared(display []rune, clusters []libraryLabelCluster, matched []bool, total, width, offset int, selected bool, normal, accent gocui.Attribute) string {
	if width <= 0 || len(clusters) == 0 {
		return ""
	}
	start, end, used, marker := libraryBookWindowRange(display, clusters, total, width, offset)
	var visibleMatched []bool
	if matched != nil {
		visibleMatched = matched[start:end]
	}
	return libraryBookWindowContentRange(display, clusters, visibleMatched, start, end, used, marker, width, selected, normal, accent)
}

func libraryBookWindowContentRange(display []rune, clusters []libraryLabelCluster, matched []bool, startIndex, endIndex, used int, marker string, width int, selected bool, normal, accent gocui.Attribute) string {
	var body strings.Builder
	styled := false
	accentActive := false
	ensureStyle := func(wantAccent bool) {
		if styled && wantAccent == accentActive {
			return
		}
		color := normal
		if wantAccent {
			color = accent
		}
		if selected {
			fmt.Fprintf(&body, "\x1b[38;5;%d;7m", color-1)
		} else {
			fmt.Fprintf(&body, "\x1b[38;5;%dm", color-1)
		}
		accentActive = wantAccent
		styled = true
	}
	for index := startIndex; index < endIndex; index++ {
		ensureStyle(libraryClusterMatched(matched, index-startIndex))
		cluster := clusters[index]
		for runeIndex := cluster.displayStart; runeIndex < cluster.displayEnd && runeIndex < len(display); runeIndex++ {
			body.WriteRune(display[runeIndex])
		}
	}
	if marker != "" {
		ensureStyle(false)
		body.WriteString(marker)
	}
	if selected && used < width {
		ensureStyle(false)
		body.WriteString(strings.Repeat(" ", width-used))
	}
	return body.String()
}

func libraryLabelClusterWidth(display []rune, cluster libraryLabelCluster) int {
	start := max(0, min(cluster.displayStart, len(display)))
	end := max(start, min(cluster.displayEnd, len(display)))
	width := 0
	for _, ch := range display[start:end] {
		width += runewidth.RuneWidth(ch)
	}
	return width
}

func libraryLabelClustersWidth(display []rune, clusters []libraryLabelCluster) int {
	width := 0
	for _, cluster := range clusters {
		width += libraryLabelClusterWidth(display, cluster)
	}
	return width
}

func libraryClusterMatched(matched []bool, index int) bool {
	return index >= 0 && index < len(matched) && matched[index]
}

func libraryMatchedClusters(label library.BookLabel, clusters []libraryLabelCluster) []bool {
	if len(label.Matches) == 0 || len(clusters) == 0 {
		return nil
	}
	matched := make([]bool, len(clusters))
	any := false
	for _, span := range label.Matches {
		start, end := span.Start, span.End
		if start < 0 {
			start = 0
		}
		if start > len(label.Text) {
			start = len(label.Text)
		}
		if end > len(label.Text) {
			end = len(label.Text)
		}
		if start >= end {
			continue
		}
		startRune := utf8.RuneCountInString(label.Text[:start])
		endRune := utf8.RuneCountInString(label.Text[:end])
		if startRune >= endRune {
			continue
		}
		for index, cluster := range clusters {
			if cluster.sanitizedEnd <= startRune || cluster.sanitizedStart >= endRune {
				continue
			}
			matched[index] = true
			any = true
		}
	}
	if !any {
		return nil
	}
	return matched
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
