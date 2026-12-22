package statement_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/a-jay98/ledgerlens/internal/statement"
	"github.com/a-jay98/ledgerlens/internal/statement/statementtest"
)

func needOCRTools(t *testing.T) {
	t.Helper()
	for _, b := range []string{"pdftoppm", "pdfinfo", "tesseract"} {
		if _, err := exec.LookPath(b); err != nil {
			t.Skipf("%s not installed", b)
		}
	}
}

func ocrExtractor() *statement.OCRExtractor {
	return &statement.OCRExtractor{Base: &statement.FileExtractor{}}
}

const sample = "CARDMEMBER ONE\nDate     Details            Amount\nOct 05   EXAMPLE CAFE        12.50\nOct 09   SAMPLE GROCER      104.75"

func TestOCRReadsAScan(t *testing.T) {
	needOCRTools(t)
	scan, err := statementtest.ScanPDF(sample)
	if err != nil {
		t.Fatal(err)
	}
	base, err := (&statement.FileExtractor{}).Extract(t.Context(), "s.pdf", scan)
	if err != nil || len(base.Pages) != 0 {
		t.Fatalf("test PDF should have no text layer: %+v %v", base.Pages, err)
	}
	d, err := ocrExtractor().Extract(t.Context(), "s.pdf", scan)
	if err != nil {
		t.Fatal(err)
	}
	if !d.OCR || len(d.Pages) != 1 {
		t.Fatalf("doc = ocr %v, %d pages", d.OCR, len(d.Pages))
	}
	for _, want := range []string{"EXAMPLE CAFE", "12.50", "SAMPLE GROCER", "104.75"} {
		if !strings.Contains(d.Pages[0], want) {
			t.Errorf("OCR text lacks %q:\n%s", want, d.Pages[0])
		}
	}
}

func TestOCRLeavesTextPDFsAlone(t *testing.T) {
	needOCRTools(t)
	d, err := ocrExtractor().Extract(t.Context(), "s.pdf", statementtest.PDF("hello text layer"))
	if err != nil || d.OCR || len(d.Pages) != 1 || !strings.Contains(d.Pages[0], "hello text layer") {
		t.Fatalf("got %+v, %v", d, err)
	}
}

func TestOCRMixedPDFReadsOnlyPagesWithoutText(t *testing.T) {
	needOCRTools(t)
	// A two-page image PDF whose base extraction says one page has text: only
	// the other page may be read, and the text page must stay as given.
	scan, err := statementtest.ScanPDF(sample, "")
	if err != nil {
		t.Fatal(err)
	}
	base := stubExtractor{pages: []string{"TEXT LAYER PAGE", ""}}
	x := &statement.OCRExtractor{Base: base}
	d, err := x.Extract(t.Context(), "s.pdf", scan)
	if err != nil {
		t.Fatal(err)
	}
	// Page 1 has text from the base and must be untouched; page 2 is blank, so
	// it is skipped and, being trailing, dropped.
	if len(d.Pages) != 1 || d.Pages[0] != "TEXT LAYER PAGE" || d.OCR {
		t.Fatalf("pages = %q ocr = %v", d.Pages, d.OCR)
	}
	base = stubExtractor{pages: []string{"", "TEXT LAYER PAGE"}}
	d, err = (&statement.OCRExtractor{Base: base}).Extract(t.Context(), "s.pdf", scan)
	if err != nil || !d.OCR || len(d.Pages) != 2 || !strings.Contains(d.Pages[0], "EXAMPLE CAFE") || d.Pages[1] != "TEXT LAYER PAGE" {
		t.Fatalf("got %q ocr %v, %v", d.Pages, d.OCR, err)
	}
}

type stubExtractor struct{ pages []string }

func (s stubExtractor) Extract(_ context.Context, name string, data []byte) (statement.Document, error) {
	return statement.Document{Name: name, MediaType: statement.MediaPDF, Data: data, Pages: s.pages}, nil
}

func TestOCRBlankScanIsUnreadable(t *testing.T) {
	needOCRTools(t)
	scan, err := statementtest.ScanPDF("", "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = ocrExtractor().Extract(t.Context(), "s.pdf", scan)
	if !errors.Is(err, statement.ErrUnreadable) {
		t.Fatalf("err = %v, want unreadable", err)
	}
}

func TestOCRPageCap(t *testing.T) {
	needOCRTools(t)
	pages := make([]string, 4)
	for i := range pages {
		pages[i] = sample
	}
	scan, err := statementtest.ScanPDF(pages...)
	if err != nil {
		t.Fatal(err)
	}
	x := ocrExtractor()
	x.MaxPages = 3
	_, err = x.Extract(t.Context(), "s.pdf", scan)
	var ue *statement.UnreadableError
	if !errors.As(err, &ue) || !strings.Contains(ue.Detail, "more than 3 pages") {
		t.Fatalf("err = %v", err)
	}
}

func TestOCRMissingToolIsUnavailable(t *testing.T) {
	needOCRTools(t)
	scan, err := statementtest.ScanPDF(sample)
	if err != nil {
		t.Fatal(err)
	}
	x := ocrExtractor()
	x.Tesseract = "/nonexistent/tesseract"
	if _, err := x.Extract(t.Context(), "s.pdf", scan); !errors.Is(err, statement.ErrOCRUnavailable) {
		t.Fatalf("err = %v", err)
	}
}

// A tesseract that never finishes is killed, with the child it started.
func TestOCRTimeoutKillsTheProcessGroup(t *testing.T) {
	needOCRTools(t)
	scan, err := statementtest.ScanPDF(sample)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pids")
	script := filepath.Join(dir, "tesseract")
	// The shell records its own pid and its child's, then waits on the child.
	body := "#!/bin/sh\necho $$ >> " + pidFile + "\nsleep 300 &\necho $! >> " + pidFile + "\nwait\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil { //nolint:gosec // test helper script
		t.Fatal(err)
	}
	x := ocrExtractor()
	x.Tesseract = script
	x.StepTimeout = 4 * time.Second // poppler steps must fit; only the fake tesseract hangs
	start := time.Now()
	_, err = x.Extract(t.Context(), "s.pdf", scan)
	if !errors.Is(err, statement.ErrUnreadable) || !strings.Contains(err.Error(), "too long") {
		t.Fatalf("err = %v", err)
	}
	if time.Since(start) > 30*time.Second {
		t.Fatalf("took %v", time.Since(start))
	}
	raw, rerr := os.ReadFile(pidFile)
	if rerr != nil {
		t.Fatalf("script never ran: %v", rerr)
	}
	pids := strings.Fields(string(raw))
	if len(pids) != 2 {
		t.Fatalf("pids = %v", pids)
	}
	for _, p := range pids {
		pid, _ := strconv.Atoi(p)
		deadline := time.Now().Add(3 * time.Second)
		for syscall.Kill(pid, 0) == nil && !isZombie(pid) && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
		}
		if syscall.Kill(pid, 0) == nil && !isZombie(pid) {
			t.Errorf("process %d survived the timeout", pid)
		}
	}
}

func isZombie(pid int) bool {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	s := string(b)
	i := strings.LastIndex(s, ")")
	return i >= 0 && len(s) > i+2 && s[i+2] == 'Z'
}
