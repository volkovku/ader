package library

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"
)

// MatchSpan identifies [Start, End) byte offsets in the original UTF-8 label.
type MatchSpan struct {
	Start, End int
}

type BookLabel struct {
	Text    string
	Matches []MatchSpan
}

type bookLabelTerm struct {
	text   string
	runes  []rune
	prefix bool
	limit  int
}

type BookLabelMatcher struct {
	scope        BookScope
	terms        []bookLabelTerm
	groupKey     string
	groupMatches [][2]int // Half-open rune offsets in the normalized selected name.
}

type labelColumn struct {
	word       string
	runes      []rune
	allLetters bool
	start      int // Byte offsets in the scanned field text.
	end        int
	field      int
}

type labelFieldColumns struct {
	first int
	count int
}

type bookLabelScratch struct {
	assignment searchAssignmentScratch
	fields     []entrySearchField
	searched   []entrySearchField
	columns    []labelColumn
	groups     []labelFieldColumns
}

func NewBookLabelMatcher(ctx context.Context, query string, scope BookScope, group string) (*BookLabelMatcher, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	parsed, err := parseSearchQuery(ctx, query)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	matcher := &BookLabelMatcher{scope: scope}
	for index, term := range parsed.terms {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		runeCount, allLetters, err := scanTokenProperties(ctx, term)
		if err != nil {
			return nil, err
		}
		limit := 0
		if allLetters {
			switch {
			case runeCount >= 8:
				limit = 2
			case runeCount >= 4:
				limit = 1
			}
		}
		matcher.terms = append(matcher.terms, bookLabelTerm{
			text:   term,
			runes:  []rune(term),
			prefix: parsed.lastPrefix && allLetters && index == len(parsed.terms)-1,
			limit:  limit,
		})
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if (scope == BookScopeAuthor || scope == BookScopeSeries) && group != "" {
		normalized := normalizeWhitespace(group)
		matcher.groupKey = strings.ToLower(normalized)
		if len(matcher.terms) > 0 && normalized != "" {
			scratch := &bookLabelScratch{}
			fields := []entrySearchField{{
				kind:     searchFieldTitle,
				scanText: normalized,
				start:    0,
				end:      len(normalized),
			}}
			spans, err := matcher.matchFields(ctx, fields, normalized, scratch)
			if err != nil {
				return nil, err
			}
			for _, span := range spans {
				if span.Start < 0 || span.End > len(normalized) || span.Start >= span.End {
					continue
				}
				start := utf8.RuneCountInString(normalized[:span.Start])
				end := utf8.RuneCountInString(normalized[:span.End])
				if start < end {
					matcher.groupMatches = append(matcher.groupMatches, [2]int{start, end})
				}
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return matcher, nil
}

func (matcher *BookLabelMatcher) Label(ctx context.Context, entry Entry) (BookLabel, error) {
	if err := ctx.Err(); err != nil {
		return BookLabel{}, err
	}
	return matcher.labelWithScratch(ctx, entry, &bookLabelScratch{})
}

func (matcher *BookLabelMatcher) Labels(ctx context.Context, entries []Entry) ([]BookLabel, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	labels := make([]BookLabel, len(entries))
	scratch := &bookLabelScratch{}
	for index, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		label, err := matcher.labelWithScratch(ctx, entry, scratch)
		if err != nil {
			return nil, err
		}
		labels[index] = label
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return labels, nil
}

func (matcher *BookLabelMatcher) labelWithScratch(ctx context.Context, entry Entry, scratch *bookLabelScratch) (BookLabel, error) {
	if err := ctx.Err(); err != nil {
		return BookLabel{}, err
	}
	if scratch == nil {
		scratch = &bookLabelScratch{}
	}
	scratch.fields = scratch.fields[:0]
	text := formatEntrySearchText(entry, true, func(field entrySearchField) {
		scratch.fields = append(scratch.fields, field)
	})
	if err := ctx.Err(); err != nil {
		return BookLabel{}, err
	}
	label := BookLabel{Text: text}
	if matcher.scope == BookScopeAuthor || matcher.scope == BookScopeSeries {
		if len(matcher.groupMatches) == 0 || matcher.groupKey == "" {
			if err := ctx.Err(); err != nil {
				return BookLabel{}, err
			}
			return label, nil
		}
		target := -1
		for index := range scratch.fields {
			if err := ctx.Err(); err != nil {
				return BookLabel{}, err
			}
			field := &scratch.fields[index]
			if matcher.scope == BookScopeAuthor {
				if field.kind != searchFieldAuthor {
					continue
				}
			} else if field.kind != searchFieldSeries {
				continue
			}
			if strings.ToLower(normalizeWhitespace(field.scanText)) != matcher.groupKey {
				continue
			}
			target = index
			break
		}
		if target < 0 {
			if err := ctx.Err(); err != nil {
				return BookLabel{}, err
			}
			return label, nil
		}
		field := scratch.fields[target]
		display := text[field.start:field.end]
		runes := []rune(display)
		matches := make([]MatchSpan, 0, len(matcher.groupMatches))
		for _, region := range matcher.groupMatches {
			if err := ctx.Err(); err != nil {
				return BookLabel{}, err
			}
			start, end := region[0], region[1]
			if start < 0 || end > len(runes) || start >= end {
				continue
			}
			byteStart := runeByteOffset(display, start)
			byteEnd := runeByteOffset(display, end)
			if byteStart < byteEnd {
				matches = append(matches, MatchSpan{Start: field.start + byteStart, End: field.start + byteEnd})
			}
		}
		if err := ctx.Err(); err != nil {
			return BookLabel{}, err
		}
		label.Matches = matches
		return label, nil
	}
	if len(matcher.terms) == 0 {
		if err := ctx.Err(); err != nil {
			return BookLabel{}, err
		}
		return label, nil
	}
	scratch.searched = scratch.searched[:0]
	for _, field := range scratch.fields {
		if matcher.scope == BookScopeTitle {
			if field.kind == searchFieldTitle {
				scratch.searched = append(scratch.searched, field)
			}
			continue
		}
		switch field.kind {
		case searchFieldAuthor, searchFieldSeries, searchFieldSeriesNumber, searchFieldTitle:
			scratch.searched = append(scratch.searched, field)
		}
	}
	if len(scratch.searched) == 0 {
		if err := ctx.Err(); err != nil {
			return BookLabel{}, err
		}
		return label, nil
	}
	matches, err := matcher.matchFields(ctx, scratch.searched, text, scratch)
	if err != nil {
		return BookLabel{}, err
	}
	if err := ctx.Err(); err != nil {
		return BookLabel{}, err
	}
	label.Matches = matches
	return label, nil
}

func (matcher *BookLabelMatcher) matchFields(ctx context.Context, fields []entrySearchField, labelText string, scratch *bookLabelScratch) ([]MatchSpan, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(matcher.terms) == 0 || len(fields) == 0 {
		return nil, nil
	}
	scratch.columns = scratch.columns[:0]
	scratch.groups = scratch.groups[:0]
	for fieldIndex := range fields {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		field := &fields[fieldIndex]
		group := labelFieldColumns{first: len(scratch.columns)}
		err := scanSearchTokensDetailed(ctx, field.scanText, func(token string, _ bool, allLetters, overlong bool, _ int, start, end int) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			column := labelColumn{
				word:       token,
				allLetters: allLetters,
				start:      start,
				end:        end,
				field:      fieldIndex,
			}
			if overlong {
				column.word = ""
				column.allLetters = false
			}
			scratch.columns = append(scratch.columns, column)
			return nil
		})
		if err != nil {
			return nil, err
		}
		group.count = len(scratch.columns) - group.first
		scratch.groups = append(scratch.groups, group)
	}
	rows := len(matcher.terms)
	columns := len(scratch.columns)
	if columns < rows || columns == 0 {
		return nil, nil
	}
	needed := rows * columns
	if cap(scratch.assignment.costs) < needed {
		scratch.assignment.costs = make([]uint8, needed)
	} else {
		scratch.assignment.costs = scratch.assignment.costs[:needed]
	}
	costs := scratch.assignment.costs
	for row := range matcher.terms {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		term := &matcher.terms[row]
		base := row * columns
		for columnIndex := range scratch.columns {
			if columnIndex&255 == 0 {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
			}
			cost, err := matcher.termCost(ctx, term, &scratch.columns[columnIndex])
			if err != nil {
				return nil, err
			}
			costs[base+columnIndex] = cost
		}
	}
	witness := scratch.assignment.assignment
	if cap(witness) < rows {
		witness = make([]int, rows)
	} else {
		witness = witness[:rows]
	}
	scratch.assignment.assignment = witness
	minCost, ok, err := searchAssignmentCost(ctx, rows, columns, costs, &scratch.assignment)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	selection, err := matcher.chooseColumns(ctx, scratch.columns, scratch.groups, costs, columns, minCost, witness)
	if err != nil {
		return nil, err
	}
	if len(selection) != rows {
		return nil, nil
	}
	matches := make([]MatchSpan, 0, rows)
	for row, columnIndex := range selection {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if columnIndex < 0 || columnIndex >= columns {
			continue
		}
		column := &scratch.columns[columnIndex]
		if column.word == "" {
			continue
		}
		field := &fields[column.field]
		term := &matcher.terms[row]
		start, end := termColumnSpan(term, column, field, labelText)
		if start < end && start >= 0 && end <= len(labelText) {
			matches = append(matches, MatchSpan{Start: start, End: end})
		}
	}
	slices.SortFunc(matches, func(left, right MatchSpan) int {
		if left.Start != right.Start {
			if left.Start < right.Start {
				return -1
			}
			return 1
		}
		if left.End != right.End {
			if left.End < right.End {
				return -1
			}
			return 1
		}
		return 0
	})
	filtered := matches[:0]
	for _, span := range matches {
		if len(filtered) == 0 || span.Start >= filtered[len(filtered)-1].End {
			filtered = append(filtered, span)
		} else if span.End > filtered[len(filtered)-1].End {
			filtered[len(filtered)-1].End = span.End
		}
	}
	if len(filtered) == 0 {
		return nil, nil
	}
	return slices.Clone(filtered), nil
}

func (matcher *BookLabelMatcher) chooseColumns(ctx context.Context, columns []labelColumn, groups []labelFieldColumns, costs []uint8, columnCount, minCost int, witness []int) ([]int, error) {
	rows := len(matcher.terms)
	selection := make([]int, rows)
	// Exact whole-field alignment first.
	for _, group := range groups {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if group.count != rows {
			continue
		}
		exact := true
		for row := 0; row < rows; row++ {
			if row&255 == 0 {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
			}
			if columns[group.first+row].word != matcher.terms[row].text {
				exact = false
				break
			}
		}
		if exact {
			for row := 0; row < rows; row++ {
				selection[row] = group.first + row
			}
			return selection, nil
		}
	}
	// Contiguous same-field alignment at the minimum cost.
	for _, group := range groups {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if group.count < rows {
			continue
		}
		for offset := 0; offset+rows <= group.count; offset++ {
			if offset&255 == 0 {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
			}
			sum := 0
			matched := true
			for row := 0; row < rows; row++ {
				if row&255 == 0 && row > 0 {
					if err := ctx.Err(); err != nil {
						return nil, err
					}
				}
				cost := costs[row*columnCount+group.first+offset+row]
				if cost == unmatchedSearchCost {
					matched = false
					break
				}
				sum += int(cost)
			}
			if matched && sum == minCost {
				for row := 0; row < rows; row++ {
					selection[row] = group.first + offset + row
				}
				return selection, nil
			}
		}
	}
	// Fall back to the assignment solver's deterministic witness.
	if len(witness) < rows {
		return nil, nil
	}
	for row := 0; row < rows; row++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		column := witness[row]
		if column < 0 || column >= columnCount || costs[row*columnCount+column] == unmatchedSearchCost {
			return nil, nil
		}
		selection[row] = column
	}
	return selection, nil
}

func (matcher *BookLabelMatcher) termCost(ctx context.Context, term *bookLabelTerm, column *labelColumn) (uint8, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if column.word == "" {
		return unmatchedSearchCost, nil
	}
	if column.word == term.text {
		return 0, nil
	}
	cost := unmatchedSearchCost
	if term.prefix && strings.HasPrefix(column.word, term.text) && len(column.word) > len(term.text) {
		cost = 1
	}
	if term.limit > 0 && column.allLetters {
		if column.runes == nil {
			column.runes = []rune(column.word)
		}
		delta := len(column.runes) - len(term.runes)
		if delta < 0 {
			delta = -delta
		}
		if delta <= term.limit {
			distance, err := boundedWordDistanceContext(ctx, term.runes, column.runes, term.limit)
			if err != nil {
				return 0, err
			}
			if distance <= term.limit {
				typoCost := uint8(2 * distance)
				if typoCost < cost {
					cost = typoCost
				}
			}
		}
	}
	return cost, nil
}

func termColumnSpan(term *bookLabelTerm, column *labelColumn, field *entrySearchField, labelText string) (int, int) {
	if field.kind == searchFieldSeriesNumber && field.scanText != labelText[field.start:field.end] {
		return field.start, field.end
	}
	start := field.start + column.start
	end := field.start + column.end
	if column.word != term.text && term.prefix && strings.HasPrefix(column.word, term.text) && len(column.word) > len(term.text) {
		offset := column.start
		count := 0
		for count < len(term.runes) && offset < column.end {
			_, size := utf8.DecodeRuneInString(field.scanText[offset:column.end])
			if size == 0 {
				break
			}
			offset += size
			count++
		}
		end = field.start + offset
	}
	return start, end
}

func runeByteOffset(text string, runeIndex int) int {
	if runeIndex <= 0 {
		return 0
	}
	offset := 0
	count := 0
	for offset < len(text) && count < runeIndex {
		_, size := utf8.DecodeRuneInString(text[offset:])
		if size == 0 {
			break
		}
		offset += size
		count++
	}
	return offset
}
