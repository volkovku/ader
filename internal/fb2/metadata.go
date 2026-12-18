package fb2

import (
	"encoding/xml"
	"io"
	"strings"

	"ader/internal/book"
	"ader/internal/bookxml"
)

func readMetadata(input io.Reader) (book.Metadata, error) {
	d := newDecoder(input)
	for _, name := range []string{"FictionBook", "description", "title-info"} {
		var skip []string
		if name == "description" {
			skip = []string{"stylesheet"}
		}
		if _, err := bookxml.Start(d, name, skip...); err != nil {
			return book.Metadata{}, err
		}
	}

	var metadata book.Metadata
	var authors []author
	for {
		token, err := d.Token()
		if err != nil {
			return book.Metadata{}, err
		}
		switch element := token.(type) {
		case xml.EndElement:
			metadata.Authors = authorNames(authors)
			return metadata, nil
		case xml.StartElement:
			switch element.Name.Local {
			case "book-title":
				err = d.DecodeElement(&metadata.Title, &element)
				metadata.Title = strings.TrimSpace(metadata.Title)
			case "author":
				var a author
				err = d.DecodeElement(&a, &element)
				authors = append(authors, a)
			case "sequence":
				if metadata.SeriesNumber == nil {
					var s sequence
					err = d.DecodeElement(&s, &element)
					if err == nil {
						s.apply(&metadata)
					}
				} else {
					err = d.Skip()
				}
			default:
				err = d.Skip()
			}
			if err != nil {
				return book.Metadata{}, err
			}
		}
	}
}

type sequence struct {
	Name     string     `xml:"name,attr"`
	Number   string     `xml:"number,attr"`
	Children []sequence `xml:"sequence"`
}

func (s sequence) apply(metadata *book.Metadata) {
	name := strings.TrimSpace(s.Name)
	if number := book.ParseSeriesNumber(s.Number, false); number != nil {
		metadata.Series = name
		metadata.SeriesNumber = number
		return
	}
	if metadata.Series == "" {
		metadata.Series = name
	}
	for _, child := range s.Children {
		child.apply(metadata)
		if metadata.SeriesNumber != nil {
			return
		}
	}
}
