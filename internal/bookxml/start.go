// Package bookxml contains helpers for streaming ebook metadata.
package bookxml

import (
	"encoding/xml"
	"fmt"
	"slices"
)

// Start reads the next element at the current level, skipping only named siblings.
func Start(d *xml.Decoder, name string, skip ...string) (xml.StartElement, error) {
	for {
		token, err := d.Token()
		if err != nil {
			return xml.StartElement{}, err
		}
		switch element := token.(type) {
		case xml.StartElement:
			if element.Name.Local == name {
				return element, nil
			}
			if !slices.Contains(skip, element.Name.Local) {
				return xml.StartElement{}, fmt.Errorf("expected <%s>, found <%s>", name, element.Name.Local)
			}
			if err := d.Skip(); err != nil {
				return xml.StartElement{}, err
			}
		case xml.EndElement:
			return xml.StartElement{}, fmt.Errorf("missing <%s> inside <%s>", name, element.Name.Local)
		}
	}
}
