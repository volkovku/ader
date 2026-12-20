package library

// Keep a max heap ordered by compare, with the worst entry at index zero.
func keepBestSearchResult[T any](results []T, candidate T, compare func(T, T) int) []T {
	if len(results) < SearchResultLimit {
		results = append(results, candidate)
		for index := len(results) - 1; index > 0; {
			parent := (index - 1) / 2
			if compare(results[parent], results[index]) >= 0 {
				break
			}
			results[parent], results[index] = results[index], results[parent]
			index = parent
		}
		return results
	}
	if len(results) == 0 || compare(candidate, results[0]) >= 0 {
		return results
	}
	results[0] = candidate
	for index := 0; ; {
		left := 2*index + 1
		if left >= len(results) {
			break
		}
		worst := left
		if right := left + 1; right < len(results) && compare(results[right], results[left]) > 0 {
			worst = right
		}
		if compare(results[index], results[worst]) >= 0 {
			break
		}
		results[index], results[worst] = results[worst], results[index]
		index = worst
	}
	return results
}
