// Package history records and replays reading sessions in a JSON Lines file.
package history

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	bookOpened  = "book_opened"
	pageChanged = "page_changed"
)

type event struct {
	Type            string   `json:"type"`
	BookID          string   `json:"book_id"`
	Path            string   `json:"path,omitempty"`
	Author          *string  `json:"author,omitempty"`
	Title           *string  `json:"title,omitempty"`
	Position        *int     `json:"position,omitempty"`
	ProgressPercent *float64 `json:"progress_percent,omitempty"`
}

// Session appends history for one book to the shared journal.
type Session struct {
	file   *os.File
	bookID string
}

// LastBookPath returns the most recently opened book, or an empty path if there is none.
func LastBookPath() (string, error) {
	filename, err := historyPath()
	if err != nil {
		return "", err
	}
	return lastBookPath(filename)
}

func lastBookPath(filename string) (string, error) {
	var path string
	err := readHistory(filename, func(entry event) {
		if entry.Type == bookOpened {
			path = entry.Path
		}
	})
	return path, err
}

// RecentBook describes a book and its last recorded progress.
type RecentBook struct {
	Path, Author, Title string
	ProgressPercent     *float64
}

// Recents returns distinct books in reverse order of opening.
func Recents() ([]RecentBook, error) {
	filename, err := historyPath()
	if err != nil {
		return nil, err
	}
	return recentBooks(filename)
}

func recentBooks(filename string) ([]RecentBook, error) {
	type opening struct {
		event
		order int
	}
	opens := make(map[string]opening)
	progress := make(map[string]*float64)
	order := 0
	zero := 0.0
	err := readHistory(filename, func(entry event) {
		switch entry.Type {
		case bookOpened:
			opens[entry.Path] = opening{entry, order}
			order++
		case pageChanged:
			if *entry.Position == 0 {
				progress[entry.BookID] = &zero
			} else {
				progress[entry.BookID] = entry.ProgressPercent
			}
		}
	})
	if err != nil {
		return nil, err
	}
	ordered := make([]opening, 0, len(opens))
	for _, opened := range opens {
		ordered = append(ordered, opened)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].order > ordered[j].order })
	recents := make([]RecentBook, 0, len(ordered))
	for _, opened := range ordered {
		recent := RecentBook{Path: opened.Path}
		if opened.Author != nil {
			recent.Author = *opened.Author
		}
		if opened.Title != nil {
			recent.Title = *opened.Title
		}
		percent, found := progress[opened.BookID]
		if !found {
			percent = &zero
		}
		recent.ProgressPercent = percent
		recents = append(recents, recent)
	}
	return recents, nil
}

func readHistory(filename string, visit func(event)) error {
	file, err := os.Open(filename)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("open reading history: %w", err)
	}
	defer file.Close()
	if err := readEvents(file, visit); err != nil {
		return fmt.Errorf("read history %q: %w", filename, err)
	}
	return nil
}

// OpenBook records a successful book open and returns the last saved position.
func OpenBook(path, author, title string) (*Session, int, error) {
	filename, err := historyPath()
	if err != nil {
		return nil, 0, err
	}
	return openBook(filename, path, author, title)
}

func historyPath() (string, error) {
	var base string
	switch runtime.GOOS {
	case "windows":
		base = os.Getenv("LOCALAPPDATA")
	case "darwin":
	default:
		base = os.Getenv("XDG_STATE_HOME")
	}
	if filepath.IsAbs(base) {
		return filepath.Join(base, "ader", "history.jsonl"), nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("locate reading history: %w", err)
	}
	switch runtime.GOOS {
	case "windows":
		base = filepath.Join(home, "AppData", "Local")
	case "darwin":
		base = filepath.Join(home, "Library", "Application Support")
	default:
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "ader", "history.jsonl"), nil
}

func openBook(filename, path, author, title string) (*Session, int, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, 0, fmt.Errorf("resolve book path for history: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
		return nil, 0, fmt.Errorf("create reading history directory: %w", err)
	}
	file, err := os.OpenFile(filename, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0600)
	if err != nil {
		return nil, 0, fmt.Errorf("open reading history: %w", err)
	}
	bookID, position, err := replay(file, path)
	if err != nil {
		file.Close()
		return nil, 0, fmt.Errorf("read history %q: %w", filename, err)
	}
	if bookID == "" {
		// Concurrent first opens of the same path choose the same ID.
		bookID = fmt.Sprintf("%x", sha256.Sum256([]byte(path)))
	}
	session := &Session{file: file, bookID: bookID}
	if err := session.append(event{Type: bookOpened, BookID: bookID, Path: path, Author: &author, Title: &title}); err != nil {
		session.Close()
		return nil, 0, err
	}
	return session, position, nil
}

func replay(file *os.File, path string) (string, int, error) {
	var bookID string
	positions := make(map[string]int)
	err := readEvents(file, func(entry event) {
		switch {
		case entry.Type == bookOpened && entry.Path == path:
			bookID = entry.BookID
		case entry.Type == pageChanged:
			positions[entry.BookID] = *entry.Position
		}
	})
	return bookID, positions[bookID], err
}

func readEvents(file *os.File, visit func(event)) error {
	lines := bufio.NewReader(file)
	for {
		line, err := lines.ReadBytes('\n')
		if err != nil && err != io.EOF {
			return err
		}
		var entry event
		if utf8.Valid(line) && json.Unmarshal(line, &entry) == nil && strings.TrimSpace(entry.BookID) != "" {
			switch {
			case entry.Type == bookOpened && filepath.IsAbs(entry.Path):
				visit(entry)
			case entry.Type == pageChanged && entry.Position != nil && *entry.Position >= 0:
				if percent := entry.ProgressPercent; percent == nil || (*percent >= 0 && *percent <= 100) {
					visit(entry)
				}
			}
		}
		if err == io.EOF {
			return nil
		}
	}
}

// SavePosition records the text offset and its corresponding completion percentage.
func (s *Session) SavePosition(position int, progressPercent float64) error {
	return s.append(event{Type: pageChanged, BookID: s.bookID, Position: &position, ProgressPercent: &progressPercent})
}

func (s *Session) Close() error { return s.file.Close() }

func (s *Session) append(entry event) error {
	if err := s.writeLine(entry); err != nil {
		return fmt.Errorf("append to history %q: %w", s.file.Name(), err)
	}
	return nil
}

func (s *Session) writeLine(entry event) error {
	data, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	info, err := s.file.Stat()
	if err != nil {
		return err
	}
	if info.Size() > 0 {
		var last [1]byte
		if _, err := s.file.ReadAt(last[:], info.Size()-1); err != nil {
			return err
		}
		// Isolate a previous interrupted write so the next event stays readable.
		if last[0] != '\n' {
			data = append([]byte{'\n'}, data...)
		}
	}
	_, err = s.file.Write(append(data, '\n'))
	return err
}
