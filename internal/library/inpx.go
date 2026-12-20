package library

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"ader/internal/book"
	"ader/internal/bookfile"
)

const (
	inpxSchemaLimit          = 64 * 1024
	inpxLineLimit            = 1 << 20
	inpxWindowsNameUnitLimit = 32766
	inpxHashBufferSize       = 64 * 1024
)

var (
	inpxBOM              = []byte{0xEF, 0xBB, 0xBF}
	inpxDefaultSchema    = []byte("AUTHOR;GENRE;TITLE;SERIES;SERNO;FILE;SIZE;LIBID;DEL;EXT;DATE;LANG;LIBRATE;KEYWORDS")
	inpxZeroSeriesNumber = book.ParseSeriesNumber("0", false)
)

type inpxEntry struct {
	location       book.Location
	metadata       book.Metadata
	inferredVolume bool
	libraryRating  uint8
}

func (entry Entry) Filename() string {
	key := entry.ID.Key
	if _, member, found := strings.Cut(key, "\x00"); found {
		key = member
	}
	if slash := strings.LastIndexByte(key, '/'); slash >= 0 {
		return key[slash+1:]
	}
	return key
}

// LibraryRating returns the catalog rating and whether it is present.
func (entry Entry) LibraryRating() (score uint8, ok bool) {
	if entry.libraryRating == 0 {
		return 0, false
	}
	return entry.libraryRating - 1, true
}

type inpxSchema struct {
	columns                           int
	author, title, series, serno, del int
	file, ext, folder                 int
	librate                           int
	hasFolder                         bool
}

func parseINPXSchema(data []byte) (inpxSchema, error) {
	schema := inpxSchema{
		author: -1, title: -1, series: -1, serno: -1, del: -1,
		file: -1, ext: -1, folder: -1, librate: -1,
	}
	data = bytes.TrimPrefix(data, inpxBOM)
	if !utf8.Valid(data) {
		return schema, fmt.Errorf("schema is not valid UTF-8")
	}
	parts := strings.Split(string(data), ";")
	if len(parts) > 0 && strings.TrimSpace(parts[len(parts)-1]) == "" {
		parts = parts[:len(parts)-1]
	}
	if len(parts) == 0 {
		return schema, fmt.Errorf("schema has no columns")
	}
	positions := make(map[string]int, len(parts))
	for index, raw := range parts {
		name := strings.TrimSpace(raw)
		if name == "" {
			return schema, fmt.Errorf("schema has an empty column name")
		}
		key := asciiUpper(name)
		if _, duplicate := positions[key]; duplicate {
			return schema, fmt.Errorf("schema has duplicate column %q", name)
		}
		positions[key] = index
	}
	fileIndex, hasFile := positions["FILE"]
	if !hasFile {
		return schema, fmt.Errorf("schema is missing FILE")
	}
	extIndex, hasExt := positions["EXT"]
	if !hasExt {
		return schema, fmt.Errorf("schema is missing EXT")
	}
	lookup := func(name string) int {
		if index, found := positions[name]; found {
			return index
		}
		return -1
	}
	schema.columns = len(parts)
	schema.file, schema.ext = fileIndex, extIndex
	schema.author = lookup("AUTHOR")
	schema.title = lookup("TITLE")
	schema.series = lookup("SERIES")
	schema.serno = lookup("SERNO")
	schema.del = lookup("DEL")
	schema.folder = lookup("FOLDER")
	schema.hasFolder = schema.folder >= 0
	schema.librate = lookup("LIBRATE")
	return schema, nil
}

func asciiUpper(text string) string {
	changed := false
	buffer := []byte(text)
	for index, char := range buffer {
		if char >= 'a' && char <= 'z' {
			buffer[index] = char - 'a' + 'A'
			changed = true
		}
	}
	if !changed {
		return text
	}
	return string(buffer)
}

func readINPX(ctx context.Context, filename string) ([]inpxEntry, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	file, err := os.Open(filename)
	if contextErr := ctx.Err(); contextErr != nil {
		if file != nil {
			file.Close()
		}
		return nil, 0, contextErr
	}
	if err != nil {
		if file != nil {
			file.Close()
		}
		return nil, 0, err
	}
	defer file.Close()
	info, err := file.Stat()
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, 0, contextErr
	}
	if err != nil {
		return nil, 0, err
	}
	return readINPXReader(ctx, file, info.Size(), nil)
}

func openINPXCatalog(ctx context.Context, root, filename string) (*os.File, int64, error) {
	file, err := openINPXRelative(ctx, root, filename)
	if contextErr := ctx.Err(); contextErr != nil {
		if file != nil {
			file.Close()
		}
		return nil, 0, contextErr
	}
	if err != nil {
		if file != nil {
			file.Close()
		}
		return nil, 0, err
	}
	info, err := file.Stat()
	if contextErr := ctx.Err(); contextErr != nil {
		file.Close()
		return nil, 0, contextErr
	}
	if err != nil {
		file.Close()
		return nil, 0, fmt.Errorf("stat INPX content %q: %w", filename, err)
	}
	if !info.Mode().IsRegular() {
		file.Close()
		return nil, 0, fmt.Errorf("INPX content path %q is not a regular file", filename)
	}
	return file, info.Size(), nil
}

func inpxReadBudgets(ctx context.Context, root string, files []string) ([]float64, float64, error) {
	budgets := make([]float64, len(files))
	var total float64
	for index, filename := range files {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		size, err := func() (float64, error) {
			file, fileSize, err := openINPXCatalog(ctx, root, filename)
			if contextErr := ctx.Err(); contextErr != nil {
				if file != nil {
					file.Close()
				}
				return 0, contextErr
			}
			if err != nil {
				return 0, err
			}
			defer file.Close()
			archive, err := zip.NewReader(contextReaderAt{ctx: ctx, reader: file}, fileSize)
			if contextErr := ctx.Err(); contextErr != nil {
				return 0, contextErr
			}
			if err != nil {
				return 0, err
			}
			var size float64
			for _, member := range archive.File {
				if err := ctx.Err(); err != nil {
					return 0, err
				}
				if !member.FileInfo().Mode().IsRegular() || !isEligibleINPXTable(member.Name) {
					continue
				}
				size += float64(member.UncompressedSize64)
			}
			if err := ctx.Err(); err != nil {
				return 0, err
			}
			return size, nil
		}()
		if contextErr := ctx.Err(); contextErr != nil {
			return nil, 0, contextErr
		}
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return nil, 0, err
			}
			continue
		}
		budgets[index] = size
		total += size
	}
	return budgets, total, nil
}

type contextReaderAt struct {
	ctx    context.Context
	reader io.ReaderAt
}

func (r contextReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.reader.ReadAt(p, off)
	if ctxErr := r.ctx.Err(); ctxErr != nil {
		return n, ctxErr
	}
	return n, err
}

type inpxExtentReaderAt struct {
	reader  io.ReaderAt
	size    int64
	readErr error
}

func (r *inpxExtentReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, fmt.Errorf("read INPX content at negative offset %d", off)
	}
	if off >= r.size {
		return 0, io.EOF
	}
	bounded := false
	if remaining := r.size - off; int64(len(p)) > remaining {
		p = p[:int(remaining)]
		bounded = true
	}
	n, err := r.reader.ReadAt(p, off)
	if n > len(p) {
		n = len(p)
	}
	if n < len(p) {
		if err == nil {
			err = io.ErrUnexpectedEOF
		}
		if r.readErr == nil {
			r.readErr = err
		}
		return n, err
	}
	if err != nil && !errors.Is(err, io.EOF) {
		if r.readErr == nil {
			r.readErr = err
		}
		return n, err
	}
	if bounded {
		return n, io.EOF
	}
	return n, err
}

type inpxDigest [sha256.Size]byte

func hashINPXCatalog(ctx context.Context, file *os.File, size int64, buffer []byte) (inpxDigest, error) {
	if err := ctx.Err(); err != nil {
		return inpxDigest{}, err
	}
	if size < 0 {
		return inpxDigest{}, fmt.Errorf("invalid INPX size %d", size)
	}
	scratch := buffer
	if len(scratch) == 0 {
		scratch = make([]byte, inpxHashBufferSize)
	}
	hash := sha256.New()
	var offset int64
	remaining := size
	for remaining > 0 {
		if err := ctx.Err(); err != nil {
			return inpxDigest{}, err
		}
		chunk := scratch
		if int64(len(chunk)) > remaining {
			chunk = chunk[:int(remaining)]
		}
		n, err := file.ReadAt(chunk, offset)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return inpxDigest{}, ctxErr
		}
		if n > 0 {
			_, _ = hash.Write(chunk[:n])
			offset += int64(n)
			remaining -= int64(n)
		}
		if err != nil {
			if errors.Is(err, io.EOF) && remaining == 0 {
				break
			}
			return inpxDigest{}, err
		}
		if n == 0 {
			return inpxDigest{}, io.ErrUnexpectedEOF
		}
	}
	if err := ctx.Err(); err != nil {
		return inpxDigest{}, err
	}
	var digest inpxDigest
	hash.Sum(digest[:0])
	return digest, nil
}

func (directory *Directory) matchesINPX(ctx context.Context, files []string, hashes map[string]inpxDigest, buffer []byte) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if len(files) == 0 || len(hashes) == 0 || len(files) != len(hashes) {
		return false, nil
	}
	for _, filename := range files {
		if _, found := hashes[filename]; !found {
			return false, nil
		}
	}
	for _, filename := range files {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		file, size, err := openINPXCatalog(ctx, directory.root, filename)
		if contextErr := ctx.Err(); contextErr != nil {
			if file != nil {
				file.Close()
			}
			return false, contextErr
		}
		if err != nil {
			return false, nil
		}
		digest, hashErr := hashINPXCatalog(ctx, file, size, buffer)
		closeErr := file.Close()
		if contextErr := ctx.Err(); contextErr != nil {
			return false, contextErr
		}
		if hashErr != nil {
			if errors.Is(hashErr, context.Canceled) || errors.Is(hashErr, context.DeadlineExceeded) {
				return false, hashErr
			}
			return false, nil
		}
		if closeErr != nil {
			return false, nil
		}
		if digest != hashes[filename] {
			return false, nil
		}
	}
	return true, nil
}

func readINPXCatalog(ctx context.Context, root, filename string, readBytes func(int), buffer []byte) (entries []inpxEntry, skipped int, digest inpxDigest, hashed bool, err error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, inpxDigest{}, false, err
	}
	file, size, err := openINPXCatalog(ctx, root, filename)
	if err != nil {
		return nil, 0, inpxDigest{}, false, err
	}
	defer file.Close()
	digest, err = hashINPXCatalog(ctx, file, size, buffer)
	if err != nil {
		return nil, 0, inpxDigest{}, false, err
	}
	hashed = true
	reader := &inpxExtentReaderAt{reader: file, size: size}
	entries, skipped, err = readINPXReader(ctx, reader, size, readBytes)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, 0, digest, true, err
		}
		if reader.readErr != nil {
			return nil, 0, inpxDigest{}, false, err
		}
		return nil, 0, digest, true, err
	}
	if reader.readErr != nil {
		return nil, 0, inpxDigest{}, false, reader.readErr
	}
	return entries, skipped, digest, true, nil
}

func readINPXReader(ctx context.Context, reader io.ReaderAt, size int64, readBytes func(int)) ([]inpxEntry, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	archive, err := zip.NewReader(reader, size)
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, 0, contextErr
	}
	if err != nil {
		return nil, 0, err
	}

	var schemaFile *zip.File
	var tables []*zip.File
	seenTables := make(map[string]struct{})
	for _, file := range archive.File {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		if !file.FileInfo().Mode().IsRegular() {
			continue
		}
		if isRootINPXMember(file.Name) && strings.EqualFold(file.Name, "structure.info") {
			if schemaFile != nil {
				return nil, 0, fmt.Errorf("multiple structure.info entries")
			}
			schemaFile = file
			continue
		}
		if isEligibleINPXTable(file.Name) {
			if _, duplicate := seenTables[file.Name]; duplicate {
				return nil, 0, fmt.Errorf("duplicate table %q", file.Name)
			}
			seenTables[file.Name] = struct{}{}
			tables = append(tables, file)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if len(tables) == 0 {
		return nil, 0, fmt.Errorf("no eligible .inp tables")
	}
	slices.SortFunc(tables, func(left, right *zip.File) int {
		return strings.Compare(left.Name, right.Name)
	})

	schemaData := inpxDefaultSchema
	if schemaFile != nil {
		if schemaFile.UncompressedSize64 > inpxSchemaLimit {
			return nil, 0, fmt.Errorf("structure.info exceeds %d bytes", inpxSchemaLimit)
		}
		reader, err := schemaFile.Open()
		if contextErr := ctx.Err(); contextErr != nil {
			if reader != nil {
				reader.Close()
			}
			return nil, 0, contextErr
		}
		if err != nil {
			return nil, 0, fmt.Errorf("open structure.info: %w", err)
		}
		data, readErr := io.ReadAll(io.LimitReader(reader, inpxSchemaLimit+1))
		closeErr := reader.Close()
		if contextErr := ctx.Err(); contextErr != nil {
			return nil, 0, contextErr
		}
		if readErr != nil {
			return nil, 0, fmt.Errorf("read structure.info: %w", readErr)
		}
		if closeErr != nil {
			return nil, 0, fmt.Errorf("close structure.info: %w", closeErr)
		}
		if len(data) > inpxSchemaLimit {
			return nil, 0, fmt.Errorf("structure.info exceeds %d bytes", inpxSchemaLimit)
		}
		schemaData = data
	}
	schema, err := parseINPXSchema(schemaData)
	if err != nil {
		return nil, 0, err
	}

	var entries []inpxEntry
	skipped := 0
	for _, table := range tables {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		volumePath := ""
		if !schema.hasFolder {
			volumePath, err = inpxTableVolume(table.Name)
			if err != nil {
				return nil, 0, fmt.Errorf("table %q: %w", table.Name, err)
			}
		}
		tableEntries, tableSkipped, err := readINPXTable(ctx, table, schema, volumePath, readBytes)
		if contextErr := ctx.Err(); contextErr != nil {
			return nil, 0, contextErr
		}
		if err != nil {
			return nil, 0, err
		}
		entries = append(entries, tableEntries...)
		skipped += tableSkipped
	}
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	return entries, skipped, nil
}

func isRootINPXMember(name string) bool {
	return !strings.ContainsAny(name, "/\\")
}

func isEligibleINPXTable(name string) bool {
	if !strings.EqualFold(path.Ext(name), ".inp") {
		return false
	}
	return !strings.EqualFold(path.Base(name), "extra.inp")
}

func inpxTableVolume(name string) (string, error) {
	normalized := strings.ReplaceAll(name, "\\", "/")
	extension := path.Ext(normalized)
	replaced := strings.TrimSuffix(normalized, extension) + ".zip"
	return cleanINPXPath(replaced, false)
}

type inpxProgressReader struct {
	io.Reader
	readBytes func(int)
}

func (reader inpxProgressReader) Read(p []byte) (int, error) {
	n, err := reader.Reader.Read(p)
	if n > 0 && reader.readBytes != nil {
		reader.readBytes(n)
	}
	return n, err
}

func readINPXTable(ctx context.Context, table *zip.File, schema inpxSchema, volumePath string, readBytes func(int)) ([]inpxEntry, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	reader, err := table.Open()
	if contextErr := ctx.Err(); contextErr != nil {
		if reader != nil {
			reader.Close()
		}
		return nil, 0, contextErr
	}
	if err != nil {
		return nil, 0, fmt.Errorf("open table %q: %w", table.Name, err)
	}
	closed := false
	closeReader := func() error {
		if closed {
			return nil
		}
		closed = true
		return reader.Close()
	}
	defer closeReader()

	var source io.Reader = reader
	if readBytes != nil {
		source = inpxProgressReader{Reader: reader, readBytes: readBytes}
	}
	scanner := bufio.NewScanner(source)
	scanner.Buffer(make([]byte, 64*1024), inpxLineLimit+1)
	var entries []inpxEntry
	skipped := 0
	firstLine := true
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		line := scanner.Bytes()
		if firstLine {
			line = bytes.TrimPrefix(line, inpxBOM)
			firstLine = false
		}
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		entry, include, malformed := parseINPXRow(line, schema, volumePath)
		if contextErr := ctx.Err(); contextErr != nil {
			return nil, 0, contextErr
		}
		if malformed {
			skipped++
			continue
		}
		if include {
			entries = append(entries, entry)
		}
	}
	scanErr := scanner.Err()
	closeErr := closeReader()
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, 0, contextErr
	}
	if scanErr != nil {
		return nil, 0, fmt.Errorf("read table %q: %w", table.Name, scanErr)
	}
	if closeErr != nil {
		return nil, 0, fmt.Errorf("close table %q: %w", table.Name, closeErr)
	}
	return entries, skipped, nil
}

func parseINPXRow(line []byte, schema inpxSchema, volumePath string) (inpxEntry, bool, bool) {
	if !utf8.Valid(line) || bytes.IndexByte(line, 0) >= 0 {
		return inpxEntry{}, false, true
	}
	fields := strings.Split(string(line), "\x04")
	if len(fields) > schema.columns+1 {
		return inpxEntry{}, false, true
	}
	if len(fields) == schema.columns+1 && fields[schema.columns] != "" {
		return inpxEntry{}, false, true
	}
	if len(fields) <= schema.file || len(fields) <= schema.ext {
		return inpxEntry{}, false, true
	}

	if del := inpxField(fields, schema.del); del != "" {
		for index := 0; index < len(del); index++ {
			if del[index] < '0' || del[index] > '9' {
				return inpxEntry{}, false, true
			}
		}
		if strings.TrimLeft(del, "0") != "" {
			return inpxEntry{}, false, false
		}
	}

	fileRaw := inpxField(fields, schema.file)
	extRaw := inpxField(fields, schema.ext)
	if fileRaw == "" || extRaw == "" {
		return inpxEntry{}, false, true
	}
	extension := extRaw
	if strings.HasPrefix(extension, ".") {
		extension = extension[1:]
	}
	if !strings.EqualFold(extension, "fb2") && !strings.EqualFold(extension, "epub") {
		return inpxEntry{}, false, false
	}
	fileClean, err := cleanINPXPath(fileRaw, false)
	if err != nil {
		return inpxEntry{}, false, true
	}
	name := fileClean
	suffix := "." + extension
	if len(name) < len(suffix) || !strings.EqualFold(name[len(name)-len(suffix):], suffix) {
		name += suffix
	}
	if err := validatePortablePath(name); err != nil {
		return inpxEntry{}, false, true
	}

	location := book.Location{}
	if !schema.hasFolder {
		location = book.Location{Path: volumePath, Member: name}
	} else if folderRaw := inpxField(fields, schema.folder); folderRaw == "" {
		location = book.Location{Path: name}
	} else {
		normalizedFolder := strings.ReplaceAll(folderRaw, "\\", "/")
		lowerFolder := strings.ToLower(normalizedFolder)
		directoryForm := strings.HasSuffix(normalizedFolder, "/") ||
			(!strings.HasSuffix(lowerFolder, ".zip") && !strings.HasSuffix(lowerFolder, ".7z"))
		folderClean, err := cleanINPXPath(folderRaw, true)
		if err != nil {
			return inpxEntry{}, false, true
		}
		if directoryForm {
			if folderClean == "" || folderClean == "." {
				location = book.Location{Path: name}
			} else {
				location = book.Location{Path: folderClean + "/" + name}
			}
		} else {
			if folderClean == "" || folderClean == "." {
				return inpxEntry{}, false, true
			}
			location = book.Location{Path: folderClean, Member: name}
		}
	}

	metadata := book.Metadata{
		Title:   inpxField(fields, schema.title),
		Series:  inpxField(fields, schema.series),
		Authors: parseINPXAuthors(inpxField(fields, schema.author)),
	}
	if serno := inpxField(fields, schema.serno); serno != "" && serno != "0" {
		if number := book.ParseSeriesNumber(serno, false); number != nil &&
			number.Compare(inpxZeroSeriesNumber) != 0 {
			metadata.SeriesNumber = number
		}
	}
	var rating uint8
	if value := inpxField(fields, schema.librate); len(value) == 1 && value[0] >= '0' && value[0] <= '5' {
		rating = value[0] - '0' + 1
	}
	return inpxEntry{
		location:       location,
		metadata:       metadata,
		inferredVolume: !schema.hasFolder,
		libraryRating:  rating,
	}, true, false
}

func inpxField(fields []string, index int) string {
	if index < 0 || index >= len(fields) {
		return ""
	}
	return strings.TrimSpace(fields[index])
}

func parseINPXAuthors(value string) []string {
	if value == "" {
		return nil
	}
	var authors []string
	for _, rawAuthor := range strings.Split(value, ":") {
		parts := strings.SplitN(rawAuthor, ",", 3)
		var components []string
		for _, part := range parts {
			if part = strings.TrimSpace(part); part != "" {
				components = append(components, part)
			}
		}
		if len(components) != 0 {
			authors = append(authors, strings.Join(components, " "))
		}
	}
	return authors
}

func cleanINPXPath(raw string, directory bool) (string, error) {
	normalized := strings.ReplaceAll(raw, "\\", "/")
	if normalized == "" {
		return "", nil
	}
	if strings.HasPrefix(normalized, "/") || strings.Contains(normalized, ":") {
		return "", fmt.Errorf("path %q is not relative", raw)
	}
	if !utf8.ValidString(normalized) {
		return "", fmt.Errorf("path %q is not valid UTF-8", raw)
	}
	for _, char := range normalized {
		if unicode.IsControl(char) {
			return "", fmt.Errorf("path %q contains a control character", raw)
		}
	}
	for _, component := range strings.Split(normalized, "/") {
		if component == ".." {
			return "", fmt.Errorf("path %q contains a parent component", raw)
		}
	}
	if !directory && strings.HasSuffix(normalized, "/") {
		return "", fmt.Errorf("file path %q ends with a slash", raw)
	}
	cleaned := path.Clean(normalized)
	if !directory && cleaned == "." {
		return "", fmt.Errorf("file path %q is empty after cleaning", raw)
	}
	if cleaned != "" && cleaned != "." {
		if !filepath.IsLocal(filepath.FromSlash(cleaned)) {
			return "", fmt.Errorf("path %q is not local", raw)
		}
		if err := validatePortablePath(cleaned); err != nil {
			return "", fmt.Errorf("path %q: %w", raw, err)
		}
	}
	return cleaned, nil
}

func validatePortablePath(cleaned string) error {
	if cleaned == "" || cleaned == "." {
		return nil
	}
	for _, component := range strings.Split(cleaned, "/") {
		if err := validatePortableComponent(component); err != nil {
			return err
		}
	}
	return nil
}

func validatePortableComponent(component string) error {
	if component == "" || component == "." || component == ".." {
		return fmt.Errorf("path component %q is invalid", component)
	}
	for _, char := range component {
		if unicode.IsControl(char) {
			return fmt.Errorf("path component %q contains a control character", component)
		}
		if char == '/' || char == '\\' {
			return fmt.Errorf("path component %q contains a path separator", component)
		}
	}
	if runtime.GOOS != "windows" {
		return nil
	}
	if !inpxWindowsNameFits(component) {
		return fmt.Errorf("path component is too long on Windows")
	}
	for _, char := range component {
		switch char {
		case '<', '>', ':', '"', '|', '?', '*':
			return fmt.Errorf("path component %q contains a character invalid on Windows", component)
		}
	}
	if strings.HasSuffix(component, ".") || strings.HasSuffix(component, " ") {
		return fmt.Errorf("path component %q has a suffix invalid on Windows", component)
	}
	if isWindowsReservedName(component) {
		return fmt.Errorf("path component %q is a reserved name on Windows", component)
	}
	return nil
}

func inpxWindowsNameFits(name string) bool {
	units := 0
	for _, char := range name {
		if char > 0xffff {
			units += 2
		} else {
			units++
		}
		if units > inpxWindowsNameUnitLimit {
			return false
		}
	}
	return true
}

func isWindowsReservedName(name string) bool {
	base := name
	if index := strings.IndexAny(base, ".:"); index >= 0 {
		base = base[:index]
	}
	base = strings.TrimRight(base, " ")
	switch asciiUpper(base) {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	if len(base) >= 4 {
		prefix := asciiUpper(base[:3])
		if prefix == "COM" || prefix == "LPT" {
			rest := base[3:]
			if len(rest) == 1 && rest[0] >= '1' && rest[0] <= '9' {
				return true
			}
			switch rest {
			case "\u00b9", "\u00b2", "\u00b3":
				return true
			}
		}
	}
	return false
}

func inpxOpenError(path string, err error) error {
	if err == nil {
		return nil
	}
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		err = pathErr.Err
	}
	return &os.PathError{Op: "open", Path: path, Err: err}
}

type inpxLocatedError struct {
	message string
	err     error
}

func (e *inpxLocatedError) Error() string { return e.message }
func (e *inpxLocatedError) Unwrap() error { return e.err }

func inpxErrorReason(err error) string {
	var pathErr *os.PathError
	if errors.As(err, &pathErr) && pathErr.Err != nil {
		return pathErr.Err.Error()
	}
	return err.Error()
}

func inpxLocationContext(member, path string) string {
	if member == "" {
		return fmt.Sprintf("%q", path)
	}
	return fmt.Sprintf("%q in %q", member, path)
}

func inpxVolumeError(root, relativePath, member string, err error) error {
	absolute := filepath.Join(root, filepath.FromSlash(relativePath))
	return &inpxLocatedError{
		message: fmt.Sprintf("%s: %s", inpxErrorReason(err), inpxLocationContext(member, absolute)),
		err:     err,
	}
}

func inpxMissingVolumesError(root, firstPath, secondPath, member string, err error) error {
	first := filepath.Join(root, filepath.FromSlash(firstPath))
	second := filepath.Join(root, filepath.FromSlash(secondPath))
	return &inpxLocatedError{
		message: fmt.Sprintf("%s: %s (also tried %q)", inpxErrorReason(err), inpxLocationContext(member, first), second),
		err:     err,
	}
}

func (directory *Directory) scanINPX(ctx context.Context, files []string, index *directoryIndex, report func(IndexProgress), buffer []byte) error {
	var failures []error
	readable := 0
	hashes := make(map[string]inpxDigest, len(files))
	complete := true
	var budgets []float64
	var total float64
	if report != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
		report(IndexProgress{Stage: IndexReadingINPX, Percent: 0})
		if err := ctx.Err(); err != nil {
			return err
		}
		var err error
		budgets, total, err = inpxReadBudgets(ctx, directory.root, files)
		if contextErr := ctx.Err(); contextErr != nil {
			return contextErr
		}
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return err
			}
			budgets = make([]float64, len(files))
			total = 0
		}
	}
	lastPercent := 0
	completed := 0.0
	reportPercent := func(percent int) {
		if report == nil || percent <= lastPercent || ctx.Err() != nil {
			return
		}
		lastPercent = percent
		report(IndexProgress{Stage: IndexReadingINPX, Percent: uint8(percent)})
	}
	for archiveIndex, filename := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		var readBytes func(int)
		base := completed
		budget := 0.0
		if report != nil && total > 0 {
			budget = budgets[archiveIndex]
			archiveBytes := 0.0
			readBytes = func(n int) {
				if n <= 0 {
					return
				}
				archiveBytes += float64(n)
				used := min(archiveBytes, budget)
				reportPercent(min(99, int(100*(base+used)/total)))
			}
		}
		entries, skipped, digest, hashed, err := readINPXCatalog(ctx, directory.root, filename, readBytes, buffer)
		if contextErr := ctx.Err(); contextErr != nil {
			return contextErr
		}
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return err
			}
			index.status.SkippedINPXFiles++
			failures = append(failures, fmt.Errorf("%s: %w", filename, err))
			if hashed {
				hashes[filename] = digest
			} else {
				complete = false
			}
		} else {
			if hashed {
				hashes[filename] = digest
			} else {
				complete = false
			}
			readable++
			index.status.SkippedINPXRows += skipped
			for _, entry := range entries {
				if err := ctx.Err(); err != nil {
					return err
				}
				key := entry.location.Path
				if entry.location.Member != "" {
					key += "\x00" + entry.location.Member
				}
				if _, duplicate := index.keys[key]; duplicate {
					continue
				}
				index.keys[key] = entry.inferredVolume
				index.entries = append(index.entries, Entry{
					ID:            EntryID{Source: directory.id, Key: key},
					Metadata:      entry.metadata,
					libraryRating: entry.libraryRating,
				})
			}
		}
		if report != nil && total > 0 {
			completed = base + budget
			reportPercent(min(99, int(100*completed/total)))
		}
	}
	if readable == 0 {
		return fmt.Errorf("%w: %w", ErrInvalidINPX, errors.Join(failures...))
	}
	index.status.INPX = true
	if complete && len(hashes) == len(files) {
		index.inpxHashes = hashes
	} else {
		index.inpxHashes = nil
	}
	if report != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
		report(IndexProgress{Stage: IndexReadingINPX, Percent: 100})
		if err := ctx.Err(); err != nil {
			return err
		}
		report(IndexProgress{Stage: IndexBuilding, Percent: 0})
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	return nil
}

func (directory *Directory) openINPX(ctx context.Context, location book.Location, inferredVolume bool) (*book.Book, book.Location, error) {
	if err := ctx.Err(); err != nil {
		return nil, book.Location{}, err
	}
	relativePath := location.Path
	file, err := openINPXRelative(ctx, directory.root, relativePath)
	if contextErr := ctx.Err(); contextErr != nil {
		if file != nil {
			file.Close()
		}
		return nil, book.Location{}, contextErr
	}
	if err != nil {
		if !inferredVolume || !strings.HasSuffix(relativePath, ".zip") || !errors.Is(err, os.ErrNotExist) {
			return nil, book.Location{}, inpxVolumeError(directory.root, relativePath, location.Member, err)
		}
		fallbackPath := strings.TrimSuffix(relativePath, ".zip") + ".7z"
		fallbackFile, fallbackErr := openINPXRelative(ctx, directory.root, fallbackPath)
		if contextErr := ctx.Err(); contextErr != nil {
			if fallbackFile != nil {
				fallbackFile.Close()
			}
			return nil, book.Location{}, contextErr
		}
		if fallbackErr != nil {
			if errors.Is(fallbackErr, os.ErrNotExist) {
				return nil, book.Location{}, inpxMissingVolumesError(directory.root, relativePath, fallbackPath, location.Member, errors.Join(err, fallbackErr))
			}
			return nil, book.Location{}, inpxVolumeError(directory.root, fallbackPath, location.Member, fallbackErr)
		}
		file = fallbackFile
		relativePath = fallbackPath
	}
	defer file.Close()
	info, err := file.Stat()
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, book.Location{}, contextErr
	}
	if err != nil {
		return nil, book.Location{}, inpxVolumeError(directory.root, relativePath, location.Member, err)
	}
	absolute := filepath.Join(directory.root, filepath.FromSlash(relativePath))
	if !info.Mode().IsRegular() {
		return nil, book.Location{}, fmt.Errorf("not a regular file: %s", inpxLocationContext(location.Member, absolute))
	}
	location = book.Location{Path: absolute, Member: location.Member}
	opened, err := bookfile.OpenLocationFile(ctx, file, location)
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, book.Location{}, contextErr
	}
	if err != nil {
		return nil, book.Location{}, err
	}
	return opened, location, nil
}
