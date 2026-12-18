package library

import (
	"context"
	"math/bits"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

type searchIndex struct {
	documents     []searchDocument
	documentRunes map[rune]searchPostings
	words         []searchWord
	wordRunes     map[rune][]int
	wordBigrams   map[searchBigram][]int
}

type searchDocument struct {
	entryIndex int
	text       string
	key        string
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

func buildSearchIndex(ctx context.Context, entries []Entry) (*searchIndex, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	documents := make([]searchDocument, 0, len(entries))
	for offset, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if text := strings.ToLower(entry.SearchText()); text != "" {
			documents = append(documents, searchDocument{entryIndex: offset, text: text, key: entry.ID.Key})
		}
	}
	return buildSearchDocuments(ctx, documents)
}

func buildTitleSearchIndex(ctx context.Context, entries []Entry) (*searchIndex, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	documents := make([]searchDocument, 0, len(entries))
	for offset, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if text := strings.ToLower(normalizeWhitespace(entry.Metadata.Title)); text != "" {
			documents = append(documents, searchDocument{entryIndex: offset, text: text, key: entry.ID.Key})
		}
	}
	return buildSearchDocuments(ctx, documents)
}

// buildSearchDocuments takes ownership of documents and may sort them in place.
func buildSearchDocuments(ctx context.Context, documents []searchDocument) (*searchIndex, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	index := &searchIndex{
		documents:     documents,
		documentRunes: make(map[rune]searchPostings),
		wordRunes:     make(map[rune][]int),
		wordBigrams:   make(map[searchBigram][]int),
	}
	slices.SortFunc(index.documents, func(left, right searchDocument) int {
		if order := strings.Compare(left.text, right.text); order != 0 {
			return order
		}
		return strings.Compare(left.key, right.key)
	})
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	bitmapWords := (len(index.documents) + 63) / 64
	var ascii [utf8.RuneSelf]searchPostings
	otherRunes := make(map[rune]*searchPostings)
	wordIDs := make(map[string]int)
	addWord := func(word string, documentID int) error {
		wordID, found := wordIDs[word]
		if !found {
			wordID = len(index.words)
			wordIDs[word] = wordID
			index.words = append(index.words, searchWord{text: word, runeCount: utf8.RuneCountInString(word)})
		}
		return index.words[wordID].documents.add(ctx, documentID, bitmapWords)
	}

	for documentID, document := range index.documents {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		start := -1
		lettersOnly := true
		runeCount := 0
		for offset, char := range document.text {
			runeCount++
			if runeCount%256 == 0 {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
			}
			var postings *searchPostings
			if char < utf8.RuneSelf {
				postings = &ascii[char]
			} else {
				postings = otherRunes[char]
				if postings == nil {
					postings = &searchPostings{}
					otherRunes[char] = postings
				}
			}
			if err := postings.add(ctx, documentID, bitmapWords); err != nil {
				return nil, err
			}

			letter := unicode.IsLetter(char)
			if letter || unicode.IsMark(char) || unicode.IsNumber(char) {
				if start < 0 {
					start = offset
					lettersOnly = true
				}
				lettersOnly = lettersOnly && letter
			} else if start >= 0 {
				if lettersOnly {
					if err := addWord(document.text[start:offset], documentID); err != nil {
						return nil, err
					}
				}
				start = -1
			}
		}
		if start >= 0 && lettersOnly {
			if err := addWord(document.text[start:], documentID); err != nil {
				return nil, err
			}
		}
	}

	for char, postings := range ascii {
		if postings.count != 0 {
			index.documentRunes[rune(char)] = postings
		}
	}
	for char, postings := range otherRunes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		index.documentRunes[char] = *postings
	}
	for wordID, word := range index.words {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var previous rune
		for offset, char := range word.text {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			index.wordRunes[char] = appendUniqueID(index.wordRunes[char], wordID)
			if offset != 0 {
				pair := searchBigram{first: previous, second: char}
				index.wordBigrams[pair] = appendUniqueID(index.wordBigrams[pair], wordID)
			}
			previous = char
		}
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

func (postings searchPostings) contains(id int) bool {
	if postings.dense != nil {
		return postings.dense[id/64]&(uint64(1)<<(id%64)) != 0
	}
	_, found := slices.BinarySearch(postings.sparse, id)
	return found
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
	return postings.visitBitmap(ctx, nil, visit)
}

func (postings searchPostings) visitBitmap(ctx context.Context, required []searchPostings, visit func(int) bool) error {
	for offset, word := range postings.dense {
		if err := ctx.Err(); err != nil {
			return err
		}
		for i, other := range required {
			word &= other.dense[offset]
			if word == 0 {
				break
			}
			if (i+1)%256 == 0 {
				if err := ctx.Err(); err != nil {
					return err
				}
			}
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

func (index *searchIndex) visitLegacyCandidates(ctx context.Context, terms []string, visit func(documentID int) bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	seen := make(map[rune]struct{})
	var required []searchPostings
	shortest := 0
	for _, term := range terms {
		for _, char := range term {
			if err := ctx.Err(); err != nil {
				return err
			}
			if _, found := seen[char]; found {
				continue
			}
			seen[char] = struct{}{}
			postings, found := index.documentRunes[char]
			if !found {
				return ctx.Err()
			}
			if len(required) > 0 && postings.count < required[shortest].count {
				shortest = len(required)
			}
			required = append(required, postings)
		}
	}
	if len(required) == 0 {
		return ctx.Err()
	}
	required[0], required[shortest] = required[shortest], required[0]
	if required[0].dense != nil {
		// Dense sets exceed the same size cutoff, so every larger set is dense too.
		return required[0].visitBitmap(ctx, required[1:], visit)
	}
	return required[0].visitIDs(ctx, func(id int) bool {
		for _, postings := range required[1:] {
			if ctx.Err() != nil {
				return false
			}
			if !postings.contains(id) {
				return true
			}
		}
		return visit(id)
	})
}

type searchScore struct {
	documentID int
	edits      int
	skips      int
}

// keepSearchScore keeps the best scores in rank order using at most cap(best) slots.
func keepSearchScore(best []searchScore, score searchScore) []searchScore {
	position := sort.Search(len(best), func(i int) bool {
		current := best[i]
		if score.edits != current.edits {
			return score.edits < current.edits
		}
		if score.skips != current.skips {
			return score.skips < current.skips
		}
		return score.documentID < current.documentID
	})
	if position == cap(best) {
		return best
	}
	if len(best) < cap(best) {
		best = append(best, searchScore{})
	}
	copy(best[position+1:], best[position:])
	best[position] = score
	return best
}

func (index *searchIndex) search(ctx context.Context, query string) ([]int, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if query == "" {
		return nil, ctx.Err()
	}
	results := make([]int, 0, SearchResultLimit)
	equalStart, _ := slices.BinarySearchFunc(index.documents, query, func(document searchDocument, query string) int {
		return strings.Compare(document.text, query)
	})
	equalEnd := equalStart
	for ; equalEnd < len(index.documents) && index.documents[equalEnd].text == query; equalEnd++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		results = append(results, equalEnd)
		if len(results) == SearchResultLimit {
			return index.finishSearch(ctx, results)
		}
	}

	terms := strings.Fields(query)
	err := index.visitLegacyCandidates(ctx, terms, func(id int) bool {
		if (id < equalStart || id >= equalEnd) && strings.Contains(index.documents[id].text, query) {
			results = append(results, id)
		}
		return len(results) < SearchResultLimit
	})
	if err != nil {
		return nil, err
	}
	if len(results) == SearchResultLimit {
		return index.finishSearch(ctx, results)
	}
	best := make([]searchScore, 0, SearchResultLimit-len(results))
	substrings := results[equalEnd-equalStart:]
	minimumSkips := 0
	if len(terms) == 1 {
		minimumSkips = 1
	}
	err = index.visitLegacyCandidates(ctx, terms, func(id int) bool {
		if id >= equalStart && id < equalEnd {
			return true
		}
		// Substring IDs and this visit follow the same order.
		if len(substrings) > 0 && id == substrings[0] {
			substrings = substrings[1:]
			return true
		}
		score, matched := matchSearchTerms(ctx, index.documents[id].text, terms, nil, id)
		if matched {
			best = keepSearchScore(best, score)
			// Later IDs lose ties once all remaining slots have the minimum score.
			if len(best) == cap(best) && best[len(best)-1].skips == minimumSkips {
				return false
			}
		}
		return ctx.Err() == nil
	})
	if err != nil {
		return nil, err
	}
	for _, score := range best {
		results = append(results, score.documentID)
	}
	if len(results) == SearchResultLimit {
		return index.finishSearch(ctx, results)
	}
	return index.searchTypoTerms(ctx, terms, results)
}

func (index *searchIndex) finishSearch(ctx context.Context, results []int) ([]int, error) {
	for i, id := range results {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		results[i] = index.documents[id].entryIndex
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return results, nil
}

func matchSearchTerms(ctx context.Context, text string, terms []string, corrections []map[int]int, id int) (searchScore, bool) {
	score := searchScore{documentID: id}
	for i, term := range terms {
		if ctx.Err() != nil {
			return searchScore{}, false
		}
		if strings.Contains(text, term) {
			continue
		}
		skips, found, err := subsequenceSkips(ctx, text, term)
		if err != nil {
			return searchScore{}, false
		}
		if found {
			score.skips += skips
			continue
		}
		if corrections == nil || corrections[i][id] == 0 {
			return searchScore{}, false
		}
		score.edits += corrections[i][id]
	}
	return score, true
}

func (index *searchIndex) searchTypoTerms(ctx context.Context, terms []string, results []int) ([]int, error) {
	corrections := make([]map[int]int, len(terms))
	for i, term := range terms {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		query := []rune(term)
		if len(query) < 4 {
			continue
		}
		eligible := true
		for _, char := range query {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if !unicode.IsLetter(char) {
				eligible = false
				break
			}
		}
		if !eligible {
			continue
		}
		limit := 1
		if len(query) >= 8 {
			limit = 2
		}
		termCorrections, err := index.findCorrections(ctx, query, limit)
		if err != nil {
			return nil, err
		}
		corrections[i] = termCorrections
	}

	best := make([]searchScore, 0, SearchResultLimit-len(results))
	for i, termCorrections := range corrections {
		for id := range termCorrections {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			// A document can appear in the postings for several corrected terms.
			seen := false
			for _, earlier := range corrections[:i] {
				if earlier[id] != 0 {
					seen = true
					break
				}
			}
			if seen {
				continue
			}
			score, matched := matchSearchTerms(ctx, index.documents[id].text, terms, corrections, id)
			if matched && score.edits > 0 {
				best = keepSearchScore(best, score)
			}
		}
	}
	for _, score := range best {
		results = append(results, score.documentID)
	}
	return index.finishSearch(ctx, results)
}

func (index *searchIndex) findCorrections(ctx context.Context, query []rune, limit int) (map[int]int, error) {
	// Keep the shortest postings by length, breaking ties by query position.
	// An edit can destroy up to three adjacent pairs, or one rune occurrence.
	pairCount := 3*limit + 1
	usePairs := len(query)-1 >= pairCount
	choices := min(len(query), limit+1)
	positions := len(query)
	if usePairs {
		choices = pairCount
		positions--
	}
	shortest := make([][]int, 0, choices)
	for i := 0; i < positions; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var posting []int
		if usePairs {
			posting = index.wordBigrams[searchBigram{first: query[i], second: query[i+1]}]
		} else {
			posting = index.wordRunes[query[i]]
		}
		position := sort.Search(len(shortest), func(i int) bool {
			return len(posting) < len(shortest[i])
		})
		if position == choices {
			continue
		}
		if len(shortest) < choices {
			shortest = append(shortest, nil)
		}
		copy(shortest[position+1:], shortest[position:])
		shortest[position] = posting
	}

	seen := make(map[int]struct{})
	var corrections map[int]int
	for _, posting := range shortest {
		for _, wordID := range posting {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if _, found := seen[wordID]; found {
				continue
			}
			seen[wordID] = struct{}{}
			word := index.words[wordID]
			if word.runeCount < len(query)-limit || word.runeCount-len(query) > limit {
				continue
			}
			distance, err := boundedWordDistanceContext(ctx, query, []rune(word.text), limit)
			if err != nil {
				return nil, err
			}
			if distance == 0 || distance > limit {
				continue
			}
			if corrections == nil {
				corrections = make(map[int]int)
			}
			err = word.documents.visitIDs(ctx, func(id int) bool {
				if previous := corrections[id]; previous == 0 || previous > distance {
					corrections[id] = distance
				}
				return true
			})
			if err != nil {
				return nil, err
			}
		}
	}
	return corrections, ctx.Err()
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
