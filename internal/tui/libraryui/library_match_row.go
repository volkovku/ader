package libraryui

import (
	"ader/internal/library"
	"ader/internal/tui/bookdialog"
	"ader/internal/tui/ui"
	"fmt"
	"github.com/jroimartin/gocui"
	"github.com/mattn/go-runewidth"
	"github.com/rivo/uniseg"
	"golang.org/x/text/unicode/norm"
	"strings"
	"unicode/utf8"
)

type LibraryLabelCluster struct {
	SanitizedStart int
	SanitizedEnd   int
	DisplayStart   int
	DisplayEnd     int
}

var LibraryBookRatingFaces = [...]string{":'(", ":-(", ":-/", ":-|", ":-)", ":-D"}
var LibraryBookRatingColors = [...]int{203, 208, 178, 39, 112, 35}

func LibraryBookBodyWidth(width int) (bodyWidth int, prefix bool) {
	if width >= LibraryBookPrefixWidth+LibraryBookMinBodyWidth {
		return width - LibraryBookPrefixWidth, true
	}
	return width, false
}

func LibraryBookResultRowWindow(entry library.Entry, label library.BookLabel, width int, selected bool, scroll *LibraryResultScroll, normal, accent gocui.Attribute) string {
	bodyWidth, prefixPresent := LibraryBookBodyWidth(width)
	if bodyWidth < 0 {
		bodyWidth = 0
	}
	var row strings.Builder
	if prefixPresent {
		score, ok := entry.LibraryRating()
		prefixColor := LibraryBookNoRatingColor
		prefixText := "--- -"
		if ok && int(score) < len(LibraryBookRatingFaces) {
			prefixColor = LibraryBookRatingColors[score]
			prefixText = fmt.Sprintf("%s %c", LibraryBookRatingFaces[score], '0'+score)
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
	row.WriteString(LibraryBookBodyContent(label, bodyWidth, selected, scroll, normal, accent))
	row.WriteString("\x1b[0m")
	return " " + ui.PaneCells(row.String())
}

func LibraryBookBodyContent(label library.BookLabel, width int, selected bool, scroll *LibraryResultScroll, normal, accent gocui.Attribute) string {
	if width <= 0 {
		return ""
	}
	if selected {
		if scroll != nil && len(scroll.Clusters) > 0 {
			total := scroll.TotalWidth
			if total <= 0 {
				total = LibraryLabelClustersWidth(scroll.Display, scroll.Clusters)
			}
			if total > width {
				return LibraryBookWindowContentPrepared(scroll.Display, scroll.Clusters, scroll.Matched, total, width, scroll.Offset, selected, normal, accent)
			}
			return LibraryMatchedBookRowContentPrepared(label, scroll.Display, scroll.Clusters, scroll.Matched, width, selected, normal, accent)
		}
		display, clusters := LibraryLabelDisplayRunes(bookdialog.DisplayOpenText(label.Text))
		if len(clusters) > 0 {
			total := LibraryLabelClustersWidth(display, clusters)
			if total > width {
				start, end, used, marker := LibraryBookWindowRange(display, clusters, total, width, 0)
				matched := LibraryMatchedClusters(label, clusters[start:end])
				return LibraryBookWindowContentRange(display, clusters, matched, start, end, used, marker, width, selected, normal, accent)
			}
			return LibraryMatchedBookRowContentPrepared(label, display, clusters, nil, width, selected, normal, accent)
		}
		return LibraryDisplayRowContentPrepared(display, width, selected, normal)
	}
	return LibraryMatchedBookRowContent(label, width, selected, normal, accent)
}

func LibraryMatchedBookRow(label library.BookLabel, width int, selected bool, normal, accent gocui.Attribute) string {
	return " " + ui.PaneCells(LibraryMatchedBookRowContent(label, width, selected, normal, accent))
}

func LibraryMatchedBookRowContent(label library.BookLabel, width int, selected bool, normal, accent gocui.Attribute) string {
	display, clusters := LibraryLabelDisplayRunes(bookdialog.DisplayOpenText(label.Text))
	return LibraryMatchedBookRowContentPrepared(label, display, clusters, nil, width, selected, normal, accent)
}

func LibraryMatchedBookRowContentPrepared(label library.BookLabel, display []rune, clusters []LibraryLabelCluster, matched []bool, width int, selected bool, normal, accent gocui.Attribute) string {
	plain := func() string {
		return LibraryDisplayRowContentPrepared(display, width, selected, normal)
	}
	if len(label.Matches) == 0 {
		return plain()
	}

	displayText := string(display)
	truncated, kept := LibraryBookTruncate(displayText, width)
	truncRunes := []rune(truncated)
	accentRunes := make([]bool, len(truncRunes))
	visible := false
	markCluster := func(cluster LibraryLabelCluster) {
		displayStart, displayEnd := cluster.DisplayStart, cluster.DisplayEnd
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
			if cluster.DisplayStart >= kept {
				break
			}
			if !LibraryClusterMatched(matched, index) {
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
				if cluster.DisplayStart >= kept {
					break
				}
				if cluster.SanitizedEnd <= startRune || cluster.SanitizedStart >= endRune {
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

func LibraryDisplayRowContentPrepared(display []rune, width int, selected bool, highlight gocui.Attribute) string {
	text, _ := LibraryBookTruncate(string(display), width)
	if selected {
		text = bookdialog.HighlightOpenRow(runewidth.FillRight(text, width), highlight)
	}
	return text
}

func LibraryBookEllipsis() (string, int) {
	if runewidth.RuneWidth('…') == 2 {
		return "...", 3
	}
	return "…", 1
}

func LibraryBookTruncate(text string, width int) (result string, kept int) {
	if width <= 0 {
		return "", 0
	}
	runes := []rune(text)
	if runewidth.StringWidth(text) <= width {
		return text, len(runes)
	}
	marker, markerWidth := LibraryBookEllipsis()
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

func LibraryBookWindowRange(display []rune, clusters []LibraryLabelCluster, total, width, offset int) (start, end, used int, marker string) {
	if width <= 0 || len(clusters) == 0 {
		return 0, 0, 0, ""
	}
	if offset <= 0 {
		if total <= width {
			return 0, len(clusters), total, ""
		}
		marker, markerWidth := LibraryBookEllipsis()
		budget := width
		if markerWidth <= width {
			budget = width - markerWidth
		} else {
			marker = ""
		}
		for index, cluster := range clusters {
			clusterWidth := LibraryLabelClusterWidth(display, cluster)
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
		clusterWidth := LibraryLabelClusterWidth(display, clusters[index])
		if used+clusterWidth > width {
			break
		}
		used += clusterWidth
		end = index + 1
	}
	return start, end, used, ""
}

func LibraryBookWindowContentPrepared(display []rune, clusters []LibraryLabelCluster, matched []bool, total, width, offset int, selected bool, normal, accent gocui.Attribute) string {
	if width <= 0 || len(clusters) == 0 {
		return ""
	}
	start, end, used, marker := LibraryBookWindowRange(display, clusters, total, width, offset)
	var visibleMatched []bool
	if matched != nil {
		visibleMatched = matched[start:end]
	}
	return LibraryBookWindowContentRange(display, clusters, visibleMatched, start, end, used, marker, width, selected, normal, accent)
}

func LibraryBookWindowContentRange(display []rune, clusters []LibraryLabelCluster, matched []bool, startIndex, endIndex, used int, marker string, width int, selected bool, normal, accent gocui.Attribute) string {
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
		ensureStyle(LibraryClusterMatched(matched, index-startIndex))
		cluster := clusters[index]
		for runeIndex := cluster.DisplayStart; runeIndex < cluster.DisplayEnd && runeIndex < len(display); runeIndex++ {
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

func LibraryLabelClusterWidth(display []rune, cluster LibraryLabelCluster) int {
	start := max(0, min(cluster.DisplayStart, len(display)))
	end := max(start, min(cluster.DisplayEnd, len(display)))
	width := 0
	for _, ch := range display[start:end] {
		width += runewidth.RuneWidth(ch)
	}
	return width
}

func LibraryLabelClustersWidth(display []rune, clusters []LibraryLabelCluster) int {
	width := 0
	for _, cluster := range clusters {
		width += LibraryLabelClusterWidth(display, cluster)
	}
	return width
}

func LibraryClusterMatched(matched []bool, index int) bool {
	return index >= 0 && index < len(matched) && matched[index]
}

func LibraryMatchedClusters(label library.BookLabel, clusters []LibraryLabelCluster) []bool {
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
			if cluster.SanitizedEnd <= startRune || cluster.SanitizedStart >= endRune {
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
func LibraryLabelDisplayRunes(sanitized string) ([]rune, []LibraryLabelCluster) {
	var display []rune
	var clusters []LibraryLabelCluster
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
		clusters = append(clusters, LibraryLabelCluster{
			SanitizedStart: sanitizedRune,
			SanitizedEnd:   sanitizedRune + clusterRunes,
			DisplayStart:   start,
			DisplayEnd:     len(display),
		})
		sanitizedRune += clusterRunes
		rest = next
		state = newState
	}
	return display, clusters
}
