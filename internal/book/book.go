// Package book holds the logical content of a book before pagination.
package book

import "strings"

// Location identifies either a standalone book file or one exact archive member.
type Location struct {
	Path   string // Standalone file or archive path; absolute when returned by a library or history.
	Member string // Exact slash-separated ZIP or 7z member; empty for a standalone file.
}

// Metadata is the bibliographic information needed to list a book.
type Metadata struct {
	Title        string
	Authors      []string
	Series       string
	SeriesNumber *SeriesNumber
}

// Book contains the content in reading order. Importers assign book-wide IDs
// so that links can cross source document boundaries.
type Book struct {
	Title        string
	Authors      []string
	Series       string
	SeriesNumber *SeriesNumber
	Language     string
	Contents     []Block
	TOC          []TOCEntry
	Resources    map[string]Resource
	CoverID      string // Optional key in Resources.
}

// TOCEntry points to the ID of a block or inline element.
type TOCEntry struct {
	Title    string
	TargetID string
	Children []TOCEntry
}

type Resource struct {
	MediaType string
	Data      []byte
}

type BlockKind uint8

const (
	Paragraph BlockKind = iota
	Heading
	Section
	Quotation
	Verse
	List
	ListItem
	ChapterTitle // Contains the heading blocks of one chapter.
	TitlePage    // Contains the primary body title as printed in the book.
	Definition   // A term or description containing ordered children.
	Preformatted
	Separator
)

// Block holds either ordered Children (sections, quotations and lists) or
// ordered Inlines (headings, paragraphs and verse). An empty paragraph can
// represent an explicit blank line.
type Block struct {
	Kind     BlockKind
	ID       string
	Inlines  []Inline
	Children []Block
}

type InlineKind uint8

const (
	Text InlineKind = iota
	LineBreak
	Image
	Superscript
	Subscript
	ScriptEnd
)

// Inline is one run with uniform formatting. Importers split text at style
// or link boundaries and retain spaces between adjacent runs.
type Inline struct {
	Kind       InlineKind
	ID         string
	Text       string // Text content, or alternative text for an image.
	Emphasis   bool
	Strong     bool
	Quotation  bool
	Link       string // "#id" for an internal target, or an external URL.
	ResourceID string // Key in Book.Resources for an image.
}

// HasScriptContent reports whether the runs need superscript or subscript delimiters.
func HasScriptContent(runs []Inline) bool {
	for _, run := range runs {
		if run.Kind == Image || (run.Kind == Text && strings.TrimSpace(run.Text) != "") {
			return true
		}
	}
	return false
}
