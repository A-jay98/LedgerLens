package imports_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/a-jay98/ledgerlens/internal/blob"
	"github.com/a-jay98/ledgerlens/internal/imports"
	"github.com/a-jay98/ledgerlens/internal/jobs"
	"github.com/a-jay98/ledgerlens/internal/pipeline"
	"github.com/a-jay98/ledgerlens/internal/settings"
	"github.com/a-jay98/ledgerlens/internal/statement"
	"github.com/a-jay98/ledgerlens/internal/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Main(m)) }

// The fake statement format, one fact per line:
//
//	FAKE
//	INSTITUTION: Testbank
//	LAST4: 1234
//	KIND: credit
//	CURRENCY: CAD
//	PERIOD: 2026-10-01 2026-10-31
//	OPENING: -10000
//	CLOSING: -25000
//	2026-10-05 -1500 COFFEE SHOP #12
type fakeParser struct{}

func (fakeParser) ID() string   { return "fake" }
func (fakeParser) Version() int { return 3 }
func (fakeParser) Detect(d statement.Document) float64 {
	if len(d.Pages) > 0 && strings.HasPrefix(d.Pages[0], "FAKE\n") {
		return 1
	}
	return 0
}

type userErr struct{}

func (userErr) Error() string      { return "boom: SECRET DESCRIPTOR 123.45" }
func (userErr) UserDetail() string { return "Section Purchases does not add up." }

func (fakeParser) Parse(d statement.Document) (statement.Statement, error) {
	text := d.Pages[0]
	if strings.Contains(text, "PANIC") {
		panic("SECRET DESCRIPTOR")
	}
	if strings.Contains(text, "USERERR") {
		return statement.Statement{}, userErr{}
	}
	if strings.Contains(text, "BADPARSE") {
		return statement.Statement{}, errors.New("cannot read SECRET DESCRIPTOR 123.45")
	}
	var st statement.Statement
	for _, ln := range strings.Split(text, "\n")[1:] {
		ln = strings.TrimSpace(ln)
		switch {
		case ln == "" || strings.HasPrefix(ln, "#"):
		case strings.HasPrefix(ln, "INSTITUTION: "):
			st.Institution = strings.TrimPrefix(ln, "INSTITUTION: ")
		case strings.HasPrefix(ln, "LAST4: "):
			st.Last4 = strings.TrimPrefix(ln, "LAST4: ")
		case strings.HasPrefix(ln, "KIND: "):
			st.AccountKind = strings.TrimPrefix(ln, "KIND: ")
		case strings.HasPrefix(ln, "CURRENCY: "):
			st.Currency = strings.TrimPrefix(ln, "CURRENCY: ")
		case strings.HasPrefix(ln, "PERIOD: "):
			f := strings.Fields(strings.TrimPrefix(ln, "PERIOD: "))
			st.PeriodStart, st.PeriodEnd = day(f[0]), day(f[1])
		case strings.HasPrefix(ln, "OPENING: "):
			v := num(strings.TrimPrefix(ln, "OPENING: "))
			st.Opening = &v
		case strings.HasPrefix(ln, "CLOSING: "):
			v := num(strings.TrimPrefix(ln, "CLOSING: "))
			st.Closing = &v
		default:
			f := strings.SplitN(ln, " ", 3)
			l := statement.Line{PostedOn: day(f[0]), AmountCents: num(f[1]), Description: f[2]}
			if h, ok := strings.CutPrefix(l.Description, "[kind="); ok {
				k, rest, _ := strings.Cut(h, "] ")
				l.KindHint, l.Description = k, rest
			}
			st.Lines = append(st.Lines, l)
		}
	}
	return st, nil
}

func day(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func num(s string) int64 {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		panic(err)
	}
	return n
}

// fakeExtractor treats the file as text.
type fakeExtractor struct {
	mu    sync.Mutex
	calls int
}

func (e *fakeExtractor) Extract(_ context.Context, name string, data []byte) (statement.Document, error) {
	e.mu.Lock()
	e.calls++
	e.mu.Unlock()
	switch {
	case strings.HasSuffix(name, ".csv"): // the real reader, as in production
		return (&statement.FileExtractor{}).Extract(context.Background(), name, data)
	case bytes.HasPrefix(data, []byte("UNREADABLE")):
		return statement.Document{}, errors.New("password protected SECRET")
	case bytes.HasPrefix(data, []byte("SCAN")):
		return statement.Document{Name: name, MediaType: "application/pdf", Data: data}, nil
	}
	return statement.Document{Name: name, MediaType: "application/pdf", Data: data, Pages: []string{string(data)}, OCR: bytes.Contains(data, []byte("OCRDOC"))}, nil
}

// fx builds a fake statement.
type fx struct {
	institution, last4, kind, currency string
	start, end                         string
	opening, closing                   *int64
	lines                              []string
	extra                              string // free text, e.g. a marker; also makes the bytes unique
}

func c(n int64) *int64 { return &n }

func (f fx) bytes() []byte {
	var b strings.Builder
	b.WriteString("FAKE\n")
	if f.institution != "" {
		fmt.Fprintf(&b, "INSTITUTION: %s\n", f.institution)
	}
	if f.last4 != "" {
		fmt.Fprintf(&b, "LAST4: %s\n", f.last4)
	}
	if f.kind != "" {
		fmt.Fprintf(&b, "KIND: %s\n", f.kind)
	}
	if f.currency != "" {
		fmt.Fprintf(&b, "CURRENCY: %s\n", f.currency)
	}
	if f.start != "" {
		fmt.Fprintf(&b, "PERIOD: %s %s\n", f.start, f.end)
	}
	if f.opening != nil {
		fmt.Fprintf(&b, "OPENING: %d\n", *f.opening)
	}
	if f.closing != nil {
		fmt.Fprintf(&b, "CLOSING: %d\n", *f.closing)
	}
	for _, l := range f.lines {
		b.WriteString(l + "\n")
	}
	if f.extra != "" {
		b.WriteString("# " + strings.TrimSpace(f.extra) + "\n")
	}
	return []byte(b.String())
}

// env is one household with a credit account (Testbank 1234), over a real database.
type env struct {
	t       *testing.T
	pool    *pgxpool.Pool
	svc     *imports.Service
	ext     *fakeExtractor
	blobs   blob.Store
	parse   *imports.Runner
	steps   *pipeline.Runner
	jobs    *jobs.Client
	hh      uuid.UUID
	user    uuid.UUID
	account uuid.UUID
	now     time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := testdb.New(t)
	key := []byte("0123456789abcdef0123456789abcdef")
	st, err := settings.NewStore(pool, key)
	if err != nil {
		t.Fatal(err)
	}
	runner, steps := imports.NewRunner(), pipeline.NewRunner()
	jc, err := jobs.New(jobs.Deps{
		Pool: pool, Settings: st, Queues: pipeline.Queues(),
		Workers: []func(*river.Workers) error{runner.Workers(), steps.Workers()},
	})
	if err != nil {
		t.Fatal(err)
	}
	bs, err := blob.NewFS(t.TempDir(), key)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, pool: pool, parse: runner, steps: steps, jobs: jc, ext: &fakeExtractor{}, blobs: bs, now: time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)}
	e.svc = imports.New(imports.Config{
		Pool: pool, Settings: st, Blobs: bs, Jobs: jc, Registry: statement.NewRegistry(fakeParser{}), Extractor: e.ext,
		Redact: func(d statement.Document) string { return "REDACTED " + strconv.Itoa(len(d.Pages)) },
		Now:    func() time.Time { return e.now },
	})
	e.hh, e.user = e.household("Home")
	e.account = e.addAccount(e.hh, "Card", "Testbank", "credit", "1234")
	return e
}

func (e *env) exec(sql string, args ...any) {
	e.t.Helper()
	if _, err := e.pool.Exec(e.t.Context(), sql, args...); err != nil {
		e.t.Fatalf("%s: %v", sql, err)
	}
}

func (e *env) household(name string) (hh, user uuid.UUID) {
	e.t.Helper()
	hh, user = uuid.New(), uuid.New()
	e.exec(`INSERT INTO app_user (id, display_name) VALUES ($1, 'Tester')`, user)
	e.exec(`INSERT INTO household (id, name, created_by) VALUES ($1, $2, $3)`, hh, name, user)
	return hh, user
}

func (e *env) addAccount(hh uuid.UUID, name, institution, kind, last4 string) uuid.UUID {
	e.t.Helper()
	id := uuid.New()
	e.exec(`INSERT INTO account (id, household_id, name, institution, kind, last4) VALUES ($1, $2, $3, $4, $5, $6)`,
		id, hh, name, institution, kind, last4)
	return id
}

// upload stores f and returns its import.
func (e *env) upload(f fx) imports.Import {
	e.t.Helper()
	return e.uploadBytes(f.bytes(), nil)
}

func (e *env) uploadBytes(data []byte, account *uuid.UUID) imports.Import {
	e.t.Helper()
	im, err := e.svc.Upload(e.t.Context(), e.hh, imports.UploadInput{
		Filename: "stmt.pdf", AccountID: account, Via: "web", UserID: e.user, Body: bytes.NewReader(data),
	})
	if err != nil {
		e.t.Fatalf("upload: %v", err)
	}
	return im
}

// run uploads f and runs its job.
func (e *env) run(f fx) imports.Import {
	e.t.Helper()
	im := e.upload(f)
	return e.process(im.ID)
}

func (e *env) process(id uuid.UUID) imports.Import {
	e.t.Helper()
	if err := e.svc.Process(e.t.Context(), e.hh, id); err != nil {
		e.t.Fatalf("process: %v", err)
	}
	return e.get(id)
}

func (e *env) get(id uuid.UUID) imports.Import {
	e.t.Helper()
	d, err := e.svc.Get(e.t.Context(), e.hh, id)
	if err != nil {
		e.t.Fatalf("get: %v", err)
	}
	return d.Import
}

func (e *env) count(sql string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.pool.QueryRow(e.t.Context(), sql, args...).Scan(&n); err != nil {
		e.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func (e *env) txns() int { return e.count(`SELECT count(*) FROM txn WHERE household_id = $1`, e.hh) }

func (e *env) jobsOfKind(kind string) int {
	return e.count(`SELECT count(*) FROM river_job WHERE kind = $1 AND state NOT IN ('cancelled', 'discarded')`, kind)
}

// october is a balanced statement: -10000 + (-1500 -2500 +5000... ) see lines.
func october(extra string) fx {
	return fx{
		institution: "Testbank", last4: "1234", kind: "credit", start: "2026-10-01", end: "2026-10-31",
		opening: c(-10000), closing: c(-10000 - 1500 - 2500 + 4000),
		lines: []string{
			"2026-10-05 -1500 COFFEE SHOP #12",
			"2026-10-09 -2500 GROCER MART 0042",
			"2026-10-20 4000 PAYMENT RECEIVED - THANK YOU",
		},
		extra: extra,
	}
}
