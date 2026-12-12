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

	var title string
	var authors []author
	for {
		token, err := d.Token()
		if err != nil {
			return book.Metadata{}, err
		}
		switch element := token.(type) {
		case xml.EndElement:
			return book.Metadata{Title: title, Authors: authorNames(authors)}, nil
		case xml.StartElement:
			switch element.Name.Local {
			case "book-title":
				err = d.DecodeElement(&title, &element)
				title = strings.TrimSpace(title)
			case "author":
				var a author
				err = d.DecodeElement(&a, &element)
				authors = append(authors, a)
			default:
				// In FB2, authors and title precede the remaining metadata.
				// Stop before opening an annotation or any other following field.
				if title != "" && len(authors) != 0 {
					return book.Metadata{Title: title, Authors: authorNames(authors)}, nil
				}
				err = d.Skip()
			}
			if err != nil {
				return book.Metadata{}, err
			}
		}
	}
}
