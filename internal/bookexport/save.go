package bookexport

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"ader/internal/book"
)

// Destination captures the exact file inspected before requesting replacement.
type Destination struct {
	path     string
	source   book.Location
	existing os.FileInfo
}

func Inspect(path string, source book.Location) (Destination, error) {
	dest := Destination{path: path, source: source}
	original, err := os.Stat(source.Path)
	if err != nil {
		return dest, err
	}
	target, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return dest, nil
	}
	if err != nil {
		return dest, err
	}
	if !target.Mode().IsRegular() {
		return dest, errors.New("Choose a regular file")
	}
	if os.SameFile(original, target) {
		return dest, errors.New("Choose a different name to protect the source")
	}
	dest.existing = target
	return dest, nil
}

func (d Destination) Exists() bool { return d.existing != nil }

func (d Destination) publish(temp string) error {
	if d.existing == nil {
		return publishNew(temp, d.path)
	}
	current, err := Inspect(d.path, d.source)
	if err != nil {
		return err
	}
	if !current.Exists() || !os.SameFile(d.existing, current.existing) ||
		current.existing.Size() != d.existing.Size() || !current.existing.ModTime().Equal(d.existing.ModTime()) {
		return fmt.Errorf("%s changed. Confirm again", filepath.Base(d.path))
	}
	return os.Rename(temp, d.path)
}

// Save owns a single write. Cancellation and publication share the same lock.
type Save struct {
	mu        sync.Mutex
	published bool
	cancel    context.CancelFunc
	ctx       context.Context
}

func NewSave() *Save {
	ctx, cancel := context.WithCancel(context.Background())
	return &Save{ctx: ctx, cancel: cancel}
}

// Cancel reports whether publication already happened.
func (s *Save) Cancel() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cancel()
	return s.published
}

// Write publishes a complete file exclusively, or replaces the inspected
// regular file after confirmation and a second identity check.
func (s *Save) Write(dest Destination, exporter Exporter, doc Document) error {
	s.mu.Lock()
	if err := s.ctx.Err(); err != nil {
		s.mu.Unlock()
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(dest.path), ".ader-export-*")
	s.mu.Unlock()
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	err = exporter.Write(s.ctx, temp, doc)
	closeErr := temp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ctx.Err(); err != nil {
		return err
	}
	if err := dest.publish(temp.Name()); err != nil {
		return err
	}
	s.published = true
	return nil
}
