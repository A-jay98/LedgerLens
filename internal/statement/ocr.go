package statement

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Limits for OCR. Every child process is bounded in time (a context deadline
// and a process-group kill), in output (limitedBuffer) and in the size of the
// image it is given (maxOCRPixels), because poppler and tesseract have no
// memory limit of their own.
const (
	// MaxOCRPages is the most pages one PDF may need OCR for.
	MaxOCRPages = 30
	// DefaultOCRTimeout bounds the whole OCR of one file.
	DefaultOCRTimeout = 9 * time.Minute

	ocrDPI        = 300
	ocrMinDPI     = 100
	maxOCRPixels  = 40_000_000 // 6600 x 6000: A3 at 300 dpi is 17 M
	blankDPI      = 36
	maxPageOCRTxt = 1 << 20
	stepTimeout   = 2 * time.Minute
	maxInfoBytes  = 1 << 20
	maxImageBytes = 64 << 20 // an image bigger than this is not handed to tesseract
)

// ErrOCRUnavailable means OCR was asked for but poppler's pdftoppm/pdfinfo or
// tesseract could not be run.
var ErrOCRUnavailable = errors.New("ocr is not available")

var errStepTimeout = errors.New("ocr step timed out")

// OCRExtractor wraps another Extractor. A PDF whose text layer is missing, in
// whole or for some pages, gets those pages read by tesseract; pages that
// already have text are never re-read. Pages that are blank are skipped.
//
// Each page is rendered by `pdftoppm -r 300 -gray`, read with `tesseract --psm 6
// -c preserve_interword_spaces=1` and its image deleted at once, so at most one
// page image exists at a time. Document.OCR is set when any page was read this way.
type OCRExtractor struct {
	// Base reads the text layer (and anything that is not a PDF). Required.
	Base Extractor
	// Binaries; empty means the name from PATH.
	Pdftoppm, Pdfinfo, Tesseract string
	// TempDir is where private working directories go; empty means os.TempDir.
	TempDir string
	// Timeout bounds the whole file; zero means DefaultOCRTimeout.
	Timeout time.Duration
	// StepTimeout bounds one child process; zero means two minutes.
	StepTimeout time.Duration
	// MaxPages caps the pages that need OCR; zero means MaxOCRPages.
	MaxPages int
}

var _ Extractor = (*OCRExtractor)(nil)

// NeedsOCR reports whether d is a PDF with at least one page without text.
func NeedsOCR(d Document) bool {
	if d.MediaType != MediaPDF {
		return false
	}
	if len(d.Pages) == 0 {
		return true
	}
	for _, p := range d.Pages {
		if strings.TrimSpace(p) == "" {
			return true
		}
	}
	return false
}

// Extract implements Extractor.
func (x *OCRExtractor) Extract(ctx context.Context, name string, data []byte) (Document, error) {
	d, err := x.Base.Extract(ctx, name, data)
	if err != nil || !NeedsOCR(d) {
		return d, err
	}
	total := x.Timeout
	if total <= 0 {
		total = DefaultOCRTimeout
	}
	if dl, ok := ctx.Deadline(); ok {
		// Finish (and record "too long") before the job's own deadline.
		total = max(10*time.Second, min(total, time.Until(dl)-30*time.Second))
	}
	octx, cancel := context.WithTimeout(ctx, total)
	defer cancel()
	pages, used, err := x.read(octx, d.Data, d.Pages)
	switch {
	case ctx.Err() != nil:
		return d, ctx.Err()
	case errors.Is(err, errStepTimeout), octx.Err() != nil:
		return d, unreadable("reading the scan took too long")
	case err != nil:
		return d, err
	}
	d.Pages, d.OCR = pages, used
	return d, nil
}

var (
	pageSize  = regexp.MustCompile(`(?m)^Page\s+(\d+)\s+size:\s+([\d.]+)\s+x\s+([\d.]+)\s+pts`)
	pageCount = regexp.MustCompile(`(?m)^Pages:\s+(\d+)`)
)

type pdfPage struct{ wIn, hIn float64 }

func (x *OCRExtractor) read(ctx context.Context, pdf []byte, have []string) (pages []string, used bool, err error) {
	root := x.TempDir
	if root == "" {
		root = os.TempDir()
	}
	dir, err := os.MkdirTemp(root, "ledgerlens-ocr-")
	if err != nil {
		return nil, false, fmt.Errorf("ocr: temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	in := filepath.Join(dir, "in.pdf")
	if err := os.WriteFile(in, pdf, 0o600); err != nil {
		return nil, false, fmt.Errorf("ocr: write temp file: %w", err)
	}

	info, err := x.run(ctx, dir, x.bin(x.Pdfinfo, "pdfinfo"), maxInfoBytes,
		"-f", "1", "-l", strconv.Itoa(MaxPDFPages), in)
	if err != nil {
		return nil, false, err
	}
	m := pageCount.FindSubmatch(info)
	if m == nil {
		return nil, false, unreadable("the PDF is damaged or not a valid PDF")
	}
	n, _ := strconv.Atoi(string(m[1]))
	if n < 1 || n > MaxPDFPages {
		return nil, false, unreadable("the PDF has more than %d pages", MaxPDFPages)
	}
	sizes := make(map[int]pdfPage, n)
	for _, s := range pageSize.FindAllSubmatch(info, -1) {
		i, _ := strconv.Atoi(string(s[1]))
		w, _ := strconv.ParseFloat(string(s[2]), 64)
		h, _ := strconv.ParseFloat(string(s[3]), 64)
		sizes[i] = pdfPage{w / 72, h / 72}
	}

	pages = make([]string, n)
	copy(pages, have)

	// Which pages need reading: no text and not blank.
	var todo []int
	for i := range pages {
		if strings.TrimSpace(pages[i]) != "" {
			continue
		}
		blank, err := x.blank(ctx, dir, in, i+1)
		if err != nil {
			return nil, false, err
		}
		if !blank {
			todo = append(todo, i)
		}
	}
	limit := x.MaxPages
	if limit <= 0 {
		limit = MaxOCRPages
	}
	if len(todo) > limit {
		return nil, false, unreadable("the scan has more than %d pages; split it and upload the parts", limit)
	}

	for _, i := range todo {
		text, err := x.ocrPage(ctx, dir, in, i+1, sizes[i+1])
		if err != nil {
			return nil, false, err
		}
		pages[i] = text
		used = true
	}
	// Trailing blank pages carry nothing, and an all-blank PDF stays "no text".
	for len(pages) > 0 && strings.TrimSpace(pages[len(pages)-1]) == "" {
		pages = pages[:len(pages)-1]
	}
	if len(pages) == 0 {
		return nil, false, unreadable("no text could be read from the scan")
	}
	return pages, used, nil
}

func (x *OCRExtractor) bin(set, def string) string {
	if set != "" {
		return set
	}
	return def
}

// blank renders page p tiny and reports whether it is (nearly) all white.
func (x *OCRExtractor) blank(ctx context.Context, dir, in string, p int) (bool, error) {
	out := filepath.Join(dir, "blank")
	defer func() { _ = os.Remove(out + ".pgm") }()
	if _, err := x.run(ctx, dir, x.bin(x.Pdftoppm, "pdftoppm"), 1<<10,
		"-r", strconv.Itoa(blankDPI), "-gray", "-f", strconv.Itoa(p), "-l", strconv.Itoa(p),
		"-singlefile", in, out); err != nil {
		return false, err
	}
	if st, serr := os.Stat(out + ".pgm"); serr != nil || st.Size() > maxImageBytes {
		return false, unreadable("a page of the PDF could not be drawn")
	}
	img, err := os.ReadFile(out + ".pgm") //nolint:gosec // our own temp file
	if err != nil {
		return false, unreadable("a page of the PDF could not be drawn")
	}
	// P5 <w> <h> 255 \n then one byte per pixel.
	hdr := bytes.SplitN(img, []byte("\n"), 4)
	if len(hdr) < 4 {
		return false, unreadable("a page of the PDF could not be drawn")
	}
	dark := 0
	for _, b := range hdr[3] {
		if b < 230 {
			dark++
			if dark >= 3 {
				return false, nil
			}
		}
	}
	return true, nil
}

func (x *OCRExtractor) ocrPage(ctx context.Context, dir, in string, p int, sz pdfPage) (string, error) {
	dpi := ocrDPI
	if sz.wIn <= 0 || sz.hIn <= 0 {
		sz = pdfPage{8.5, 11}
	}
	if px := sz.wIn * sz.hIn * float64(dpi*dpi); px > maxOCRPixels {
		dpi = int(math.Sqrt(maxOCRPixels / (sz.wIn * sz.hIn)))
	}
	if dpi < ocrMinDPI {
		return "", unreadable("a page of the PDF is too large to read")
	}
	base := filepath.Join(dir, "page")
	img := base + ".png"
	defer func() { _ = os.Remove(img) }() // tmpfs: never keep a page image longer than needed
	if _, err := x.run(ctx, dir, x.bin(x.Pdftoppm, "pdftoppm"), 1<<10,
		"-r", strconv.Itoa(dpi), "-gray", "-png", "-f", strconv.Itoa(p), "-l", strconv.Itoa(p),
		"-singlefile", in, base); err != nil {
		return "", err
	}
	if st, err := os.Stat(img); err != nil || st.Size() > maxImageBytes {
		return "", unreadable("a page of the PDF could not be drawn")
	}
	out, err := x.run(ctx, dir, x.bin(x.Tesseract, "tesseract"), maxPageOCRTxt,
		img, "stdout", "--psm", "6", "-c", "preserve_interword_spaces=1")
	if err != nil {
		return "", err
	}
	return strings.TrimRight(strings.ReplaceAll(string(out), "\f", ""), " \t\r\n"), nil
}

// run executes one child process in dir with a minimal environment, a time
// limit and a cap on what it may print. It is killed together with any
// children when the limit or ctx expires.
func (x *OCRExtractor) run(ctx context.Context, dir, bin string, maxOut int, args ...string) ([]byte, error) {
	d := x.StepTimeout
	if d <= 0 {
		d = stepTimeout
	}
	cctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	//nolint:gosec // bin is operator configuration; args are flags and our own temp paths
	cmd := exec.CommandContext(cctx, bin, args...)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "LC_ALL=C.UTF-8", "OMP_THREAD_LIMIT=2"}
	if v := os.Getenv("TESSDATA_PREFIX"); v != "" {
		cmd.Env = append(cmd.Env, "TESSDATA_PREFIX="+v)
	}
	out := &limitedBuffer{max: maxOut}
	cmd.Stdout, cmd.Stderr = out, &limitedBuffer{max: 8 << 10}
	runErr := cmd.Run()

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if cctx.Err() != nil {
		return nil, errStepTimeout
	}
	var ee *exec.ExitError
	switch {
	case runErr == nil:
	case errors.Is(runErr, exec.ErrNotFound), errors.Is(runErr, os.ErrNotExist), errors.Is(runErr, os.ErrPermission):
		return nil, fmt.Errorf("%w: %s", ErrOCRUnavailable, filepath.Base(bin))
	case errors.As(runErr, &ee):
		return nil, unreadable("the scan could not be read")
	default:
		return nil, fmt.Errorf("ocr: run %s: %w", filepath.Base(bin), runErr)
	}
	if out.over {
		return nil, unreadable("the scan produced too much text")
	}
	return out.Bytes(), nil
}
