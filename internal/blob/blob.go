// Package blob stores opaque files (uploaded statements) by content hash,
// encrypted at rest. Store is the interface the app uses; FS keeps them on
// local disk under the data directory.
//
// A blob is addressed by the SHA-256 of its plaintext (so identical uploads
// dedupe) and stored as AES-256-GCM chunks (STREAM construction): a header
// with a random salt, then 64 KiB chunks, each authenticated with its index
// and a last-chunk flag, so truncation, reordering and bit flips are detected.
// The file key is derived with HKDF from the master secret key and the salt.
package blob

import (
	"bufio"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"regexp"
)

// ErrNotFound means no blob has that hash.
var ErrNotFound = errors.New("blob not found")

// ErrInvalidRef means the reference is not a SHA-256 hex digest.
var ErrInvalidRef = errors.New("invalid blob reference")

// ErrCorrupt means a stored blob failed authentication or no longer matches
// its reference: it was damaged, or encrypted under another secret key.
var ErrCorrupt = errors.New("blob corrupt or wrong key")

// Ref names a blob: the lower-case hex SHA-256 of its content.
type Ref string

var refPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Valid reports whether r is a well-formed reference.
func (r Ref) Valid() bool { return refPattern.MatchString(string(r)) }

// Store keeps blobs by content hash. Putting the same content twice is a
// no-op that returns the same Ref.
type Store interface {
	Put(ctx context.Context, r io.Reader) (ref Ref, size int64, err error)
	Open(ctx context.Context, ref Ref) (io.ReadCloser, error)
	Delete(ctx context.Context, ref Ref) error
}

const (
	magic     = "LLB1"
	saltSize  = 16
	chunkSize = 64 << 10
	tagSize   = 16
	nonceSize = 12
	headerLen = len(magic) + saltSize
)

// FS is an encrypting Store on the local filesystem. Files live at
// <root>/<ab>/<cd>/<hash>, written to a temp file and renamed into place,
// so readers never see a partial blob.
type FS struct {
	root   string
	master []byte
}

var _ Store = (*FS)(nil)

// NewFS returns a store rooted at dir (created with mode 0700 if needed),
// encrypting under keys derived from master.
func NewFS(dir string, master []byte) (*FS, error) {
	if len(master) == 0 {
		return nil, errors.New("blob store: empty master key")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("blob store: %w", err)
	}
	return &FS{root: dir, master: master}, nil
}

func (s *FS) aead(salt []byte) (cipher.AEAD, error) {
	key, err := hkdf.Key(sha256.New, s.master, salt, "ledgerlens/blob", 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// chunkNonce is the 64-bit chunk index followed by 3 zero bytes and the
// last-chunk flag.
func chunkNonce(index uint64, last bool) []byte {
	n := make([]byte, nonceSize)
	binary.BigEndian.PutUint64(n, index)
	if last {
		n[nonceSize-1] = 1
	}
	return n
}

// Put encrypts r into the store.
func (s *FS) Put(ctx context.Context, r io.Reader) (Ref, int64, error) {
	tmp, err := os.CreateTemp(s.root, ".upload-*")
	if err != nil {
		return "", 0, fmt.Errorf("blob put: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // no-op after the rename

	h := sha256.New()
	n, err := s.encrypt(tmp, io.TeeReader(ctxReader{ctx, r}, h))
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", 0, fmt.Errorf("blob put: %w", err)
	}
	ref := Ref(hex.EncodeToString(h.Sum(nil)))
	path := s.path(ref)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", 0, fmt.Errorf("blob put: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return "", 0, fmt.Errorf("blob put: %w", err)
	}
	return ref, n, nil
}

// encrypt writes the header and sealed chunks of src to w and returns the
// plaintext length.
func (s *FS) encrypt(w io.Writer, src io.Reader) (int64, error) {
	salt := make([]byte, saltSize)
	_, _ = rand.Read(salt) // never fails (Go 1.24+)
	aead, err := s.aead(salt)
	if err != nil {
		return 0, err
	}
	if _, err := w.Write(append([]byte(magic), salt...)); err != nil {
		return 0, err
	}
	// Hold one chunk back: only when more data follows is it known not to be the last.
	cur, next := make([]byte, chunkSize), make([]byte, chunkSize)
	curN, err := io.ReadFull(src, cur)
	var total int64
	for index := uint64(0); ; index++ {
		last := errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
		var nextN int
		if !last {
			if err != nil {
				return 0, err
			}
			nextN, err = io.ReadFull(src, next)
			if nextN == 0 && errors.Is(err, io.EOF) {
				last = true
			} else if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
				return 0, err
			}
		}
		total += int64(curN)
		if _, werr := w.Write(aead.Seal(nil, chunkNonce(index, last), cur[:curN], nil)); werr != nil {
			return 0, werr
		}
		if last {
			return total, nil
		}
		cur, next = next, cur
		curN = nextN
	}
}

// Open returns the blob's decrypted content; the caller closes it. Reading
// to the end verifies the content still hashes to ref, so a read that
// completes without error is intact.
func (s *FS) Open(_ context.Context, ref Ref) (io.ReadCloser, error) {
	if !ref.Valid() {
		return nil, ErrInvalidRef
	}
	f, err := os.Open(s.path(ref))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("blob open: %w", err)
	}
	header := make([]byte, headerLen)
	if _, err := io.ReadFull(f, header); err != nil || string(header[:len(magic)]) != magic {
		_ = f.Close()
		return nil, fmt.Errorf("%w: bad header", ErrCorrupt)
	}
	aead, err := s.aead(header[len(magic):])
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return &decryptReader{f: f, br: bufio.NewReaderSize(f, chunkSize+tagSize+1), aead: aead, want: string(ref), hash: sha256.New()}, nil
}

type decryptReader struct {
	f     *os.File
	br    *bufio.Reader
	aead  cipher.AEAD
	index uint64
	buf   []byte // decrypted, not yet returned
	done  bool
	err   error
	want  string
	hash  hash.Hash
}

func (d *decryptReader) Read(p []byte) (int, error) {
	for len(d.buf) == 0 {
		if d.err != nil {
			return 0, d.err
		}
		if d.done {
			d.err = io.EOF
			if hex.EncodeToString(d.hash.Sum(nil)) != d.want {
				d.err = ErrCorrupt
			}
			continue
		}
		d.err = d.nextChunk()
	}
	n := copy(p, d.buf)
	d.buf = d.buf[n:]
	return n, nil
}

func (d *decryptReader) nextChunk() error {
	ct := make([]byte, chunkSize+tagSize)
	n, err := io.ReadFull(d.br, ct)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return fmt.Errorf("blob read: %w", err)
	}
	// A full chunk is final only if nothing follows it.
	last := n < len(ct)
	if !last {
		if _, perr := d.br.Peek(1); errors.Is(perr, io.EOF) {
			last = true
		}
	}
	pt, oerr := d.aead.Open(nil, chunkNonce(d.index, last), ct[:n], nil)
	if oerr != nil {
		return ErrCorrupt
	}
	d.index++
	d.done = last
	d.hash.Write(pt)
	d.buf = pt
	return nil
}

func (d *decryptReader) Close() error { return d.f.Close() }

// Delete removes the blob. Deleting a missing blob is not an error.
func (s *FS) Delete(_ context.Context, ref Ref) error {
	if !ref.Valid() {
		return ErrInvalidRef
	}
	if err := os.Remove(s.path(ref)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("blob delete: %w", err)
	}
	return nil
}

func (s *FS) path(ref Ref) string {
	r := string(ref)
	return filepath.Join(s.root, r[0:2], r[2:4], r)
}

// ctxReader stops a long copy when ctx is cancelled.
type ctxReader struct {
	ctx context.Context //nolint:containedctx // scoped to one Put call
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// Ping stores, reads back and deletes a random probe, proving the data
// directory is writable and encryption round-trips. Used by /api/health.
func (s *FS) Ping(ctx context.Context) error {
	probe := make([]byte, 32)
	_, _ = rand.Read(probe)
	ref, _, err := s.Put(ctx, bytes.NewReader(probe))
	if err != nil {
		return err
	}
	defer func() { _ = s.Delete(context.WithoutCancel(ctx), ref) }()
	rc, err := s.Open(ctx, ref)
	if err != nil {
		return err
	}
	defer func() { _ = rc.Close() }()
	got, err := io.ReadAll(rc)
	if err != nil {
		return err
	}
	if !bytes.Equal(got, probe) {
		return ErrCorrupt
	}
	return nil
}
