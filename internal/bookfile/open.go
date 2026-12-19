// Package bookfile dispatches supported ebook files to their format readers.
package bookfile

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"ader/internal/book"
	"ader/internal/epub"
	"ader/internal/fb2"
)

var ErrInvalidLocation = errors.New("invalid book location")
var ErrArchiveMemberNotFound = errors.New("book archive member not found")
var ErrArchiveMemberAmbiguous = errors.New("ambiguous book archive member")

func ValidArchiveMember(name string) bool {
	if name == "" || !utf8.ValidString(name) || strings.HasPrefix(name, "/") ||
		strings.ContainsAny(name, "\\:") {
		return false
	}
	for _, char := range name {
		if unicode.IsControl(char) {
			return false
		}
	}
	for _, component := range strings.Split(name, "/") {
		if component == "" || component == "." || component == ".." {
			return false
		}
	}
	return path.Clean(name) == name
}

func validateArchiveLocation(location book.Location) error {
	extension := filepath.Ext(location.Path)
	if !ValidArchiveMember(location.Member) || (!strings.EqualFold(extension, ".zip") && !strings.EqualFold(extension, ".7z")) {
		return fmt.Errorf("%w: %+v", ErrInvalidLocation, location)
	}
	memberExt := path.Ext(location.Member)
	if !strings.EqualFold(memberExt, ".fb2") && !strings.EqualFold(memberExt, ".epub") {
		return fmt.Errorf("%w: unsupported archive member %q", ErrInvalidLocation, location.Member)
	}
	return nil
}

func OpenLocation(ctx context.Context, location book.Location) (*book.Book, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if location.Member == "" {
		opened, err := Open(location.Path)
		if contextErr := ctx.Err(); contextErr != nil {
			return nil, contextErr
		}
		return opened, err
	}
	if err := validateArchiveLocation(location); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	file, err := os.Open(location.Path)
	if contextErr := ctx.Err(); contextErr != nil {
		if file != nil {
			file.Close()
		}
		return nil, contextErr
	}
	if err != nil {
		if file != nil {
			file.Close()
		}
		return nil, archiveError(err, location)
	}
	defer file.Close()
	opened, err := OpenLocationFile(ctx, file, location)
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, contextErr
	}
	return opened, err
}

// OpenLocationFile decodes location from an already opened regular file.
// The caller retains ownership of file and must verify it before calling.
func OpenLocationFile(ctx context.Context, file *os.File, location book.Location) (*book.Book, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, contextErr
	}
	if err != nil {
		if location.Member != "" {
			return nil, archiveError(err, location)
		}
		return nil, err
	}
	if location.Member == "" {
		opened, err := openStandaloneFile(ctx, file, info.Size(), location.Path)
		if contextErr := ctx.Err(); contextErr != nil {
			return nil, contextErr
		}
		return opened, err
	}
	if err := validateArchiveLocation(location); err != nil {
		return nil, err
	}
	opened, err := openArchiveMember(ctx, file, info.Size(), location)
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, contextErr
	}
	return opened, err
}

func openStandaloneFile(ctx context.Context, file *os.File, size int64, name string) (*book.Book, error) {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".fb2":
		opened, err := fb2.OpenReader(file)
		if contextErr := ctx.Err(); contextErr != nil {
			return nil, contextErr
		}
		return opened, err
	case ".epub":
		opened, err := epub.OpenReader(file, size)
		if contextErr := ctx.Err(); contextErr != nil {
			return nil, contextErr
		}
		return opened, err
	case ".zip":
		archive, err := zip.NewReader(file, size)
		if contextErr := ctx.Err(); contextErr != nil {
			return nil, contextErr
		}
		if err != nil {
			return nil, err
		}
		var member *zip.File
		for _, candidate := range archive.File {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if !candidate.FileInfo().IsDir() && strings.EqualFold(filepath.Ext(candidate.Name), ".fb2") {
				if member != nil {
					return nil, fmt.Errorf("archive contains multiple FB2 files")
				}
				member = candidate
			}
		}
		if member == nil {
			return nil, fmt.Errorf("archive contains no FB2 file")
		}
		reader, err := member.Open()
		if contextErr := ctx.Err(); contextErr != nil {
			if reader != nil {
				reader.Close()
			}
			return nil, contextErr
		}
		if err != nil {
			return nil, err
		}
		defer reader.Close()
		opened, err := fb2.OpenReader(reader)
		if contextErr := ctx.Err(); contextErr != nil {
			return nil, contextErr
		}
		return opened, err
	default:
		return nil, fmt.Errorf("expected an .fb2, .zip or .epub file")
	}
}

func openArchiveMember(ctx context.Context, file *os.File, size int64, location book.Location) (*book.Book, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.EqualFold(filepath.Ext(location.Path), ".7z") {
		return open7zMember(ctx, file, size, location)
	}
	archive, err := zip.NewReader(file, size)
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, contextErr
	}
	if err != nil {
		return nil, archiveError(err, location)
	}
	var member *zip.File
	for _, candidate := range archive.File {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if candidate.Name != location.Member || !candidate.FileInfo().Mode().IsRegular() {
			continue
		}
		if member != nil {
			if contextErr := ctx.Err(); contextErr != nil {
				return nil, contextErr
			}
			return nil, memberAmbiguousError(location)
		}
		member = candidate
	}
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, contextErr
	}
	if member == nil {
		return nil, memberNotFoundError(location)
	}
	reader, err := member.Open()
	if contextErr := ctx.Err(); contextErr != nil {
		if reader != nil {
			reader.Close()
		}
		return nil, contextErr
	}
	if err != nil {
		if reader != nil {
			reader.Close()
		}
		return nil, archiveError(err, location)
	}
	return decodeArchiveMember(ctx, reader, location)
}

func decodeArchiveMember(ctx context.Context, reader io.ReadCloser, location book.Location) (*book.Book, error) {
	return decodeArchiveMemberWith(ctx, reader, location, nil)
}

func decodeArchiveMemberWith(ctx context.Context, reader io.ReadCloser, location book.Location, complete func(context.Context) error) (*book.Book, error) {
	defer reader.Close()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var opened *book.Book
	var err error
	if strings.EqualFold(path.Ext(location.Member), ".epub") {
		data, readErr := io.ReadAll(contextReader{ctx: ctx, reader: reader})
		if contextErr := ctx.Err(); contextErr != nil {
			return nil, contextErr
		}
		if readErr != nil {
			return nil, archiveError(readErr, location)
		}
		opened, err = epub.OpenReader(bytes.NewReader(data), int64(len(data)))
	} else {
		opened, err = fb2.OpenReader(contextReader{ctx: ctx, reader: reader})
	}
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, contextErr
	}
	if err != nil {
		return nil, archiveError(err, location)
	}
	if complete != nil {
		if err := complete(ctx); err != nil {
			if contextErr := ctx.Err(); contextErr != nil {
				return nil, contextErr
			}
			return nil, archiveError(err, location)
		}
	}
	return opened, nil
}

func memberNotFoundError(location book.Location) error {
	return fmt.Errorf("%w: %w: %q in %q", ErrArchiveMemberNotFound, os.ErrNotExist, location.Member, location.Path)
}

func memberAmbiguousError(location book.Location) error {
	return fmt.Errorf("%w: %q in %q", ErrArchiveMemberAmbiguous, location.Member, location.Path)
}

type archiveContextError struct {
	message string
	err     error
}

func (e *archiveContextError) Error() string { return e.message }
func (e *archiveContextError) Unwrap() error { return e.err }

func archiveError(err error, location book.Location) error {
	if err == nil {
		return nil
	}
	return &archiveContextError{
		message: fmt.Sprintf("%s: %s", archiveReason(err), archiveLocationContext(location)),
		err:     err,
	}
}

func archiveLocationContext(location book.Location) string {
	if location.Member == "" {
		return fmt.Sprintf("%q", location.Path)
	}
	return fmt.Sprintf("%q in %q", location.Member, location.Path)
}

func archiveReason(err error) string {
	leaf := archiveLeafError(err)
	if leaf == nil {
		return err.Error()
	}
	full := err.Error()
	leafText := leaf.Error()
	if full == leafText || strings.HasPrefix(full, leafText) {
		return full
	}
	if suffix := ": " + leafText; strings.HasSuffix(full, suffix) {
		if prefix := strings.TrimSuffix(full, suffix); prefix != "" {
			return leafText + ": " + prefix
		}
	}
	return leafText + ": " + full
}

func archiveLeafError(err error) error {
	for depth := 0; err != nil && depth < 100; depth++ {
		if multi, ok := err.(interface{ Unwrap() []error }); ok {
			var next error
			for _, child := range multi.Unwrap() {
				if child != nil {
					next = child
					break
				}
			}
			if next == nil || next == err {
				return err
			}
			err = next
			continue
		}
		next := errors.Unwrap(err)
		if next == nil || next == err {
			return err
		}
		err = next
	}
	return err
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.reader.Read(p)
	if ctxErr := r.ctx.Err(); ctxErr != nil {
		return n, ctxErr
	}
	return n, err
}

type format struct {
	label    string
	open     func(string) (*book.Book, error)
	metadata func(string) (book.Metadata, error)
}

func formatOf(path string) format {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".fb2", ".zip":
		return format{"FB2", fb2.Open, fb2.ReadMetadata}
	case ".epub":
		return format{"EPUB", epub.Open, epub.ReadMetadata}
	default:
		return format{}
	}
}

// Format returns the display label for a supported path, or an empty string.
func Format(path string) string { return formatOf(path).label }

func Open(path string) (*book.Book, error) {
	open := formatOf(path).open
	if open == nil {
		return nil, fmt.Errorf("expected an .fb2, .zip or .epub file")
	}
	return open(path)
}

func ReadMetadata(path string) (book.Metadata, error) {
	read := formatOf(path).metadata
	if read == nil {
		return book.Metadata{}, fmt.Errorf("expected an .fb2, .zip or .epub file")
	}
	return read(path)
}
