package exportui

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"ader/internal/book"
	"ader/internal/bookexport"
	"ader/internal/tui/libraryui"
	"ader/internal/tui/ui"

	"github.com/rivo/uniseg"
)

func (op *operation) prepare(opened *book.Book) {
	meta := op.entry.Metadata
	if strings.TrimSpace(meta.Title) == "" {
		meta.Title = opened.Title
	}
	if len(meta.Authors) == 0 {
		meta.Authors = opened.Authors
	}
	meta.Authors = slices.Clone(meta.Authors)
	if meta.Series == "" {
		meta.Series = opened.Series
	}
	if meta.SeriesNumber == nil && meta.Series == opened.Series {
		meta.SeriesNumber = opened.SeriesNumber
	}
	op.document = bookexport.Document{Book: opened, Metadata: meta}
	format := op.exporter.Format()
	op.fields = append([]bookexport.Field{bookexport.File}, format.Fields...)
	name := meta.Title
	if strings.TrimSpace(name) == "" {
		name = op.entry.Filename()
		name = strings.TrimSuffix(name, filepath.Ext(name))
		if strings.TrimSpace(name) == "" {
			name = "Book"
		}
	} else {
		var parts []string
		if series := strings.TrimSpace(meta.Series); series != "" {
			if meta.SeriesNumber != nil {
				number := meta.SeriesNumber.String()
				integer, _, _ := strings.Cut(number, ".")
				digits := strings.TrimLeft(integer, "+-")
				if len(digits) == 1 {
					sign := strings.TrimSuffix(integer, digits)
					number = sign + "0" + strings.TrimPrefix(number, sign)
				}
				series += " #" + number
			}
			parts = append(parts, series)
		}
		var authors []string
		for _, author := range meta.Authors {
			if author = strings.TrimSpace(author); author != "" {
				authors = append(authors, author)
			}
		}
		if len(authors) > 0 {
			parts = append(parts, strings.Join(authors, ", "))
		}
		name = strings.Join(append(parts, name), ". ")
	}
	name = strings.Map(func(ch rune) rune {
		if unicode.IsControl(ch) || strings.ContainsRune(`/\:*?"<>|`, ch) {
			return '_'
		}
		return ch
	}, name)
	values := map[bookexport.Field]string{
		bookexport.File:   name,
		bookexport.Title:  ui.SanitizeText(meta.Title),
		bookexport.Author: ui.SanitizeText(strings.Join(meta.Authors, "; ")),
		bookexport.Series: ui.SanitizeText(meta.Series),
	}
	if meta.SeriesNumber != nil {
		values[bookexport.SeriesNumber] = meta.SeriesNumber.String()
	}
	for _, field := range op.fields {
		op.values = append(op.values, values[field])
	}
}

func (op *operation) stem() string {
	name := op.values[0]
	for _, suffix := range []string{".fb2.zip", ".fb2", ".epub", ".mobi", ".zip", op.exporter.Format().Suffix} {
		if len(name) >= len(suffix) && strings.EqualFold(name[len(name)-len(suffix):], suffix) {
			return name[:len(name)-len(suffix)]
		}
	}
	return name
}

func (op *operation) filename() string { return op.stem() + op.exporter.Format().Suffix }

func (op *operation) draft() (bookexport.Document, error) {
	doc := op.document
	stem := op.stem()
	device, _, _ := strings.Cut(strings.ToUpper(stem), ".")
	reserved := slices.Contains([]string{"CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9"}, strings.TrimSpace(device))
	if reserved || strings.TrimSpace(stem) == "" || stem == "." || stem == ".." || strings.ContainsAny(stem, `/\:*?"<>|`) || strings.IndexFunc(stem, unicode.IsControl) >= 0 {
		return doc, errors.New("Enter a single valid filename")
	}
	doc.Filename = op.filename()
	meta := &doc.Metadata
	if !slices.Contains(op.fields, bookexport.Series) {
		meta.Series = ""
	}
	if !slices.Contains(op.fields, bookexport.SeriesNumber) {
		meta.SeriesNumber = nil
	}
	for i, field := range op.fields {
		value := op.values[i]
		switch field {
		case bookexport.Title:
			meta.Title = strings.TrimSpace(value)
		case bookexport.Author:
			if value != ui.SanitizeText(strings.Join(meta.Authors, "; ")) {
				meta.Authors = nil
				for _, name := range strings.Split(value, ";") {
					if name = strings.TrimSpace(name); name != "" {
						meta.Authors = append(meta.Authors, name)
					}
				}
			}
		case bookexport.Series:
			meta.Series = strings.TrimSpace(value)
		case bookexport.SeriesNumber:
			value = strings.TrimSpace(value)
			meta.SeriesNumber = book.ParseSeriesNumber(value, true)
			if meta.SeriesNumber == nil {
				meta.SeriesNumber = book.ParseSeriesNumber(value, false)
			}
			if value != "" && meta.SeriesNumber == nil {
				return doc, errors.New("Enter a valid series number")
			}
		}
	}
	if strings.TrimSpace(meta.Title) == "" {
		return doc, errors.New("Enter a title")
	}
	if meta.Series == "" && meta.SeriesNumber != nil {
		return doc, errors.New("Enter a series for this number")
	}
	return doc, op.exporter.Validate(*meta)
}

func (p *ExportPresenter) edit(action libraryui.LibraryAction, ch rune) {
	if action == libraryui.SaveLibraryExport {
		p.write()
		return
	}
	count := len(p.op.fields)
	switch action {
	case libraryui.NextLibraryResult, libraryui.SelectLibraryResult, libraryui.NextLibraryTab:
		p.focused = (p.focused + 1) % count
		p.caret = len(p.op.values[p.focused])
		return
	case libraryui.PreviousLibraryResult, libraryui.PreviousLibraryTab:
		p.focused = (p.focused + count - 1) % count
		p.caret = len(p.op.values[p.focused])
		return
	}
	text := p.op.values[p.focused]
	left, right := p.caret, p.caret
	clusters := uniseg.NewGraphemes(text)
	for clusters.Next() {
		start, end := clusters.Positions()
		if end == p.caret {
			left = start
		}
		if start == p.caret {
			right = end
			break
		}
	}
	switch action {
	case libraryui.ExportLeft:
		p.caret = left
	case libraryui.ExportRight:
		p.caret = right
	case libraryui.ExportStart:
		p.caret = 0
	case libraryui.ExportEnd:
		p.caret = len(text)
	case libraryui.ExportParent, libraryui.DeleteLibraryCharacter:
		text = text[:left] + text[p.caret:]
		p.caret = left
	case libraryui.ExportDelete:
		text = text[:p.caret] + text[right:]
	case libraryui.ExportAddFavorite, libraryui.ExportShowFavorites, libraryui.ExportLaunch, libraryui.ExportHome, libraryui.ExportReplace, libraryui.ExportEdit, libraryui.EditLibraryText:
		if action == libraryui.ExportAddFavorite {
			ch = 'b'
		}
		if action == libraryui.ExportShowFavorites {
			ch = 'B'
		}
		if action == libraryui.ExportReplace {
			ch = 'y'
		}
		if action == libraryui.ExportEdit {
			ch = 'n'
		}
		if action == libraryui.ExportLaunch {
			ch = 'c'
		}
		if action == libraryui.ExportHome {
			ch = 'h'
		}
		if unicode.IsPrint(ch) {
			text = text[:p.caret] + string(ch) + text[p.caret:]
			p.caret += len(string(ch))
		}
	default:
		return
	}
	p.diagnostic = ""
	p.op.values[p.focused] = text
}
