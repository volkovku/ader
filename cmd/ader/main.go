package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"ader/internal/fb2"
	"ader/internal/history"
	"ader/internal/tui"
)

func main() {
	if len(os.Args) > 2 {
		fmt.Fprintln(os.Stderr, "usage: ader [book.fb2 | book.fb2.zip]")
		os.Exit(2)
	}
	var err error
	if len(os.Args) == 2 {
		err = readBook(os.Args[1], false)
	} else {
		err = resumeBook()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "ader:", err)
		os.Exit(1)
	}
}

func resumeBook() error {
	path, err := history.LastBookPath()
	if err != nil {
		return err
	}
	if path == "" {
		return tui.Run(nil, 0, nil)
	}
	return readBook(path, true)
}

func readBook(path string, missingIsEmpty bool) error {
	b, err := fb2.Open(path)
	if err != nil {
		if missingIsEmpty && errors.Is(err, os.ErrNotExist) {
			return tui.Run(nil, 0, nil)
		}
		return fmt.Errorf("%s: %w", path, err)
	}
	session, position, err := history.OpenBook(path, strings.Join(b.Authors, ", "), b.Title)
	if err != nil {
		return err
	}
	defer session.Close()
	return tui.Run(b, position, session.SavePosition)
}
