// Package zstd implements the Zstandard decompressor.
package zstd

import (
	"errors"
	"fmt"
	"io"

	"github.com/klauspost/compress/zstd"
)

type readCloser struct {
	c io.Closer
	r *zstd.Decoder
}

var (
	errAlreadyClosed = errors.New("zstd: already closed")
	errNeedOneReader = errors.New("zstd: need exactly one reader")
)

func (rc *readCloser) Close() error {
	if rc.c == nil || rc.r == nil {
		return errAlreadyClosed
	}

	rc.r.Close()
	inputErr := rc.c.Close()
	rc.c, rc.r = nil, nil

	if inputErr != nil {
		return fmt.Errorf("zstd: error closing: %w", inputErr)
	}

	return nil
}

func (rc *readCloser) Read(p []byte) (int, error) {
	if rc.r == nil {
		return 0, errAlreadyClosed
	}

	n, err := rc.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = fmt.Errorf("zstd: error reading: %w", err)
	}

	return n, err
}

// NewReader returns a new Zstandard io.ReadCloser.
func NewReader(_ []byte, _ uint64, readers []io.ReadCloser) (io.ReadCloser, error) {
	if len(readers) != 1 {
		return nil, errNeedOneReader
	}

	r, err := zstd.NewReader(readers[0], zstd.WithDecoderConcurrency(1))
	if err != nil {
		if r != nil {
			r.Close()
		}

		return nil, fmt.Errorf("zstd: error creating reader: %w", err)
	}

	return &readCloser{
		c: readers[0],
		r: r,
	}, nil
}
