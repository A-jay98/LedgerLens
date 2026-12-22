package imports_test

import (
	"context"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/a-jay98/ledgerlens/internal/imports"
	"github.com/a-jay98/ledgerlens/internal/settings"
	"github.com/a-jay98/ledgerlens/internal/statement"
	"github.com/a-jay98/ledgerlens/internal/statement/statementtest"
)

// ocrParser reads plain "date amount description" lines, as a parser would
// from a statement's text.
type ocrParser struct{}

func (ocrParser) ID() string   { return "ocrfake" }
func (ocrParser) Version() int { return 1 }
func (ocrParser) Detect(d statement.Document) float64 {
	if len(d.Pages) > 0 && strings.Contains(d.Pages[0], "TESTBANK") {
		return 1
	}
	return 0
}

var ocrLine = regexp.MustCompile(`(\d{4}-\d{2}-\d{2})\s+(-?\d+\.\d{2})\s+(\S.*)`)

func cents(s string) int64 {
	f, _ := strconv.ParseFloat(s, 64)
	if f < 0 {
		return int64(f*100 - 0.5)
	}
	return int64(f*100 + 0.5)
}

func (ocrParser) Parse(d statement.Document) (statement.Statement, error) {
	st := statement.Statement{
		Institution: "Testbank", Last4: "1234", AccountKind: "credit",
		PeriodStart: day("2026-10-01"), PeriodEnd: day("2026-10-31"),
	}
	for _, p := range d.Pages {
		for _, ln := range strings.Split(p, "\n") {
			if m := ocrLine.FindStringSubmatch(ln); m != nil {
				st.Lines = append(st.Lines, statement.Line{PostedOn: day(m[1]), AmountCents: cents(m[2]), Description: strings.TrimSpace(m[3])})
			}
		}
	}
	open, closing := int64(-10000), int64(-10000)
	for _, l := range st.Lines {
		closing += l.AmountCents
	}
	st.Opening, st.Closing = &open, &closing
	return st, nil
}

const scannedStatement = "TESTBANK STATEMENT\n2026-10-05  -15.00  EXAMPLE CAFE\n2026-10-09  -25.00  SAMPLE GROCER\n2026-10-20   40.00  PAYMENT RECEIVED"

// ocrEnv is newEnv with the real extractors and a parser for scanned text.
func ocrEnv(t *testing.T) *env {
	t.Helper()
	for _, b := range []string{"pdftoppm", "pdfinfo", "pdftotext", "tesseract"} {
		if _, err := exec.LookPath(b); err != nil {
			t.Skipf("%s not installed", b)
		}
	}
	e := newEnv(t)
	st, err := settings.NewStore(e.pool, []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	base := &statement.FileExtractor{}
	e.svc = imports.New(imports.Config{
		Pool: e.pool, Settings: st, Blobs: e.blobs, Jobs: e.jobs,
		Registry: statement.NewRegistry(ocrParser{}), Extractor: base,
		OCR: &statement.OCRExtractor{Base: base},
		Now: func() time.Time { return e.now },
	})
	return e
}

func TestScannedPDFIsReadThroughTheOCRQueue(t *testing.T) {
	e := ocrEnv(t)
	scan, err := statementtest.ScanPDF(scannedStatement)
	if err != nil {
		t.Fatal(err)
	}
	up := e.uploadBytes(scan, nil)

	// import.parse sees no text layer and hands the file on; the import waits.
	im := e.process(up.ID)
	wantProblem(t, im, imports.StatusQueued, "")
	if n := e.jobsOfKind("import.ocr"); n != 1 {
		t.Fatalf("%d import.ocr jobs, want 1", n)
	}
	if q := e.count(`SELECT count(*) FROM river_job WHERE kind = 'import.ocr' AND queue = $1`, imports.OCRQueue); q != 1 {
		t.Fatal("import.ocr is not on the ocr queue")
	}

	if err := e.svc.ProcessOCR(context.Background(), e.hh, up.ID); err != nil {
		t.Fatal(err)
	}
	im = e.get(up.ID)
	wantProblem(t, im, imports.StatusCommitted, "")
	if !im.OCRUsed {
		t.Error("ocr_used not set")
	}
	if got := e.txns(); got != 3 {
		t.Fatalf("%d transactions, want 3", got)
	}
	if n := e.count(`SELECT count(*) FROM txn WHERE household_id = $1 AND amount_cents = -2500`, e.hh); n != 1 {
		t.Error("the grocer line was not read as -25.00")
	}
}

func TestScanStaysHeldWhenOCRFlagIsOff(t *testing.T) {
	e := ocrEnv(t)
	e.exec(`INSERT INTO setting (key, value) VALUES ('flag.ocr', 'false')`)
	st, err := settings.NewStore(e.pool, []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	base := &statement.FileExtractor{}
	e.svc = imports.New(imports.Config{
		Pool: e.pool, Settings: st, Blobs: e.blobs, Jobs: e.jobs,
		Registry: statement.NewRegistry(ocrParser{}), Extractor: base, OCR: &statement.OCRExtractor{Base: base},
	})
	scan, err := statementtest.ScanPDF(scannedStatement)
	if err != nil {
		t.Fatal(err)
	}
	im := e.process(e.uploadBytes(scan, nil).ID)
	wantProblem(t, im, imports.StatusFailed, imports.ProblemUnreadable)
	if !strings.Contains(im.Detail, "OCR is turned off") {
		t.Errorf("detail = %q", im.Detail)
	}
	if n := e.jobsOfKind("import.ocr"); n != 0 {
		t.Fatalf("%d import.ocr jobs with the flag off", n)
	}
}

func TestBlankScanFailsAfterOCR(t *testing.T) {
	e := ocrEnv(t)
	scan, err := statementtest.ScanPDF("", "")
	if err != nil {
		t.Fatal(err)
	}
	up := e.uploadBytes(scan, nil)
	e.process(up.ID)
	if err := e.svc.ProcessOCR(context.Background(), e.hh, up.ID); err != nil {
		t.Fatal(err)
	}
	im := e.get(up.ID)
	wantProblem(t, im, imports.StatusFailed, imports.ProblemUnreadable)
	if e.txns() != 0 {
		t.Fatal("transactions from a blank scan")
	}
}

// A retry after a finished import.ocr must get a new job, not be dropped as a
// duplicate of the completed one.
func TestRetryAfterCompletedOCRJobEnqueuesAgain(t *testing.T) {
	e := ocrEnv(t)
	scan, err := statementtest.ScanPDF(scannedStatement)
	if err != nil {
		t.Fatal(err)
	}
	up := e.uploadBytes(scan, nil)
	e.process(up.ID)
	e.exec(`UPDATE river_job SET state = 'completed', finalized_at = now() WHERE kind = 'import.ocr'`)
	e.exec(`UPDATE import SET status = 'queued' WHERE id = $1`, up.ID)
	e.process(up.ID)
	if n := e.count(`SELECT count(*) FROM river_job WHERE kind = 'import.ocr' AND state = 'available'`); n != 1 {
		t.Fatalf("%d live import.ocr jobs after the retry, want 1", n)
	}
}
