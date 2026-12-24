package bookfile

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"hash/crc32"
	"io"

	"ader/internal/book"

	"github.com/bodgit/sevenzip"
	"github.com/stangelandcl/ppmd"
)

var (
	errInvalidSevenZip     = errors.New("sevenzip: not a valid 7-zip file")
	errSevenZipChecksum    = errors.New("sevenzip: checksum error")
	errPPMdNeedOneReader   = errors.New("ppmd: need exactly one reader")
	errPPMdAlreadyClosed   = errors.New("ppmd: already closed")
	sevenZipSignatureBytes = [6]byte{'7', 'z', 0xbc, 0xaf, 0x27, 0x1c}
)

const (
	ppmdUnitSize     = 12
	ppmdIndexCount   = 38
	ppmdMemBlockSize = 12
)

func init() {
	sevenzip.RegisterDecompressor([]byte{0x03, 0x04, 0x01}, sevenzip.Decompressor(newPPMdReader))
}

func newPPMdReader(properties []byte, uncompressedSize uint64, readers []io.ReadCloser) (io.ReadCloser, error) {
	if len(readers) != 1 {
		return nil, errPPMdNeedOneReader
	}

	if len(properties) != 5 {
		return nil, fmt.Errorf("ppmd: invalid properties length %d", len(properties))
	}

	order := int(properties[0])
	memorySize := binary.LittleEndian.Uint32(properties[1:])

	if order < 2 || order > 64 {
		return nil, fmt.Errorf("ppmd: order out of range: %d", order)
	}

	if memorySize < 1<<11 || memorySize > 0xFFFFFFFF-12*3 {
		return nil, fmt.Errorf("ppmd: memory size out of range: %d", memorySize)
	}

	// Match the pinned ppmd allocator's rounded unit heap plus its bookkeeping
	// overhead before constructing a decoder.
	allocSize := uint64(memorySize)/ppmdUnitSize*ppmdUnitSize + ppmdUnitSize + 1 + 4*ppmdIndexCount + ppmdMemBlockSize
	maxUint32 := uint64(^uint32(0))
	maxInt := uint64(^uint(0) >> 1)
	if allocSize > maxUint32 || allocSize > maxInt || uint64(memorySize) > maxInt {
		return nil, fmt.Errorf("ppmd: memory size out of range: %d", memorySize)
	}

	if uncompressedSize > maxInt {
		return nil, fmt.Errorf("ppmd: uncompressed size out of range: %d", uncompressedSize)
	}

	decoder, err := ppmd.NewH7zReader(readers[0], order, int(memorySize), int(uncompressedSize))
	if err != nil {
		return nil, fmt.Errorf("ppmd: error creating reader: %w", err)
	}

	return &ppmdReadCloser{c: readers[0], r: decoder}, nil
}

type ppmdReadCloser struct {
	c   io.Closer
	r   ppmd.Reader
	err error
}

func (rc *ppmdReadCloser) Read(p []byte) (n int, err error) {
	if rc.c == nil {
		return 0, errPPMdAlreadyClosed
	}

	if rc.err != nil {
		return 0, rc.err
	}

	defer func() {
		if recovered := recover(); recovered != nil {
			n = 0
			err = fmt.Errorf("ppmd: corrupt data: %v", recovered)
			rc.err = err
		}
	}()

	n, err = rc.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = fmt.Errorf("ppmd: error reading: %w", err)
	}

	return n, err
}

func (rc *ppmdReadCloser) Close() error {
	if rc.c == nil {
		return errPPMdAlreadyClosed
	}

	rc.r = ppmd.Reader{}
	err := rc.c.Close()
	rc.c = nil

	if err != nil {
		return fmt.Errorf("ppmd: error closing: %w", err)
	}

	return nil
}

type verifiedArchiveMemberReader struct {
	reader      io.ReadCloser
	expected    uint64
	read        uint64
	crc         hash.Hash32
	expectedCRC uint32
	crcDefined  bool
}

func newVerifiedArchiveMemberReader(reader io.ReadCloser, header sevenzip.FileHeader) *verifiedArchiveMemberReader {
	return &verifiedArchiveMemberReader{
		reader:      reader,
		expected:    header.UncompressedSize,
		crc:         crc32.NewIEEE(),
		expectedCRC: header.CRC32,
		crcDefined:  header.CRC32Defined,
	}
}

func (r *verifiedArchiveMemberReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}

	remaining := r.expected - r.read
	if remaining == 0 {
		return 0, io.EOF
	}

	if uint64(len(p)) > remaining {
		p = p[:int(remaining)]
	}

	n, err := r.reader.Read(p)
	if n > 0 {
		_, _ = r.crc.Write(p[:n])
		r.read += uint64(n)
	}

	return n, err
}

func (r *verifiedArchiveMemberReader) Close() error {
	return r.reader.Close()
}

func (r *verifiedArchiveMemberReader) finish(ctx context.Context) error {
	var buffer [32 * 1024]byte

	for r.read < r.expected {
		if err := ctx.Err(); err != nil {
			return err
		}

		n, err := r.Read(buffer[:])
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}

		if errors.Is(err, io.EOF) && r.read < r.expected {
			return fmt.Errorf("sevenzip: unexpected end of member data: read %d of %d bytes", r.read, r.expected)
		}

		if n == 0 && err == nil {
			return io.ErrNoProgress
		}
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	if r.crcDefined && r.crc.Sum32() != r.expectedCRC {
		return fmt.Errorf("%w: got %08x, want %08x", errSevenZipChecksum, r.crc.Sum32(), r.expectedCRC)
	}

	return nil
}

func open7zMember(ctx context.Context, in io.ReaderAt, size int64, location book.Location) (*book.Book, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	readerAt := contextReaderAt{ctx: ctx, reader: in}

	var magic [len(sevenZipSignatureBytes)]byte

	n, err := readerAt.ReadAt(magic[:], 0)
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, contextErr
	}

	if err != nil && !errors.Is(err, io.EOF) {
		return nil, archiveError(err, location)
	}

	if n != len(magic) || magic != sevenZipSignatureBytes {
		return nil, archiveError(errInvalidSevenZip, location)
	}

	archive, err := sevenzip.NewReaderUncached(readerAt, size)
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, contextErr
	}

	if err != nil {
		return nil, archiveError(err, location)
	}

	var member *sevenzip.File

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
	if err := checkMemberSize(location, member.UncompressedSize); err != nil {
		return nil, err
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

	verified := newVerifiedArchiveMemberReader(reader, member.FileHeader)

	return decodeArchiveMemberWith(ctx, verified, location, verified.finish)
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
