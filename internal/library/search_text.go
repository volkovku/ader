package library

import "strings"

// SearchText returns the entry's authors followed by its title with whitespace normalized.
func (entry Entry) SearchText() string {
	var fields []string
	for _, author := range entry.Metadata.Authors {
		fields = append(fields, strings.Fields(author)...)
	}
	fields = append(fields, strings.Fields(entry.Metadata.Title)...)
	return strings.Join(fields, " ")
}
