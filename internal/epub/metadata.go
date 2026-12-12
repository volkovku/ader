package epub

import (
	"fmt"
	"io"

	"ader/internal/book"
	"ader/internal/bookxml"
)

type displayMetadata struct {
	Titles  []string `xml:"title"`
	Authors []string `xml:"creator"`
}

func (m displayMetadata) bookMetadata() book.Metadata {
	metadata := book.Metadata{Title: firstText(m.Titles)}
	for _, name := range m.Authors {
		if name = normalText(name); name != "" {
			metadata.Authors = append(metadata.Authors, name)
		}
	}
	return metadata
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
