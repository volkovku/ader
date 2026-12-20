package library

import (
	"context"
	"math/bits"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	unmatchedSearchCost  uint8 = 255
	maxSearchTokenLength       = 50
)

type searchQuery struct {
	terms      []string
	lastPrefix bool
}

type searchInput struct {
	entryIndex int
	text       string // Existing lowercased search text for deterministic sorting only.
	key        string
}

type searchDocument struct {
	entryIndex int
	tokenStart int
	tokenEnd   int
}

type searchIndex struct {
	documents   []searchDocument
	tokens      []int // Vocabulary IDs; -1 separates fields, -2 marks an overlong token.
	words       []searchWord
	wordIDs     map[string]int
	wordOrder   []int // Word IDs sorted by normalized word text.
	wordRunes   map[rune][]int
	wordBigrams map[searchBigram][]int
}

type searchScore struct {
	documentID int
	cost       int
	phrase     int
}

type searchAssignmentScratch struct {
	costs      []uint8
	values     []int
	used       []bool
	assignment []int
}

type searchFeasibilityScratch struct {
	edges    []int
	rowStart []int
	matchRow []int
	seenCols []bool
}

type searchWord struct {
	text      string
	runeCount int
	documents searchPostings
}

type searchPostings struct {
	sparse []int
	dense  []uint64
	count  int
}

type searchBigram struct {
	first  rune
	second rune
}

type searchColumn struct {
	wordID   int
	position int
}

func parseSearchQuery(ctx context.Context, raw string) (searchQuery, error) {
	var query searchQuery
	overlong := false
	lastAllLetters := false
	lastEndsText := false
	err := scanSearchTokensDetailed(ctx, raw, func(token string, endsText, allLetters, isOverlong bool, _ int, _, _ int) error {
		if isOverlong {
			overlong = true
			query.terms = nil
			return nil
		}
		if overlong {
			return nil
		}
		query.terms = append(query.terms, token)
		lastAllLetters = allLetters
		lastEndsText = endsText
		return nil
	})
	if err != nil {
		return searchQuery{}, err
	}
	if overlong {
		return searchQuery{}, ctx.Err()
	}
	if len(query.terms) > 0 && lastEndsText && lastAllLetters {
		query.lastPrefix = true
	}
	return query, nil
}

func visitSearchTokens(ctx context.Context, text string, visit func(string) error) error {
	return scanSearchTokensDetailed(ctx, text, func(token string, _, _, overlong bool, _ int, _, _ int) error {
		if overlong {
			return nil
		}
		return visit(token)
	})
}

func scanSearchTokensDetailed(ctx context.Context, text string, visit func(string, bool, bool, bool, int, int, int) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	runStart, runEnd := -1, -1
	hasNonMark := false
	runAllLetters := false
	runLength := 0
	runeCount := 0
	flush := func(endsText bool) error {
		if runStart < 0 || !hasNonMark {
			runStart, runEnd, hasNonMark = -1, -1, false
			runAllLetters = false
			runLength = 0
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		overlong := runLength > maxSearchTokenLength
		if overlong {
			if err := visit("", endsText, false, true, runLength, runStart, runEnd); err != nil {
				return err
			}
		} else {
			token, err := normalizeSearchToken(ctx, text[runStart:runEnd])
			if err != nil {
				return err
			}
			if err := visit(token, endsText, runAllLetters, false, runLength, runStart, runEnd); err != nil {
				return err
			}
		}
		runStart, runEnd, hasNonMark = -1, -1, false
		runAllLetters = false
		runLength = 0
		return nil
	}
	for index := 0; index < len(text); {
		if runeCount&255 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		r, size := utf8.DecodeRuneInString(text[index:])
		next := index + size
		if isSearchTokenRune(r) {
			if runStart < 0 {
				runStart = index
				runAllLetters = true
			}
			if !unicode.IsMark(r) {
				hasNonMark = true
			}
			if !unicode.IsLetter(r) {
				runAllLetters = false
			}
			runLength++
			runEnd = next
		} else if runStart >= 0 {
			if err := flush(false); err != nil {
				return err
			}
		}
		index = next
		runeCount++
	}
	if runStart >= 0 {
		if err := flush(true); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func isSearchTokenRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsNumber(r)
}

func normalizeSearchToken(ctx context.Context, token string) (string, error) {
	changed := false
	count := 0
	for _, r := range token {
		if count&255 == 0 {
			if err := ctx.Err(); err != nil {
				return "", err
			}
		}
		count++
		if r == 'ё' || r == 'Ё' || unicode.ToLower(r) != r {
			changed = true
			break
		}
	}
	if !changed {
		return token, nil
	}
	var builder strings.Builder
	builder.Grow(len(token))
	count = 0
	for _, r := range token {
		if count&255 == 0 {
			if err := ctx.Err(); err != nil {
				return "", err
			}
		}
		count++
		r = unicode.ToLower(r)
		if r == 'ё' {
			r = 'е'
		}
		builder.WriteRune(r)
	}
	return builder.String(), nil
}

func scanTokenProperties(ctx context.Context, text string) (int, bool, error) {
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	runeCount := 0
	allLetters := text != ""
	for _, r := range text {
		if runeCount&255 == 0 {
			if err := ctx.Err(); err != nil {
				return 0, false, err
			}
		}
		runeCount++
		if !unicode.IsLetter(r) {
			allLetters = false
		}
	}
	return runeCount, allLetters, ctx.Err()
}

func buildSearchIndex(ctx context.Context, entries []Entry, span indexBuildSpan) (*searchIndex, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	prepareSpan := span.subspan(0, 20)
	inputs := make([]searchInput, 0, len(entries))
	for offset, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if text := strings.ToLower(entry.SearchText()); text != "" {
			inputs = append(inputs, searchInput{entryIndex: offset, text: text, key: entry.ID.Key})
		}
		if err := prepareSpan.advance(offset+1, len(entries)); err != nil {
			return nil, err
		}
	}
	if err := prepareSpan.finish(); err != nil {
		return nil, err
	}
	fields := func(offset int, yield func(string) error) error {
		if offset < 0 || offset >= len(entries) {
			return nil
		}
		entry := &entries[offset]
		if entry.Metadata.Title != "" {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := yield(entry.Metadata.Title); err != nil {
				return err
			}
		}
		if entry.Metadata.Series != "" {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := yield(entry.Metadata.Series); err != nil {
				return err
			}
		}
		for _, author := range entry.Metadata.Authors {
			if err := ctx.Err(); err != nil {
				return err
			}
			if author == "" {
				continue
			}
			if err := yield(author); err != nil {
				return err
			}
		}
		if entry.Metadata.SeriesNumber != nil {
			number := entry.Metadata.SeriesNumber.String()
			if number != "" {
				if err := ctx.Err(); err != nil {
					return err
				}
				if err := yield(number); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return buildSearchDocuments(ctx, inputs, fields, span.subspan(20, 100))
}

func buildTitleSearchIndex(ctx context.Context, entries []Entry, span indexBuildSpan) (*searchIndex, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	prepareSpan := span.subspan(0, 20)
	inputs := make([]searchInput, 0, len(entries))
	for offset, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if text := strings.ToLower(normalizeWhitespace(entry.Metadata.Title)); text != "" {
			inputs = append(inputs, searchInput{entryIndex: offset, text: text, key: entry.ID.Key})
		}
		if err := prepareSpan.advance(offset+1, len(entries)); err != nil {
			return nil, err
		}
	}
	if err := prepareSpan.finish(); err != nil {
		return nil, err
	}
	return buildSearchDocuments(ctx, inputs, nil, span.subspan(20, 100))
}

// buildSearchDocuments may sort inputs in place.
func buildSearchDocuments(ctx context.Context, inputs []searchInput, fields func(int, func(string) error) error, span indexBuildSpan) (*searchIndex, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sortSpan := span.subspan(0, 10)
	if len(inputs) > 1 {
		slices.SortStableFunc(inputs, func(left, right searchInput) int {
			if order := strings.Compare(left.text, right.text); order != 0 {
				return order
			}
			return strings.Compare(left.key, right.key)
		})
	}
	if err := sortSpan.finish(); err != nil {
		return nil, err
	}
	index := &searchIndex{
		wordIDs:     make(map[string]int),
		wordRunes:   make(map[rune][]int),
		wordBigrams: make(map[searchBigram][]int),
	}
	wordAllLetters := make([]bool, 0)
	var docTokens []int
	tokenSpan := span.subspan(10, 50)
	for inputIndex, input := range inputs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		docTokens = docTokens[:0]
		appendField := func(field string) error {
			fieldStarted := false
			return scanSearchTokensDetailed(ctx, field, func(token string, _, allLetters, overlong bool, runeCount int, _, _ int) error {
				if !fieldStarted {
					if len(docTokens) > 0 {
						docTokens = append(docTokens, -1)
					}
					fieldStarted = true
				}
				if overlong {
					docTokens = append(docTokens, -2)
					return nil
				}
				wordID, found := index.wordIDs[token]
				if !found {
					wordID = len(index.words)
					index.wordIDs[token] = wordID
					index.words = append(index.words, searchWord{
						text:      token,
						runeCount: runeCount,
					})
					wordAllLetters = append(wordAllLetters, allLetters)
				}
				docTokens = append(docTokens, wordID)
				return nil
			})
		}
		if fields != nil {
			if err := fields(input.entryIndex, appendField); err != nil {
				return nil, err
			}
		} else if err := appendField(input.text); err != nil {
			return nil, err
		}
		if len(docTokens) > 0 {
			start := len(index.tokens)
			index.tokens = append(index.tokens, docTokens...)
			index.documents = append(index.documents, searchDocument{
				entryIndex: input.entryIndex,
				tokenStart: start,
				tokenEnd:   len(index.tokens),
			})
		}
		if err := tokenSpan.advance(inputIndex+1, len(inputs)); err != nil {
			return nil, err
		}
	}
	if err := tokenSpan.finish(); err != nil {
		return nil, err
	}

	wordOrderSpan := span.subspan(50, 60)
	index.wordOrder = make([]int, len(index.words))
	for wordID := range index.wordOrder {
		if wordID&255 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		index.wordOrder[wordID] = wordID
	}
	slices.SortFunc(index.wordOrder, func(left, right int) int {
		return strings.Compare(index.words[left].text, index.words[right].text)
	})
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := wordOrderSpan.finish(); err != nil {
		return nil, err
	}

	runeSpan := span.subspan(60, 80)
	// Visit word IDs in ascending order so appendUniqueID drops repeated
	// runes and bigrams within each word in one pass.
	for wordID := range index.words {
		if wordID&255 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		word := index.words[wordID]
		if wordAllLetters[wordID] {
			offset := 0
			var previous rune
			for _, char := range word.text {
				if offset&255 == 0 {
					if err := ctx.Err(); err != nil {
						return nil, err
					}
				}
				index.wordRunes[char] = appendUniqueID(index.wordRunes[char], wordID)
				if offset != 0 {
					bigram := searchBigram{first: previous, second: char}
					index.wordBigrams[bigram] = appendUniqueID(index.wordBigrams[bigram], wordID)
				}
				previous = char
				offset++
			}
		}
		if err := runeSpan.advance(wordID+1, len(index.words)); err != nil {
			return nil, err
		}
	}
	if err := runeSpan.finish(); err != nil {
		return nil, err
	}

	docSpan := span.subspan(80, 100)
	bitmapWords := (len(index.documents) + 63) / 64
	seen := make([]int, len(index.words))
	for documentID := range index.documents {
		if documentID&255 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		document := index.documents[documentID]
		generation := documentID + 1
		for offset, wordID := range index.tokens[document.tokenStart:document.tokenEnd] {
			if offset&255 == 0 {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
			}
			if wordID < 0 || seen[wordID] == generation {
				continue
			}
			seen[wordID] = generation
			if err := index.words[wordID].documents.add(ctx, documentID, bitmapWords); err != nil {
				return nil, err
			}
		}
		if err := docSpan.advance(documentID+1, len(index.documents)); err != nil {
			return nil, err
		}
	}
	if err := docSpan.finish(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return index, nil
}

func appendUniqueID(ids []int, id int) []int {
	if len(ids) == 0 || ids[len(ids)-1] != id {
		return append(ids, id)
	}
	return ids
}

// add accepts IDs in ascending order, converting to a bitmap as soon as it is smaller.
func (postings *searchPostings) add(ctx context.Context, id, bitmapWords int) error {
	if postings.dense != nil {
		offset, mask := id/64, uint64(1)<<(id%64)
		if postings.dense[offset]&mask == 0 {
			postings.dense[offset] |= mask
			postings.count++
		}
		return nil
	}
	if postings.count > 0 && postings.sparse[postings.count-1] == id {
		return nil
	}
	postings.count++
	sparseLimit := bitmapWords * 8 / (bits.UintSize / 8)
	if postings.count <= sparseLimit {
		if len(postings.sparse) == cap(postings.sparse) {
			capacity := min(max(1, 2*cap(postings.sparse)), sparseLimit)
			grown := make([]int, len(postings.sparse), capacity)
			copy(grown, postings.sparse)
			postings.sparse = grown
		}
		postings.sparse = append(postings.sparse, id)
		return nil
	}
	postings.dense = make([]uint64, bitmapWords)
	for i, prior := range postings.sparse {
		if i%256 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		postings.dense[prior/64] |= uint64(1) << (prior % 64)
	}
	postings.dense[id/64] |= uint64(1) << (id % 64)
	postings.sparse = nil
	return ctx.Err()
}

func (postings searchPostings) visitIDs(ctx context.Context, visit func(int) bool) error {
	if postings.dense == nil {
		for _, id := range postings.sparse {
			if err := ctx.Err(); err != nil {
				return err
			}
			if !visit(id) {
				break
			}
		}
		return ctx.Err()
	}
	return postings.visitBitmap(ctx, visit)
}

func (postings searchPostings) visitBitmap(ctx context.Context, visit func(int) bool) error {
	for offset, word := range postings.dense {
		if err := ctx.Err(); err != nil {
			return err
		}
		for word != 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
			id := offset*64 + bits.TrailingZeros64(word)
			if !visit(id) {
				return ctx.Err()
			}
			word &= word - 1
		}
	}
	return ctx.Err()
}

func (index *searchIndex) searchOrdered(ctx context.Context, query searchQuery, entries []Entry, order BookOrder) ([]int, int, error) {
	return index.searchWithOrder(ctx, query, entries, order, nil)
}

func (index *searchIndex) search(ctx context.Context, query searchQuery) ([]int, error) {
	offsets, _, err := index.searchWithOrder(ctx, query, nil, BookOrderSource, nil)
	return offsets, err
}

func (index *searchIndex) searchWithOrder(ctx context.Context, query searchQuery, entries []Entry, order BookOrder, members map[int]struct{}) ([]int, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	termCount := len(query.terms)
	if termCount == 0 {
		return nil, 0, nil
	}
	sourceOrder := order == BookOrderSource
	termMatches := make([]map[int]uint8, termCount)
	lowerBound := 0
	selectedTerm := -1
	smallestPostings := 0
	for termIndex, term := range query.terms {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		matches, err := index.wordMatches(ctx, term, query.lastPrefix && termIndex == termCount-1)
		if err != nil {
			return nil, 0, err
		}
		if len(matches) == 0 {
			return nil, 0, nil
		}
		termMatches[termIndex] = matches
		minCost := int(unmatchedSearchCost)
		postingsTotal := 0
		for wordID, cost := range matches {
			if err := ctx.Err(); err != nil {
				return nil, 0, err
			}
			if sourceOrder && int(cost) < minCost {
				minCost = int(cost)
			}
			postingsTotal += index.words[wordID].documents.count
		}
		if sourceOrder {
			if minCost == int(unmatchedSearchCost) {
				return nil, 0, nil
			}
			lowerBound += minCost
		}
		if selectedTerm < 0 || postingsTotal < smallestPostings {
			selectedTerm = termIndex
			smallestPostings = postingsTotal
		}
	}
	var exactIDs []int
	if sourceOrder {
		exactIDs = make([]int, termCount)
		for i, term := range query.terms {
			if i&255 == 0 {
				if err := ctx.Err(); err != nil {
					return nil, 0, err
				}
			}
			if wordID, found := index.wordIDs[term]; found {
				exactIDs[i] = wordID
			} else {
				exactIDs[i] = -1
			}
		}
	}

	scratch := &searchAssignmentScratch{}
	feasibility := &searchFeasibilityScratch{}
	var best []searchScore
	var ordered []orderedBookCandidate
	matchTotal := 0
	columns := make([]searchColumn, 0)
	termSeen := make([]bool, termCount)
	var searchErr error
	visitErr := index.visitWordCandidates(ctx, termMatches[selectedTerm], func(documentID int) bool {
		if err := ctx.Err(); err != nil {
			searchErr = err
			return false
		}
		document := index.documents[documentID]
		if members != nil {
			if _, ok := members[document.entryIndex]; !ok {
				return true
			}
		}
		span := document.tokenEnd - document.tokenStart
		if span < termCount {
			return true
		}
		if termCount > 1 {
			separators := 0
			for offset := 0; offset < span; offset++ {
				if offset&255 == 0 {
					if err := ctx.Err(); err != nil {
						searchErr = err
						return false
					}
				}
				if index.tokens[document.tokenStart+offset] < 0 {
					separators++
				}
			}
			if span-separators < termCount {
				return true
			}
		}
		columns = columns[:0]
		clear(termSeen)
		for position := document.tokenStart; position < document.tokenEnd; position++ {
			if (position-document.tokenStart)&255 == 0 {
				if err := ctx.Err(); err != nil {
					searchErr = err
					return false
				}
			}
			wordID := index.tokens[position]
			if wordID < 0 {
				continue
			}
			relevant := false
			for termIndex, matches := range termMatches {
				if termIndex&255 == 0 && termIndex > 0 {
					if err := ctx.Err(); err != nil {
						searchErr = err
						return false
					}
				}
				if _, found := matches[wordID]; found {
					termSeen[termIndex] = true
					relevant = true
				}
			}
			if relevant {
				columns = append(columns, searchColumn{wordID: wordID, position: position})
			}
		}
		for _, seen := range termSeen {
			if !seen {
				return true
			}
		}
		if len(columns) < termCount {
			return true
		}
		if sourceOrder {
			columnCount := len(columns)
			needed := termCount * columnCount
			if err := ctx.Err(); err != nil {
				searchErr = err
				return false
			}
			if cap(scratch.costs) < needed {
				scratch.costs = make([]uint8, needed)
			} else {
				scratch.costs = scratch.costs[:needed]
			}
			for termIndex, matches := range termMatches {
				row := termIndex * columnCount
				for column, candidate := range columns {
					if column&255 == 0 {
						if err := ctx.Err(); err != nil {
							searchErr = err
							return false
						}
					}
					if cost, found := matches[candidate.wordID]; found {
						scratch.costs[row+column] = cost
					} else {
						scratch.costs[row+column] = unmatchedSearchCost
					}
				}
			}
			cost, ok, err := searchAssignmentCost(ctx, termCount, columnCount, scratch.costs, scratch)
			if err != nil {
				searchErr = err
				return false
			}
			if !ok {
				return true
			}
			phrase, err := index.phraseRank(ctx, document, exactIDs, termMatches, cost)
			if err != nil {
				searchErr = err
				return false
			}
			best = keepBestSearchResult(best, searchScore{documentID: documentID, cost: cost, phrase: phrase}, compareSearchScores)
			if len(best) == SearchResultLimit {
				worst := best[0]
				if worst.cost == lowerBound && worst.phrase == 0 {
					return false
				}
			}
			return true
		}
		feasible, err := searchAssignmentFeasible(ctx, termMatches, columns, feasibility)
		if err != nil {
			searchErr = err
			return false
		}
		if !feasible {
			return true
		}
		matchTotal++
		entry := entries[document.entryIndex]
		entryKey, err := buildBookOrderKey(ctx, entry, order)
		if err != nil {
			searchErr = err
			return false
		}
		ordered = keepBestSearchResult(ordered, orderedBookCandidate{offset: document.entryIndex, key: entryKey}, compareOrderedBookCandidates)
		return true
	})
	if searchErr != nil {
		return nil, 0, searchErr
	}
	if visitErr != nil {
		return nil, 0, visitErr
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if !sourceOrder {
		if err := sortOrderedBookCandidates(ctx, ordered); err != nil {
			return nil, 0, err
		}
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		offsets := make([]int, len(ordered))
		for i, candidate := range ordered {
			if i&255 == 0 {
				if err := ctx.Err(); err != nil {
					return nil, 0, err
				}
			}
			offsets[i] = candidate.offset
		}
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		return offsets, matchTotal, nil
	}
	slices.SortFunc(best, compareSearchScores)
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	offsets := make([]int, len(best))
	for i, score := range best {
		if i&255 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, 0, err
			}
		}
		offsets[i] = index.documents[score.documentID].entryIndex
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	return offsets, len(offsets), nil
}

func (index *searchIndex) phraseRank(ctx context.Context, document searchDocument, exactIDs []int, termMatches []map[int]uint8, minCost int) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	termCount := len(termMatches)
	tokens := index.tokens
	rankOne := false
	fieldStart := document.tokenStart
	for fieldStart < document.tokenEnd {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		scanned := 0
		for fieldStart < document.tokenEnd && tokens[fieldStart] == -1 {
			if scanned&255 == 0 {
				if err := ctx.Err(); err != nil {
					return 0, err
				}
			}
			scanned++
			fieldStart++
		}
		if fieldStart >= document.tokenEnd {
			break
		}
		fieldEnd := fieldStart
		scanned = 0
		for fieldEnd < document.tokenEnd && tokens[fieldEnd] != -1 {
			if scanned&255 == 0 {
				if err := ctx.Err(); err != nil {
					return 0, err
				}
			}
			scanned++
			fieldEnd++
		}
		fieldLength := fieldEnd - fieldStart
		if fieldLength == termCount {
			exact := true
			for i := 0; i < termCount; i++ {
				if i&255 == 0 {
					if err := ctx.Err(); err != nil {
						return 0, err
					}
				}
				wordID := exactIDs[i]
				if wordID < 0 || tokens[fieldStart+i] != wordID {
					exact = false
					break
				}
			}
			if exact {
				return 0, nil
			}
		}
		if !rankOne && fieldLength >= termCount {
			for start := fieldStart; start+termCount <= fieldEnd; start++ {
				if (start-fieldStart)&255 == 0 {
					if err := ctx.Err(); err != nil {
						return 0, err
					}
				}
				sum := 0
				matched := true
				for i := 0; i < termCount; i++ {
					if i&255 == 0 && i > 0 {
						if err := ctx.Err(); err != nil {
							return 0, err
						}
					}
					cost, found := termMatches[i][tokens[start+i]]
					if !found {
						matched = false
						break
					}
					sum += int(cost)
				}
				if matched && sum == minCost {
					rankOne = true
					break
				}
			}
		}
		fieldStart = fieldEnd
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if rankOne {
		return 1, nil
	}
	return 2, nil
}

func compareSearchScores(left, right searchScore) int {
	if left.cost != right.cost {
		if left.cost < right.cost {
			return -1
		}
		return 1
	}
	if left.phrase != right.phrase {
		if left.phrase < right.phrase {
			return -1
		}
		return 1
	}
	if left.documentID < right.documentID {
		return -1
	}
	if left.documentID > right.documentID {
		return 1
	}
	return 0
}

func (index *searchIndex) wordMatches(ctx context.Context, term string, prefix bool) (map[int]uint8, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	runeCount, allLetters, err := scanTokenProperties(ctx, term)
	if err != nil {
		return nil, err
	}
	matches := make(map[int]uint8)
	if wordID, found := index.wordIDs[term]; found {
		matches[wordID] = 0
	}
	if prefix && allLetters {
		position, _ := slices.BinarySearchFunc(index.wordOrder, term, func(wordID int, target string) int {
			return strings.Compare(index.words[wordID].text, target)
		})
		for i := position; i < len(index.wordOrder); i++ {
			if i&255 == 0 {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
			}
			wordID := index.wordOrder[i]
			text := index.words[wordID].text
			if !strings.HasPrefix(text, term) {
				break
			}
			if len(text) <= len(term) {
				continue
			}
			if current, exists := matches[wordID]; !exists || current > 1 {
				matches[wordID] = 1
			}
		}
	}
	if allLetters {
		limit := 0
		switch {
		case runeCount >= 4 && runeCount <= 7:
			limit = 1
		case runeCount >= 8:
			limit = 2
		}
		if limit > 0 {
			corrections, err := index.findCorrections(ctx, []rune(term), limit)
			if err != nil {
				return nil, err
			}
			count := 0
			for wordID, distance := range corrections {
				if count&255 == 0 {
					if err := ctx.Err(); err != nil {
						return nil, err
					}
				}
				count++
				cost := uint8(2 * distance)
				if current, exists := matches[wordID]; !exists || cost < current {
					matches[wordID] = cost
				}
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return matches, nil
}

func (index *searchIndex) visitWordCandidates(ctx context.Context, matches map[int]uint8, visit func(int) bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(matches) == 0 {
		return nil
	}
	if len(matches) == 1 {
		for wordID := range matches {
			return index.words[wordID].documents.visitIDs(ctx, visit)
		}
	}
	total := 0
	hasDense := false
	for wordID := range matches {
		if err := ctx.Err(); err != nil {
			return err
		}
		postings := index.words[wordID].documents
		total += postings.count
		if postings.dense != nil {
			hasDense = true
		}
	}
	bitmapWords := (len(index.documents) + 63) / 64
	if hasDense || (bitmapWords > 0 && total > bitmapWords) {
		union := make([]uint64, bitmapWords)
		for wordID := range matches {
			if err := ctx.Err(); err != nil {
				return err
			}
			postings := index.words[wordID].documents
			if postings.dense != nil {
				for offset, bitsWord := range postings.dense {
					if offset&255 == 0 {
						if err := ctx.Err(); err != nil {
							return err
						}
					}
					union[offset] |= bitsWord
				}
				continue
			}
			for i, id := range postings.sparse {
				if i&255 == 0 {
					if err := ctx.Err(); err != nil {
						return err
					}
				}
				union[id/64] |= uint64(1) << (id % 64)
			}
		}
		for offset, word := range union {
			if err := ctx.Err(); err != nil {
				return err
			}
			for word != 0 {
				if err := ctx.Err(); err != nil {
					return err
				}
				id := offset*64 + bits.TrailingZeros64(word)
				if !visit(id) {
					return ctx.Err()
				}
				word &= word - 1
			}
		}
		return ctx.Err()
	}
	ids := make([]int, 0, total)
	for wordID := range matches {
		if err := ctx.Err(); err != nil {
			return err
		}
		postings := index.words[wordID].documents
		if postings.dense != nil {
			for offset, word := range postings.dense {
				if err := ctx.Err(); err != nil {
					return err
				}
				for word != 0 {
					id := offset*64 + bits.TrailingZeros64(word)
					ids = append(ids, id)
					word &= word - 1
				}
			}
			continue
		}
		ids = append(ids, postings.sparse...)
	}
	slices.Sort(ids)
	previous := -1
	for i, id := range ids {
		if i&255 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		if id == previous {
			continue
		}
		previous = id
		if !visit(id) {
			break
		}
	}
	return ctx.Err()
}

func (index *searchIndex) findCorrections(ctx context.Context, query []rune, limit int) (map[int]int, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	corrections := make(map[int]int)
	if limit < 0 {
		return corrections, nil
	}
	var wordRunes []rune
	verified := 0
	verify := func(wordID int, lettersKnown bool) error {
		if verified&255 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		verified++
		word := index.words[wordID]
		delta := word.runeCount - len(query)
		if delta < 0 {
			delta = -delta
		}
		if delta > limit {
			return nil
		}
		if !lettersKnown {
			_, allLetters, err := scanTokenProperties(ctx, word.text)
			if err != nil {
				return err
			}
			if !allLetters {
				return nil
			}
		}
		wordRunes = wordRunes[:0]
		runeIndex := 0
		for _, r := range word.text {
			if runeIndex&255 == 0 {
				if err := ctx.Err(); err != nil {
					return err
				}
			}
			runeIndex++
			wordRunes = append(wordRunes, r)
		}
		distance, err := boundedWordDistanceContext(ctx, query, wordRunes, limit)
		if err != nil {
			return err
		}
		if distance <= limit {
			corrections[wordID] = distance
		}
		return nil
	}
	if len(query) <= limit {
		for i, wordID := range index.wordOrder {
			if i&255 == 0 {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
			}
			if err := verify(wordID, false); err != nil {
				return nil, err
			}
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return corrections, nil
	}

	// Keep the shortest query postings by length, breaking ties by position.
	// Repeated positions count toward the completeness bound, but each
	// identical source posting is traversed only once.
	pairCount := 3*limit + 1
	useBigrams := len(query) >= 2 && len(query)-1 >= pairCount
	choices := limit + 1
	positions := len(query)
	if useBigrams {
		choices = pairCount
		positions = len(query) - 1
	}
	choices = min(choices, positions)
	var positionBuffer [8]int
	var lengthBuffer [8]int
	chosenPositions := positionBuffer[:0]
	chosenLengths := lengthBuffer[:0]
	if choices > len(positionBuffer) {
		chosenPositions = make([]int, 0, choices)
		chosenLengths = make([]int, 0, choices)
	}
	for position := 0; position < positions; position++ {
		if position&255 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		var postingLength int
		if useBigrams {
			postingLength = len(index.wordBigrams[searchBigram{first: query[position], second: query[position+1]}])
		} else {
			postingLength = len(index.wordRunes[query[position]])
		}
		low, high := 0, len(chosenLengths)
		for low < high {
			mid := int(uint(low+high) >> 1)
			if postingLength < chosenLengths[mid] {
				high = mid
			} else {
				low = mid + 1
			}
		}
		if low >= choices {
			continue
		}
		if len(chosenLengths) < choices {
			chosenPositions = append(chosenPositions, 0)
			chosenLengths = append(chosenLengths, 0)
		}
		copy(chosenPositions[low+1:], chosenPositions[low:len(chosenPositions)-1])
		copy(chosenLengths[low+1:], chosenLengths[low:len(chosenLengths)-1])
		chosenPositions[low] = position
		chosenLengths[low] = postingLength
	}

	seen := make(map[int]struct{})
	for chosenIndex, position := range chosenPositions {
		if chosenIndex&255 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		duplicate := false
		for previous := 0; previous < chosenIndex; previous++ {
			previousPosition := chosenPositions[previous]
			if useBigrams {
				if query[previousPosition] == query[position] && query[previousPosition+1] == query[position+1] {
					duplicate = true
					break
				}
			} else if query[previousPosition] == query[position] {
				duplicate = true
				break
			}
		}
		if duplicate {
			continue
		}
		var posting []int
		if useBigrams {
			posting = index.wordBigrams[searchBigram{first: query[position], second: query[position+1]}]
		} else {
			posting = index.wordRunes[query[position]]
		}
		for postingIndex, wordID := range posting {
			if postingIndex&255 == 0 {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
			}
			if _, found := seen[wordID]; found {
				continue
			}
			seen[wordID] = struct{}{}
			if err := verify(wordID, true); err != nil {
				return nil, err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return corrections, nil
}

// searchAssignmentFeasible reports whether every term can be assigned to a
// distinct matching column. It uses an exact augmenting-path matcher over
// allowed edges only and reuses query-local scratch.
func searchAssignmentFeasible(ctx context.Context, termMatches []map[int]uint8, columns []searchColumn, scratch *searchFeasibilityScratch) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	rows := len(termMatches)
	if rows == 0 {
		return true, nil
	}
	columnCount := len(columns)
	if columnCount < rows {
		return false, nil
	}
	if scratch == nil {
		scratch = &searchFeasibilityScratch{}
	}
	starts := scratch.rowStart
	if cap(starts) < rows+1 {
		starts = make([]int, rows+1)
	} else {
		starts = starts[:rows+1]
	}
	scratch.rowStart = starts
	edges := scratch.edges[:0]
	for row, matches := range termMatches {
		if row&255 == 0 {
			if err := ctx.Err(); err != nil {
				return false, err
			}
		}
		starts[row] = len(edges)
		for column, candidate := range columns {
			if column&255 == 0 {
				if err := ctx.Err(); err != nil {
					return false, err
				}
			}
			if _, found := matches[candidate.wordID]; found {
				edges = append(edges, column)
			}
		}
	}
	starts[rows] = len(edges)
	scratch.edges = edges
	for row := 0; row < rows; row++ {
		if starts[row] == starts[row+1] {
			return false, nil
		}
	}
	matchRow := scratch.matchRow
	if cap(matchRow) < columnCount {
		matchRow = make([]int, columnCount)
	} else {
		matchRow = matchRow[:columnCount]
	}
	scratch.matchRow = matchRow
	for column := range matchRow {
		matchRow[column] = -1
	}
	seen := scratch.seenCols
	if cap(seen) < columnCount {
		seen = make([]bool, columnCount)
	} else {
		seen = seen[:columnCount]
	}
	scratch.seenCols = seen
	var matchErr error
	var augment func(row int) bool
	augment = func(row int) bool {
		for edge := starts[row]; edge < starts[row+1]; edge++ {
			if edge&255 == 0 {
				if err := ctx.Err(); err != nil {
					matchErr = err
					return false
				}
			}
			column := edges[edge]
			if seen[column] {
				continue
			}
			seen[column] = true
			previous := matchRow[column]
			if previous < 0 || augment(previous) {
				matchRow[column] = row
				return true
			}
			if matchErr != nil {
				return false
			}
		}
		return false
	}
	for row := 0; row < rows; row++ {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		clear(seen)
		if !augment(row) {
			if matchErr != nil {
				return false, matchErr
			}
			return false, nil
		}
	}
	return true, ctx.Err()
}

func searchAssignmentCost(ctx context.Context, rows, columns int, costs []uint8, scratch *searchAssignmentScratch) (int, bool, error) {
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	if rows == 0 {
		return 0, true, nil
	}
	if rows < 0 || columns < rows {
		return 0, false, nil
	}
	if scratch == nil {
		scratch = &searchAssignmentScratch{}
	}
	var witness []int
	if scratch.assignment != nil {
		if cap(scratch.assignment) < rows {
			scratch.assignment = make([]int, rows)
		} else {
			scratch.assignment = scratch.assignment[:rows]
		}
		witness = scratch.assignment
	}
	n, m := rows, columns
	neededValues := n + 4*m + 5
	if cap(scratch.values) < neededValues {
		scratch.values = make([]int, neededValues)
	} else {
		scratch.values = scratch.values[:neededValues]
	}
	neededUsed := m + 1
	if cap(scratch.used) < neededUsed {
		scratch.used = make([]bool, neededUsed)
	} else {
		scratch.used = scratch.used[:neededUsed]
	}
	values := scratch.values
	u := values[0 : n+1]
	v := values[n+1 : n+1+m+1]
	p := values[n+1+m+1 : n+1+2*(m+1)]
	way := values[n+1+2*(m+1) : n+1+3*(m+1)]
	minv := values[n+1+3*(m+1) : n+1+4*(m+1)]
	used := scratch.used

	rowMin := u[:n]
	matchCol := v[:m]
	seenCols := used[:m]
	lowerBound := 0
	for row := 0; row < n; row++ {
		if err := ctx.Err(); err != nil {
			return 0, false, err
		}
		best := int(unmatchedSearchCost)
		base := row * m
		for column := 0; column < m; column++ {
			if column&255 == 0 {
				if err := ctx.Err(); err != nil {
					return 0, false, err
				}
			}
			edge := costs[base+column]
			if edge != unmatchedSearchCost && int(edge) < best {
				best = int(edge)
			}
		}
		if best == int(unmatchedSearchCost) {
			return 0, false, nil
		}
		rowMin[row] = best
		lowerBound += best
	}
	for column := 0; column < m; column++ {
		if column&255 == 0 {
			if err := ctx.Err(); err != nil {
				return 0, false, err
			}
		}
		matchCol[column] = -1
	}
	var matchErr error
	var augment func(row int) bool
	augment = func(row int) bool {
		base := row * m
		for column := 0; column < m; column++ {
			if column&255 == 0 {
				if err := ctx.Err(); err != nil {
					matchErr = err
					return false
				}
			}
			if seenCols[column] || int(costs[base+column]) != rowMin[row] {
				continue
			}
			seenCols[column] = true
			previous := matchCol[column]
			if previous == -1 || augment(previous) {
				matchCol[column] = row
				return true
			}
			if matchErr != nil {
				return false
			}
		}
		return false
	}
	allMatched := true
	for row := 0; row < n; row++ {
		if err := ctx.Err(); err != nil {
			return 0, false, err
		}
		for column := 0; column < m; column++ {
			if column&255 == 0 {
				if err := ctx.Err(); err != nil {
					return 0, false, err
				}
			}
			seenCols[column] = false
		}
		if !augment(row) {
			if matchErr != nil {
				return 0, false, matchErr
			}
			allMatched = false
			break
		}
	}
	if allMatched {
		if witness != nil {
			for column := 0; column < m; column++ {
				if column&255 == 0 {
					if err := ctx.Err(); err != nil {
						return 0, false, err
					}
				}
				if row := matchCol[column]; row >= 0 {
					witness[row] = column
				}
			}
		}
		return lowerBound, true, nil
	}

	for index := range u {
		if index&255 == 0 {
			if err := ctx.Err(); err != nil {
				return 0, false, err
			}
		}
		u[index] = 0
	}
	for index := range v {
		if index&255 == 0 {
			if err := ctx.Err(); err != nil {
				return 0, false, err
			}
		}
		v[index] = 0
		p[index] = 0
		way[index] = 0
	}
	forbidden := int(unmatchedSearchCost)*n + 1
	const inf = int(^uint(0) >> 2)
	for row := 1; row <= n; row++ {
		if err := ctx.Err(); err != nil {
			return 0, false, err
		}
		p[0] = row
		column0 := 0
		for column := 0; column <= m; column++ {
			if column&255 == 0 {
				if err := ctx.Err(); err != nil {
					return 0, false, err
				}
			}
			minv[column] = inf
			used[column] = false
		}
		for {
			if err := ctx.Err(); err != nil {
				return 0, false, err
			}
			used[column0] = true
			row0 := p[column0]
			delta := inf
			column1 := 0
			base := (row0 - 1) * m
			for column := 1; column <= m; column++ {
				if column&255 == 0 {
					if err := ctx.Err(); err != nil {
						return 0, false, err
					}
				}
				if used[column] {
					continue
				}
				edge := costs[base+column-1]
				currentCost := int(edge)
				if edge == unmatchedSearchCost {
					currentCost = forbidden
				}
				current := currentCost - u[row0] - v[column]
				if current < minv[column] {
					minv[column] = current
					way[column] = column0
				}
				if minv[column] < delta {
					delta = minv[column]
					column1 = column
				}
			}
			for column := 0; column <= m; column++ {
				if column&255 == 0 {
					if err := ctx.Err(); err != nil {
						return 0, false, err
					}
				}
				if used[column] {
					u[p[column]] += delta
					v[column] -= delta
				} else {
					minv[column] -= delta
				}
			}
			column0 = column1
			if p[column0] == 0 {
				break
			}
		}
		pathLength := 0
		for {
			if pathLength&255 == 0 {
				if err := ctx.Err(); err != nil {
					return 0, false, err
				}
			}
			pathLength++
			column1 := way[column0]
			p[column0] = p[column1]
			column0 = column1
			if column0 == 0 {
				break
			}
		}
	}
	total := 0
	matchedRows := 0
	for column := 1; column <= m; column++ {
		if err := ctx.Err(); err != nil {
			return 0, false, err
		}
		row := p[column]
		if row == 0 {
			continue
		}
		edge := costs[(row-1)*m+column-1]
		if edge == unmatchedSearchCost {
			return 0, false, nil
		}
		total += int(edge)
		matchedRows++
	}
	if matchedRows != n {
		return 0, false, nil
	}
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	if witness != nil {
		for column := 1; column <= m; column++ {
			if err := ctx.Err(); err != nil {
				return 0, false, err
			}
			if row := p[column]; row != 0 {
				witness[row-1] = column - 1
			}
		}
	}
	return total, true, nil
}

type wordDistanceRow struct {
	start  int
	values []int
}

func (row wordDistanceRow) at(column, outside int) int {
	offset := column - row.start
	if offset < 0 || offset >= len(row.values) {
		return outside
	}
	return row.values[offset]
}

func boundedWordDistance(query, word []rune, limit int) int {
	distance, _ := boundedWordDistanceContext(context.Background(), query, word, limit)
	return distance
}

func boundedWordDistanceContext(ctx context.Context, query, word []rune, limit int) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	delta := len(query) - len(word)
	if delta > limit || delta < -limit {
		return limit + 1, nil
	}
	limit = min(limit, max(len(query), len(word)))
	outside := limit + 1
	width := min(len(word)+1, 2*limit+1)
	var scratch [3 * 5]int
	values := scratch[:]
	if 3*width > len(values) {
		values = make([]int, 3*width)
	}
	older := wordDistanceRow{values: values[:0:width]}
	previous := wordDistanceRow{values: values[width : width+min(len(word), limit)+1 : 2*width]}
	current := wordDistanceRow{values: values[2*width : 2*width : 3*width]}
	for column := range previous.values {
		if column%256 == 0 {
			if err := ctx.Err(); err != nil {
				return 0, err
			}
		}
		previous.values[column] = column
	}
	for i, queryRune := range query {
		if i%256 == 0 {
			if err := ctx.Err(); err != nil {
				return 0, err
			}
		}
		row := i + 1
		start := max(0, row-limit)
		end := min(len(word), row+limit)
		current.start = start
		current.values = current.values[:end-start+1]
		for column := start; column <= end; column++ {
			if column%256 == 0 && column != start {
				if err := ctx.Err(); err != nil {
					return 0, err
				}
			}
			if column == 0 {
				current.values[0] = row
				continue
			}
			substitution := previous.at(column-1, outside)
			if queryRune != word[column-1] {
				substitution++
			}
			distance := min(outside, previous.at(column, outside)+1, current.at(column-1, outside)+1, substitution)
			if i > 0 && column > 1 && queryRune == word[column-2] && query[i-1] == word[column-1] {
				distance = min(distance, older.at(column-2, outside)+1)
			}
			current.values[column-start] = distance
		}
		older, previous, current = previous, current, older
	}
	return previous.at(len(word), outside), ctx.Err()
}
