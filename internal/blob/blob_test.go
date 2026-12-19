package blob

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var testKey = []byte("0123456789abcdef0123456789abcdef")

func newFS(t *testing.T) *FS {
	t.Helper()
	s, err := NewFS(filepath.Join(t.TempDir(), "blobs"), testKey)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func read(t *testing.T, s *FS, ref Ref) ([]byte, error) {
	t.Helper()
	rc, err := s.Open(t.Context(), ref)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	return io.ReadAll(rc)
}

func TestFS(t *testing.T) {
	ctx := t.Context()
	s := newFS(t)
	ref, n, err := s.Put(ctx, strings.NewReader("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if ref != "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824" || n != 5 {
		t.Fatalf("Put = %s, %d", ref, n)
	}
	if again, _, err := s.Put(ctx, strings.NewReader("hello")); err != nil || again != ref {
		t.Fatalf("second Put = %s, %v", again, err)
	}
	if b, err := read(t, s, ref); err != nil || string(b) != "hello" {
		t.Fatalf("content = %q, %v", b, err)
	}
	if err := s.Delete(ctx, ref); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, ref); err != nil {
		t.Fatalf("second Delete: %v", err)
	}
	if _, err := s.Open(ctx, ref); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Open after delete: %v", err)
	}
	entries, _ := os.ReadDir(s.root)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".upload-") {
			t.Fatalf("temp file left behind: %s", e.Name())
		}
	}
}

func TestEncryptedAtRestRoundTripsAcrossChunkBoundaries(t *testing.T) {
	s := newFS(t)
	for _, size := range []int{0, 1, chunkSize - 1, chunkSize, chunkSize + 1, 3*chunkSize + 17, 4 * chunkSize} {
		plain := make([]byte, size)
		_, _ = rand.Read(plain)
		ref, n, err := s.Put(t.Context(), bytes.NewReader(plain))
		if err != nil || n != int64(size) {
			t.Fatalf("size %d: Put = %d, %v", size, n, err)
		}
		got, err := read(t, s, ref)
		if err != nil || !bytes.Equal(got, plain) {
			t.Fatalf("size %d: round trip failed: %v", size, err)
		}
		onDisk, _ := os.ReadFile(s.path(ref))
		if size >= 64 && bytes.Contains(onDisk, plain[:64]) {
			t.Fatalf("size %d: plaintext found on disk", size)
		}
	}
}

func TestDetectsTamperingTruncationAndWrongKey(t *testing.T) {
	s := newFS(t)
	plain := bytes.Repeat([]byte("statement line\n"), 20000) // several chunks
	ref, _, err := s.Put(t.Context(), bytes.NewReader(plain))
	if err != nil {
		t.Fatal(err)
	}
	path := s.path(ref)
	orig, _ := os.ReadFile(path)

	flipped := bytes.Clone(orig)
	flipped[len(flipped)/2] ^= 1
	truncated := orig[:headerLen+chunkSize+tagSize] // drops the last chunks at a boundary
	for name, data := range map[string][]byte{"flipped bit": flipped, "truncated at chunk boundary": truncated, "empty file": nil} {
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := read(t, s, ref); !errors.Is(err, ErrCorrupt) {
			t.Errorf("%s: err = %v, want ErrCorrupt", name, err)
		}
	}

	if err := os.WriteFile(path, orig, 0o600); err != nil {
		t.Fatal(err)
	}
	other, _ := NewFS(s.root, []byte("another-master-key-another-master-key"))
	if _, err := read(t, other, ref); !errors.Is(err, ErrCorrupt) {
		t.Errorf("wrong key: err = %v, want ErrCorrupt", err)
	}

	// A blob moved under another ref is rejected by the final hash check.
	otherRef, _, _ := s.Put(t.Context(), strings.NewReader("different"))
	if err := os.WriteFile(s.path(otherRef), orig, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := read(t, s, otherRef); !errors.Is(err, ErrCorrupt) {
		t.Errorf("swapped file: err = %v, want ErrCorrupt", err)
	}
}

func TestFSRejectsBadRefs(t *testing.T) {
	s := newFS(t)
	for _, ref := range []Ref{"", "../../etc/passwd", Ref(strings.Repeat("A", 64))} {
		if _, err := s.Open(t.Context(), ref); !errors.Is(err, ErrInvalidRef) {
			t.Errorf("Open(%q): %v", ref, err)
		}
	}
}
