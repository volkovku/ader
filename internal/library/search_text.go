package library

import "strings"

// SearchText returns the authors, series and title with normalized whitespace.
func (entry Entry) SearchText() string {
	var authors []string
	for _, author := range entry.Metadata.Authors {
		if name := normalizeWhitespace(author); name != "" {
			authors = append(authors, name)
		}
	}

	series := normalizeWhitespace(entry.Metadata.Series)
	if entry.Metadata.SeriesNumber != nil {
		number := entry.Metadata.SeriesNumber.String()
		if number != "" {
			if series != "" {
				if padding := entry.seriesWidth - len(number); padding > 0 && isASCIINumber(number) {
					number = strings.Repeat("0", padding) + number
				}
				series += " "
			}
			series += "#" + number
		}
	}

	var blocks []string
	for _, block := range []string{strings.Join(authors, ", "), series, normalizeWhitespace(entry.Metadata.Title)} {
		if block != "" {
			blocks = append(blocks, block)
		}
	}
	return strings.Join(blocks, ". ")
}

func normalizeWhitespace(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func isASCIINumber(value string) bool {
	if value == "" {
		return false
	}
	for _, digit := range value {
		if digit < '0' || digit > '9' {
			return false
		}
	}
	return true
}
