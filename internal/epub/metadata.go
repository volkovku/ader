package epub

import (
	"fmt"
	"io"
	"strings"

	"ader/internal/book"
	"ader/internal/bookxml"
)

type displayMetadata struct {
	Titles     []string           `xml:"title"`
	Authors    []string           `xml:"creator"`
	Properties []metadataProperty `xml:"meta"`
}

type metadataProperty struct {
	Name    string `xml:"name,attr"`
	Content string `xml:"content,attr"`
	ID      string `xml:"id,attr"`
	Refines string `xml:"refines,attr"`
	Kind    string `xml:"property,attr"`
	Value   string `xml:",chardata"`
}

func (m displayMetadata) bookMetadata() book.Metadata {
	series, number := m.series()
	metadata := book.Metadata{Title: firstText(m.Titles), Series: series, SeriesNumber: number}
	for _, name := range m.Authors {
		if name = normalText(name); name != "" {
			metadata.Authors = append(metadata.Authors, name)
		}
	}
	return metadata
}

func (m displayMetadata) series() (string, *book.SeriesNumber) {
	var legacyName string
	var legacyNumber *book.SeriesNumber
	positions := make(map[string]*book.SeriesNumber)
	types := make(map[string]string)
	for _, property := range m.Properties {
		switch {
		case property.Kind == "group-position" && property.Refines != "":
			if number := book.ParseSeriesNumber(property.Value, true); number != nil {
				positions[property.Refines] = number
			}
		case property.Kind == "collection-type" && property.Refines != "":
			types[property.Refines] = strings.TrimSpace(property.Value)
		case property.Name == "calibre:series" && legacyName == "":
			legacyName = normalText(property.Content)
		case property.Name == "calibre:series_index" && legacyNumber == nil:
			legacyNumber = book.ParseSeriesNumber(property.Content, false)
		}
	}
	var collectionName string
	for _, property := range m.Properties {
		if property.Kind != "belongs-to-collection" {
			continue
		}
		var ref string
		if property.ID != "" {
			ref = "#" + property.ID
		}
		switch types[ref] {
		case "", "series", "set":
			name := normalText(property.Value)
			if number := positions[ref]; ref != "" && number != nil {
				return name, number
			}
			if collectionName == "" {
				collectionName = name
			}
		}
	}
	if legacyNumber != nil {
		return legacyName, legacyNumber
	}
	if collectionName != "" {
		return collectionName, nil
	}
	return legacyName, nil
}

// ReadMetadata reads the package metadata without opening any spine members.
func ReadMetadata(filename string) (book.Metadata, error) {
	p, err := openPublication(filename)
	if err != nil {
		return book.Metadata{}, err
	}
	defer p.archive.Close()
	member, err := p.packageMember()
	if err != nil {
		return book.Metadata{}, err
	}
	in, err := p.openMember(member)
	if err != nil {
		return book.Metadata{}, err
	}
	defer in.Close()
	metadata, err := readMetadata(in)
	if err != nil {
		return book.Metadata{}, fmt.Errorf("read EPUB metadata in %q: %w", member, err)
	}
	return metadata, nil
}

func readMetadata(in io.Reader) (book.Metadata, error) {
	d := newXMLDecoder(in)
	if _, err := bookxml.Start(d, "package"); err != nil {
		return book.Metadata{}, err
	}
	start, err := bookxml.Start(d, "metadata")
	if err != nil {
		return book.Metadata{}, err
	}
	var metadata displayMetadata
	if err := d.DecodeElement(&metadata, &start); err != nil {
		return book.Metadata{}, err
	}
	return metadata.bookMetadata(), nil
}
