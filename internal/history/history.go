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
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	bookOpened      = "book_opened"
	pageChanged     = "page_changed"
	themeChanged    = "theme_changed"
	fileViewChanged = "file_view_changed"
)

type event struct {
	Type            string   `json:"type"`
	BookID          string   `json:"book_id,omitempty"`
	Path            string   `json:"path,omitempty"`
	Author          *string  `json:"author,omitempty"`
	Title           *string  `json:"title,omitempty"`
	Position        *int     `json:"position,omitempty"`
	ProgressPercent *float64 `json:"progress_percent,omitempty"`
	ThemeID         string   `json:"theme_id,omitempty"`
	ShowFilename    *bool    `json:"show_filename,omitempty"`
}

// Session appends history for one book to the shared journal.
type Session struct {
	file   *os.File
	bookID string
}

// Startup contains the last book path and the reader's saved preferences.
type Startup struct {
	BookPath, ThemeID string
	ShowFilename      bool
}

func ReadStartup(availableThemes []string) (Startup, error) {
	filename, err := historyPath()
	if err != nil {
		return Startup{}, err
	}
	return readStartup(filename, availableThemes)
}

func readStartup(filename string, availableThemes []string) (Startup, error) {
	var state Startup
	err := readHistory(filename, func(entry event) {
		switch {
		case entry.Type == bookOpened:
			state.BookPath = entry.Path
		case entry.Type == themeChanged && slices.Contains(availableThemes, entry.ThemeID):
			state.ThemeID = entry.ThemeID
		case entry.Type == fileViewChanged:
			state.ShowFilename = *entry.ShowFilename
		}
	})
	return state, err
}

// SaveTheme records a confirmed theme selection independently of any book.
func SaveTheme(themeID string) error {
	return savePreference(event{Type: themeChanged, ThemeID: themeID})
}

// SaveFileView records the file browser's display mode.
func SaveFileView(showFilename bool) error {
	return savePreference(event{Type: fileViewChanged, ShowFilename: &showFilename})
}

func savePreference(entry event) error {
	filename, err := historyPath()
	if err != nil {
		return err
	}
	return appendPreference(filename, entry)
}

func appendPreference(filename string, entry event) error {
	file, err := openJournal(filename)
	if err != nil {
		return err
	}
	defer file.Close()
	return appendEvent(file, entry)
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
	file, err := openJournal(filename)
	if err != nil {
		return nil, 0, err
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
	if err := appendEvent(file, event{Type: bookOpened, BookID: bookID, Path: path, Author: &author, Title: &title}); err != nil {
		session.Close()
		return nil, 0, err
	}
	return session, position, nil
}

func openJournal(filename string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
		return nil, fmt.Errorf("create reading history directory: %w", err)
	}
	file, err := os.OpenFile(filename, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0600)
	if err != nil {
		return nil, fmt.Errorf("open reading history: %w", err)
	}
	return file, nil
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
		if utf8.Valid(line) && json.Unmarshal(line, &entry) == nil && entry.valid() {
			visit(entry)
		}
		if err == io.EOF {
			return nil
		}
	}
}

func (e event) valid() bool {
	switch e.Type {
	case bookOpened:
		return strings.TrimSpace(e.BookID) != "" && filepath.IsAbs(e.Path)
	case pageChanged:
		percent := e.ProgressPercent
		return strings.TrimSpace(e.BookID) != "" && e.Position != nil && *e.Position >= 0 &&
			(percent == nil || (*percent >= 0 && *percent <= 100))
	case themeChanged:
		return strings.TrimSpace(e.ThemeID) != ""
	case fileViewChanged:
		return e.ShowFilename != nil
	}
	return false
}

// SavePosition records the text offset and its corresponding completion percentage.
func (s *Session) SavePosition(position int, progressPercent float64) error {
	return appendEvent(s.file, event{Type: pageChanged, BookID: s.bookID, Position: &position, ProgressPercent: &progressPercent})
}

func (s *Session) Close() error { return s.file.Close() }

func appendEvent(file *os.File, entry event) error {
	if err := writeLine(file, entry); err != nil {
		return fmt.Errorf("append to history %q: %w", file.Name(), err)
	}
	return nil
}

func writeLine(file *os.File, entry event) error {
	data, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if info.Size() > 0 {
		var last [1]byte
		if _, err := file.ReadAt(last[:], info.Size()-1); err != nil {
			return err
		}
		// Isolate a previous interrupted write so the next event stays readable.
		if last[0] != '\n' {
			data = append([]byte{'\n'}, data...)
		}
	}
	_, err = file.Write(append(data, '\n'))
	return err
}
