package library

import "strings"

type searchFieldKind uint8

const (
	searchFieldAuthor searchFieldKind = iota
	searchFieldSeries
	searchFieldSeriesNumber
	searchFieldTitle
	searchFieldFallbackTitle
)

type entrySearchField struct {
	kind     searchFieldKind
	scanText string
	start    int
	end      int
}

// SearchText returns the authors, series and title with normalized whitespace.
func (entry Entry) SearchText() string {
	return formatEntrySearchText(entry, false, nil)
}

// formatEntrySearchText shares the field-aware formatter between search text
// and display labels. Display labels optionally supply the filename fallback,
// which is never returned as a searchable field.
func formatEntrySearchText(entry Entry, fallbackFilename bool, visit func(entrySearchField)) string {
	var authors []string
	for _, author := range entry.Metadata.Authors {
		if name := normalizeWhitespace(author); name != "" {
			authors = append(authors, name)
		}
	}

	series := normalizeWhitespace(entry.Metadata.Series)
	number := ""
	if entry.Metadata.SeriesNumber != nil {
		number = entry.Metadata.SeriesNumber.String()
	}

	var builder strings.Builder
	addField := func(kind searchFieldKind, scanText, display string) {
		start := builder.Len()
		builder.WriteString(display)
		if visit != nil {
			visit(entrySearchField{kind: kind, scanText: scanText, start: start, end: builder.Len()})
		}
	}
	startBlock := func() {
		if builder.Len() > 0 {
			builder.WriteString(". ")
		}
	}

	if len(authors) > 0 {
		startBlock()
		for index, author := range authors {
			if index > 0 {
				builder.WriteString(", ")
			}
			addField(searchFieldAuthor, author, author)
		}
	}
	if series != "" || number != "" {
		startBlock()
		if series != "" {
			addField(searchFieldSeries, series, series)
		}
		if number != "" {
			display := number
			if series != "" {
				if padding := entry.seriesWidth - len(number); padding > 0 && isASCIINumber(number) {
					display = strings.Repeat("0", padding) + number
				}
				builder.WriteByte(' ')
			}
			builder.WriteByte('#')
			addField(searchFieldSeriesNumber, number, display)
		}
	}
	title := normalizeWhitespace(entry.Metadata.Title)
	if title != "" {
		startBlock()
		addField(searchFieldTitle, title, title)
	} else if fallbackFilename && strings.TrimSpace(entry.Metadata.Title) == "" {
		if name := normalizeWhitespace(entry.Filename()); name != "" {
			startBlock()
			addField(searchFieldFallbackTitle, name, name)
		}
	}
	return builder.String()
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
