package statement

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

// Media types Extract assigns to Document.MediaType. They come from sniffing
// the content, never from the file name or the upload's declared type.
const (
	MediaPDF = "application/pdf"
	MediaOFX = "application/x-ofx"
	MediaCSV = "text/csv"
)

// Limits applied to every uploaded file.
const (
	MaxFileBytes = 25 << 20 // largest accepted upload
	MaxPDFPages  = 200
	maxTextBytes = 16 << 20 // largest pdftotext output we keep
)

// ErrUnreadable is matched (errors.Is) by every error that means "this file is
// held as problem=unreadable". The detail is safe to show and store: it never
// contains file content.
var ErrUnreadable = errors.New("unreadable file")

// UnreadableError explains why a file cannot be read.
type UnreadableError struct{ Detail string }

// Error implements error.
func (e *UnreadableError) Error() string { return "unreadable file: " + e.Detail }

// Is makes errors.Is(err, ErrUnreadable) true.
func (e *UnreadableError) Is(target error) bool { return target == ErrUnreadable }

func unreadable(format string, a ...any) error {
	return &UnreadableError{Detail: fmt.Sprintf(format, a...)}
}

// FileExtractor is the Extractor for text-bearing files: PDF (through
// poppler's pdftotext), OFX/QFX and CSV. A PDF with no text layer comes back
// with Pages == nil; OCR is a separate extractor that wraps this one.
type FileExtractor struct {
	// Pdftotext is the binary to run; empty means "pdftotext" from PATH.
	Pdftotext string
	// Timeout bounds one pdftotext run; zero means 60 seconds.
	Timeout time.Duration
}

var _ Extractor = (*FileExtractor)(nil)

// Extract sniffs data and returns the Document. Errors matching
// ErrUnreadable mean the file is held; other errors are operational (poppler
// missing, context cancelled).
//
// For CSV, Document.Data is normalised to UTF-8 without a byte-order mark. For
// OFX it is left as uploaded (use DecodeText to read it).
func (x *FileExtractor) Extract(ctx context.Context, name string, data []byte) (Document, error) {
	d := Document{Name: name}
	if len(data) == 0 {
		return d, unreadable("the file is empty")
	}
	if len(data) > MaxFileBytes {
		return d, unreadable("the file is larger than %d MB", MaxFileBytes>>20)
	}
	switch Sniff(data) {
	case MediaPDF:
		d.MediaType, d.Data = MediaPDF, data
		pages, err := x.pdfPages(ctx, data)
		if err != nil {
			return d, err
		}
		d.Pages = pages
		return d, nil
	case MediaOFX:
		d.MediaType, d.Data = MediaOFX, data
		return d, nil
	case MediaCSV:
		d.MediaType, d.Data = MediaCSV, []byte(DecodeText(data))
		return d, nil
	}
	return d, unreadable("the file is not a PDF, OFX/QFX or CSV statement")
}

// Sniff classifies data by content: MediaPDF, MediaOFX, MediaCSV or "".
func Sniff(data []byte) string {
	head := data
	if len(head) > 4096 {
		head = head[:4096]
	}
	if i := bytes.Index(head, []byte("%PDF-")); i >= 0 && i < 1024 {
		return MediaPDF
	}
	trim := bytes.TrimLeft(bytes.TrimPrefix(head, []byte("\xef\xbb\xbf")), " \t\r\n")
	up := bytes.ToUpper(trim)
	if bytes.HasPrefix(up, []byte("OFXHEADER:")) || bytes.HasPrefix(up, []byte("<OFX")) ||
		(bytes.HasPrefix(up, []byte("<?XML")) || bytes.HasPrefix(up, []byte("<?OFX"))) && bytes.Contains(up, []byte("<OFX")) {
		return MediaOFX
	}
	if looksLikeCSV(data) {
		return MediaCSV
	}
	return ""
}

// looksLikeCSV: text (no NUL or other control bytes), at least two non-empty
// lines, and a delimiter on the first line.
func looksLikeCSV(data []byte) bool {
	n := min(len(data), 64<<10)
	for _, b := range data[:n] {
		if b < 0x20 && b != '\t' && b != '\n' && b != '\r' {
			return false
		}
	}
	text := DecodeText(data[:n])
	lines := 0
	first := ""
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		if lines == 0 {
			first = l
		}
		lines++
	}
	return lines >= 2 && strings.ContainsAny(first, ",;\t")
}

// DecodeText turns uploaded text bytes into UTF-8: it drops a UTF-8 byte-order
// mark and, when the bytes are not valid UTF-8, reads them as Windows-1252.
func DecodeText(data []byte) string {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if utf8.Valid(data) {
		return string(data)
	}
	var sb strings.Builder
	sb.Grow(len(data) + len(data)/4)
	for _, b := range data {
		switch {
		case b < 0x80 || b >= 0xA0:
			sb.WriteRune(rune(b))
		default:
			sb.WriteRune(cp1252[b-0x80])
		}
	}
	return sb.String()
}

// cp1252 maps bytes 0x80..0x9F; the five undefined ones become U+FFFD.
var cp1252 = [32]rune{
	0x20AC, 0xFFFD, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021,
	0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0xFFFD, 0x017D, 0xFFFD,
	0xFFFD, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014,
	0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0xFFFD, 0x017E, 0x0178,
}

func (x *FileExtractor) pdfPages(ctx context.Context, data []byte) ([]string, error) {
	bin := x.Pdftotext
	if bin == "" {
		bin = "pdftotext"
	}
	timeout := x.Timeout
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	// A private directory holds the input; it is removed whatever happens.
	dir, err := os.MkdirTemp("", "ledgerlens-pdf-")
	if err != nil {
		return nil, fmt.Errorf("extract: temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	in := filepath.Join(dir, "in.pdf")
	if err := os.WriteFile(in, data, 0o600); err != nil {
		return nil, fmt.Errorf("extract: write temp file: %w", err)
	}

	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// -l caps the work at one page past the limit so oversize files are
	// detected without converting all of them.
	//nolint:gosec // bin is operator configuration and in is our own temp file; no upload data reaches the command line
	cmd := exec.CommandContext(cctx, bin, "-layout", "-enc", "UTF-8", "-l", fmt.Sprint(MaxPDFPages+1), in, "-")
	cmd.Dir = dir
	cmd.WaitDelay = 2 * time.Second // a child holding the pipes open cannot outlive the timeout
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "LC_ALL=C.UTF-8"}
	out := &limitedBuffer{max: maxTextBytes}
	var stderr limitedBuffer
	stderr.max = 8 << 10
	cmd.Stdout, cmd.Stderr = out, &stderr
	runErr := cmd.Run()

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if errors.Is(cctx.Err(), context.DeadlineExceeded) {
		return nil, unreadable("reading the PDF took too long")
	}
	var ee *exec.ExitError
	switch {
	case runErr == nil:
	case errors.As(runErr, &ee):
		msg := strings.ToLower(stderr.String())
		// Exit 3 is poppler's "permissions forbid copying text".
		if ee.ExitCode() == 3 || strings.Contains(msg, "password") || strings.Contains(msg, "encrypt") {
			return nil, unreadable("the PDF is password-protected or restricted; remove the protection and upload it again")
		}
		return nil, unreadable("the PDF is damaged or not a valid PDF")
	default:
		return nil, fmt.Errorf("extract: run pdftotext: %w", runErr)
	}
	if out.over {
		return nil, unreadable("the PDF has too much text")
	}

	pages := strings.Split(out.String(), "\f")
	if n := len(pages); n > 0 && strings.TrimSpace(pages[n-1]) == "" {
		pages = pages[:n-1]
	}
	if len(pages) > MaxPDFPages {
		return nil, unreadable("the PDF has more than %d pages", MaxPDFPages)
	}
	hasText := false
	for _, p := range pages {
		if strings.TrimSpace(p) != "" {
			hasText = true
			break
		}
	}
	if !hasText {
		return nil, nil // no text layer: the caller holds it until OCR exists
	}
	return pages, nil
}

type limitedBuffer struct {
	bytes.Buffer
	max  int
	over bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > b.max {
		b.over = true
		return len(p), nil // swallow: pdftotext finishes, we discard
	}
	return b.Buffer.Write(p)
}
