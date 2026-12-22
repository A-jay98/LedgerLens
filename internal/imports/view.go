package imports

import (
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/statement/csvfile"
)

// Statuses and problems, as stored and as the API names them.
const (
	StatusQueued     = "queued"
	StatusNeedsInput = "needs_input"
	StatusUnbalanced = "unbalanced"
	StatusCommitted  = "committed"
	StatusFailed     = "failed"
	StatusDiscarded  = "discarded"

	ProblemUnknownLayout  = "unknown_layout"
	ProblemUnreadable     = "unreadable"
	ProblemParseError     = "parse_error"
	ProblemCurrency       = "currency"
	ProblemAccountUnknown = "account_unknown"
	ProblemBalancesMiss   = "balances_missing"
	ProblemOverlap        = "overlap"
	ProblemUnbalanced     = "unbalanced"
)

// Import is one attempt to turn a file into transactions.
type Import struct {
	ID            uuid.UUID
	FileName      string
	SHA256        string
	Via           string
	Status        string
	Problem       string
	Detail        string
	AccountID     *uuid.UUID
	ParserID      string
	OCRUsed       bool
	PeriodStart   *time.Time
	PeriodEnd     *time.Time
	Opening       *int64
	Closing       *int64
	LinesCents    *int64
	Diff          *int64 // opening + lines - closing, when all three are known
	BalanceSource string
	Gap           bool
	LineCount     int
	NewCount      int
	ReviewCount   int
	CreatedAt     time.Time
	CommittedAt   *time.Time
}

// Line is one staged line of an import.
type Line struct {
	LineNo      int
	PostedOn    time.Time
	TxnOn       *time.Time
	AmountCents int64
	Description string
	Cardholder  string
	Duplicate   bool
}

// Detail is an import with its staged lines.
type Detail struct {
	Import   Import
	Lines    []Line
	Suspects []int
	// CSV is the mapping form's preview, for a CSV that waits for input or does not balance.
	CSV *csvfile.Preview
	// SuggestedAccount pre-selects the likely account for a CSV that waits for one.
	SuggestedAccount *uuid.UUID
}

func dateOf(d pgtype.Date) *time.Time {
	if !d.Valid {
		return nil
	}
	t := time.Date(d.Time.Year(), d.Time.Month(), d.Time.Day(), 0, 0, 0, 0, time.UTC)
	return &t
}

func pgDate(t time.Time) pgtype.Date {
	if t.IsZero() {
		return pgtype.Date{}
	}
	return pgtype.Date{Time: time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), Valid: true}
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func viewOf(r dbq.GetImportViewRow) Import {
	return fromRow(r.ID, r.AccountID, r.Status, r.Problem, r.Detail, r.ParserID, r.OcrUsed, r.PeriodStart, r.PeriodEnd,
		r.OpeningCents, r.ClosingCents, r.BalanceSource, r.LinesCents, r.Gap, r.CreatedAt, r.CommittedAt,
		r.Filename, r.Sha256, r.Via, r.LineCount, r.NewCount, r.ReviewCount)
}

func viewOfList(r dbq.ListImportViewsRow) Import {
	return fromRow(r.ID, r.AccountID, r.Status, r.Problem, r.Detail, r.ParserID, r.OcrUsed, r.PeriodStart, r.PeriodEnd,
		r.OpeningCents, r.ClosingCents, r.BalanceSource, r.LinesCents, r.Gap, r.CreatedAt, r.CommittedAt,
		r.Filename, r.Sha256, r.Via, r.LineCount, r.NewCount, r.ReviewCount)
}

func fromRow(id uuid.UUID, account *uuid.UUID, status string, problem *string, detail, parser string, ocr bool,
	ps, pe pgtype.Date, opening, closing *int64, source *string, lines *int64, gap bool, created time.Time,
	committed *time.Time, file, sha, via string, nLines, nNew, nReview int32,
) Import {
	im := Import{
		ID: id, FileName: file, SHA256: sha, Via: via, Status: status, Problem: str(problem), Detail: detail,
		AccountID: account, ParserID: parser, OCRUsed: ocr, PeriodStart: dateOf(ps), PeriodEnd: dateOf(pe),
		Opening: opening, Closing: closing, LinesCents: lines, BalanceSource: str(source), Gap: gap,
		LineCount: int(nLines), NewCount: int(nNew), ReviewCount: int(nReview), CreatedAt: created, CommittedAt: committed,
	}
	if opening != nil && closing != nil && lines != nil {
		d := *opening + *lines - *closing
		im.Diff = &d
	}
	return im
}

// suspects returns the lines that alone would explain a difference: one equal
// to it (it should not be there, or is there twice) or half of it (the sign was
// read the wrong way round, which moves the sum by twice the line). diff is
// opening + lines - closing.
func suspects(amounts map[int]int64, order []int, diff int64) []int {
	if diff == 0 {
		return nil
	}
	var out []int
	for _, n := range order {
		a := amounts[n]
		if a == 0 {
			continue
		}
		if a == diff || (diff%2 == 0 && a == diff/2) {
			out = append(out, n)
		}
	}
	return out
}
