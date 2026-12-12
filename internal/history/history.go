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
	file, err := os.Open(filename)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("open reading history: %w", err)
	}
	defer file.Close()
	var path string
	if err := readEvents(file, func(entry event) {
		if entry.Type == bookOpened {
			path = entry.Path
		}
	}); err != nil {
		return "", fmt.Errorf("read history %q: %w", filename, err)
	}
	return path, nil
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
