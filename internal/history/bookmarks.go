package history

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"sort"
)

// Bookmark is a half-open range of UTF-8 bytes in the book's source text.
type Bookmark struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// UnmarshalJSON distinguishes a missing boundary from an explicit zero.
func (mark *Bookmark) UnmarshalJSON(data []byte) error {
	var fields struct{ Start, End *int }
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if fields.Start == nil || fields.End == nil {
		return errors.New("missing bookmark boundary")
	}
	*mark = Bookmark{Start: *fields.Start, End: *fields.End}
	return nil
}

func (mark Bookmark) valid() bool {
	return mark.Start >= 0 && mark.Start < mark.End
}

// Bookmarks returns the active ranges for this book in reading order.
func (s *Session) Bookmarks() ([]Bookmark, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, os.ErrClosed
	}
	var marks []Bookmark
	err := readHistory(s.filename, func(entry event) {
		if entry.BookID != s.bookID {
			return
		}
		switch entry.Type {
		case bookmarkAdded:
			marks = ReplaceBookmark(marks, *entry.Bookmark)
		case bookmarkDeleted:
			marks = slices.DeleteFunc(marks, func(old Bookmark) bool { return old == *entry.Bookmark })
		}
	})
	return marks, err
}

// AddBookmark saves a range, replacing intersecting bookmarks.
func (s *Session) AddBookmark(mark Bookmark) error {
	return s.recordBookmark(bookmarkAdded, mark)
}

func (s *Session) recordBookmark(kind string, mark Bookmark) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return os.ErrClosed
	}
	if !mark.valid() {
		return errors.New("invalid bookmark range")
	}
	return recordEvent(s.filename, event{Type: kind, BookID: s.bookID, Bookmark: &mark})
}

// ReplaceBookmark updates a sorted set of active ranges in place.
func ReplaceBookmark(marks []Bookmark, mark Bookmark) []Bookmark {
	marks = slices.DeleteFunc(marks, func(old Bookmark) bool {
		return old.overlaps(mark)
	})
	index := sort.Search(len(marks), func(i int) bool { return marks[i].Start >= mark.Start })
	return slices.Insert(marks, index, mark)
}

// DeleteBookmark removes one exact range from this book.
func (s *Session) DeleteBookmark(mark Bookmark) error {
	return s.recordBookmark(bookmarkDeleted, mark)
}

func (mark Bookmark) overlaps(other Bookmark) bool {
	return mark.Start < other.End && other.Start < mark.End
}
