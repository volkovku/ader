package piper

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func unpackPython(ctx context.Context, archive, target string) error {
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer gz.Close()

	reader := tar.NewReader(gz)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		entry, err := reader.Next()
		if err == io.EOF {
			_, err = os.Stat(filepath.Join(target, "python", "bin", "python3.12"))
			return err
		}
		if err != nil {
			return err
		}
		// The interpreter uses its versioned executable and library paths.
		if entry.Typeflag != tar.TypeReg {
			continue
		}
		if err := unpackFile(reader, target, entry.Name, fs.FileMode(entry.Mode)); err != nil {
			return err
		}
	}
}

func unpackWheel(ctx context.Context, archive, target string) error {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer reader.Close()
	for _, entry := range reader.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.FileInfo().IsDir() {
			continue
		}
		if !entry.Mode().IsRegular() {
			return fmt.Errorf("unexpected wheel entry %q", entry.Name)
		}
		input, err := entry.Open()
		if err != nil {
			return err
		}
		err = unpackFile(input, target, entry.Name, entry.Mode())
		input.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func unpackFile(input io.Reader, target, name string, mode fs.FileMode) error {
	if name == "." || !fs.ValidPath(name) || strings.ContainsRune(name, '\\') {
		return fmt.Errorf("invalid archive path %q", name)
	}
	path := filepath.Join(target, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600|mode&0100)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, input)
	closeErr := out.Close()
	if err != nil {
		return err
	}
	return closeErr
}
