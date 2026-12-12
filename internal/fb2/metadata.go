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
					metadata.SeriesNumber = s.firstNumber()
				} else {
					err = d.Skip()
				}
			default:
				err = d.Skip()
			}
			if err != nil {
				return book.Metadata{}, err
			}
			if metadata.SeriesNumber != nil && metadata.Title != "" && len(authors) != 0 {
				metadata.Authors = authorNames(authors)
				return metadata, nil
			}
		}
	}
}

type sequence struct {
	Number   string     `xml:"number,attr"`
	Children []sequence `xml:"sequence"`
}

func (s sequence) firstNumber() *book.SeriesNumber {
	if number := book.ParseSeriesNumber(s.Number, false); number != nil {
		return number
	}
	for _, child := range s.Children {
		if number := child.firstNumber(); number != nil {
			return number
		}
	}
	return nil
}
