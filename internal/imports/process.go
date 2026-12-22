package imports

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/a-jay98/ledgerlens/internal/blob"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/statement"
	"github.com/a-jay98/ledgerlens/internal/statement/csvfile"
)

// maxAbsCents bounds any single amount so sums cannot overflow an int64.
const maxAbsCents = 1_000_000_000_000 // $10 billion

// UserDetailer lets a parser's error carry a sentence safe to show: a section
// name, never a descriptor, an amount or a name. Other parser errors are shown
// as a generic phrase, since their text may quote the statement.
type UserDetailer interface{ UserDetail() string }

// Process runs one import.parse job. A problem with the file or its numbers is
// recorded on the import and returns nil; only infrastructure errors (database,
// blob store, cancellation) are returned, which makes River retry.
//
// A PDF with pages that have no text is handed on to the import.ocr job (its
// own one-worker queue) when OCR is on; ProcessOCR then runs the same steps
// with the OCR extractor.
func (s *Service) Process(ctx context.Context, hh, id uuid.UUID) error {
	return s.process(ctx, hh, id, s.extractor, false)
}

// ProcessOCR is Process for an import that Process routed to OCR: the file is
// read with the OCR extractor, so scanned pages come back as text.
func (s *Service) ProcessOCR(ctx context.Context, hh, id uuid.UUID) error {
	return s.process(ctx, hh, id, s.ocr, true)
}

func (s *Service) process(ctx context.Context, hh, id uuid.UUID, ex statement.Extractor, viaOCR bool) error {
	st, err := s.q.LockImport(ctx, dbq.LockImportParams{HouseholdID: hh, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // gone: the household or import was deleted
	}
	if err != nil {
		return err
	}
	if st.Status != StatusQueued {
		return nil // already handled by an earlier or concurrent job
	}
	// Lines are kept across resolve (flipped signs, a chosen account); a fresh
	// or retried import has none and is read from the file.
	if st.LinesCents == nil || st.ParserID == "" || st.AccountID == nil {
		if held, err := s.stage(ctx, hh, id, ex, viaOCR); err != nil || held {
			return err
		}
	}
	if held, err := s.prepareBalances(ctx, hh, id); err != nil || held {
		return err
	}
	return s.finalise(ctx, hh, id, nil)
}

// hold records why an import waits or failed. fresh reports whether it should
// only apply while the import is still queued.
func (s *Service) hold(ctx context.Context, q *dbq.Queries, id uuid.UUID, status, problem, detail string) error {
	var p *string
	if problem != "" {
		p = &problem
	}
	return q.HoldImport(ctx, dbq.HoldImportParams{ID: id, Status: status, Problem: p, Detail: detail})
}

// holdQueued is hold, but only if the import is still queued: a discard or a
// retry that raced with the job wins.
func (s *Service) holdQueued(ctx context.Context, hh, id uuid.UUID, status, problem, detail string) error {
	return s.inTx(ctx, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		cur, err := q.LockImport(ctx, dbq.LockImportParams{HouseholdID: hh, ID: id})
		if err != nil || cur.Status != StatusQueued {
			return nil //nolint:nilerr // gone or no longer ours
		}
		return s.hold(ctx, q, id, status, problem, detail)
	})
}

// stage reads the file, parses it, stores the lines and matches the account.
// It reports held when the import now waits or has failed.
func (s *Service) stage(ctx context.Context, hh, id uuid.UUID, ex statement.Extractor, viaOCR bool) (held bool, err error) {
	file, err := s.q.GetImportFile(ctx, dbq.GetImportFileParams{HouseholdID: hh, ID: id})
	if err != nil {
		return false, err
	}
	data, err := s.readBlob(ctx, blob.Ref(file.Sha256))
	switch {
	case errors.Is(err, blob.ErrNotFound), errors.Is(err, blob.ErrCorrupt):
		return true, s.holdQueued(ctx, hh, id, StatusFailed, ProblemUnreadable, "The stored file is missing or damaged.")
	case err != nil:
		return false, err
	}
	if ex == nil {
		return true, s.holdQueued(ctx, hh, id, StatusFailed, ProblemUnreadable, "Reading files is not available in this build.")
	}
	doc, err := ex.Extract(ctx, file.Filename, data)
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		detail := "The file could not be read."
		if errors.Is(err, statement.ErrOCRUnavailable) {
			return true, s.holdQueued(ctx, hh, id, StatusFailed, ProblemUnreadable, "The PDF is a scan and OCR is not available on this server.")
		}
		var ue *statement.UnreadableError
		if errors.As(err, &ue) && ue.Detail != "" {
			detail = clip(ue.Detail, 200) // content-free by contract
		}
		return true, s.holdQueued(ctx, hh, id, StatusFailed, ProblemUnreadable, detail)
	}
	if !viaOCR && statement.NeedsOCR(doc) {
		// Some or all pages have no text layer. Reading them takes minutes of
		// CPU, so it runs on its own queue; the import stays queued meanwhile.
		switch {
		case s.ocrEnabled() && s.jobs != nil:
			if _, err := s.jobs.Insert(ctx, OCRArgs{HouseholdID: hh, ImportID: id}, nil); err != nil {
				return false, fmt.Errorf("enqueue import.ocr: %w", err)
			}
			return true, nil
		case len(doc.Pages) == 0:
			detail := "The PDF has no text layer (a scan) and OCR is turned off."
			if s.ocr == nil || s.jobs == nil {
				detail = "The PDF has no text layer (a scan) and OCR is not available on this server."
			}
			return true, s.holdQueued(ctx, hh, id, StatusFailed, ProblemUnreadable, detail)
		}
	}
	if doc.MediaType == "application/pdf" && len(doc.Pages) == 0 {
		return true, s.holdQueued(ctx, hh, id, StatusFailed, ProblemUnreadable, "The PDF has no text that could be read.")
	}
	var parser statement.Parser
	var csvAccount uuid.UUID
	if doc.MediaType == statement.MediaCSV {
		// A CSV is read with the mapping saved on its account, never by layout detection.
		var held bool
		parser, csvAccount, held, err = s.csvParser(ctx, hh, id, doc)
		if held || err != nil {
			return held, err
		}
	} else {
		parser, _ = s.registry.Best(doc)
	}
	if parser == nil {
		return true, s.holdQueued(ctx, hh, id, StatusNeedsInput, ProblemUnknownLayout,
			"No parser recognises this layout. An admin can download its redacted layout.")
	}
	stmt, err := safeParse(parser, doc)
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		var me *csvfile.MappingError
		if errors.As(err, &me) {
			// The mapping does not fit this file: back to the mapping form, not a dead end.
			return true, s.holdQueued(ctx, hh, id, StatusNeedsInput, ProblemUnknownLayout, clip(me.UserDetail(), 200))
		}
		detail := "The statement could not be read as " + parser.ID() + "."
		var ud UserDetailer
		if errors.As(err, &ud) {
			detail = clip(ud.UserDetail(), 200)
		}
		return true, s.holdQueued(ctx, hh, id, StatusFailed, ProblemParseError, detail)
	}
	if c := strings.ToUpper(strings.TrimSpace(stmt.Currency)); c != "" && c != "CAD" {
		return true, s.holdQueued(ctx, hh, id, StatusFailed, ProblemCurrency, "Only CAD statements are supported.")
	}
	if problem := checkStatement(&stmt); problem != "" {
		return true, s.holdQueued(ctx, hh, id, StatusFailed, ProblemParseError, problem)
	}

	accounts, err := s.q.ListAccountsForMatch(ctx, hh)
	if err != nil {
		return false, err
	}

	err = s.inTx(ctx, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		cur, err := q.LockImport(ctx, dbq.LockImportParams{HouseholdID: hh, ID: id})
		if err != nil || cur.Status != StatusQueued {
			held = true
			return nil //nolint:nilerr // gone or no longer ours
		}
		if err := q.ResetImportLines(ctx, id); err != nil {
			return err
		}
		rows := make([]dbq.StageImportLinesParams, len(stmt.Lines))
		var sum int64
		for i, l := range stmt.Lines {
			var hint *string
			if validKind(l.KindHint) {
				h := l.KindHint
				hint = &h
			}
			rows[i] = dbq.StageImportLinesParams{
				ImportID: id, LineNo: int32(i + 1), PostedOn: pgDate(l.PostedOn), TxnOn: pgDate(l.TxnOn),
				AmountCents: l.AmountCents, Description: l.Description, Cardholder: l.Cardholder,
				CategoryHint: l.CategoryHint, KindHint: hint,
			}
			sum += l.AmountCents
		}
		if _, err := q.StageImportLines(ctx, rows); err != nil {
			return err
		}
		opening, closing := stmt.Opening, stmt.Closing
		if cur.BalanceSource != nil && *cur.BalanceSource == "user" {
			// What the person typed outlives a re-read of the file.
			opening, closing = cur.OpeningCents, cur.ClosingCents
		}
		if err := q.SetImportStaged(ctx, dbq.SetImportStagedParams{
			ID: id, ParserID: parser.ID(), ParserVersion: int32(parser.Version()), //nolint:gosec // a small counter
			OcrUsed:     doc.OCR,
			PeriodStart: pgDate(stmt.PeriodStart), PeriodEnd: pgDate(stmt.PeriodEnd),
			OpeningCents: opening, ClosingCents: closing, LinesCents: &sum,
		}); err != nil {
			return err
		}
		if cur.BalanceSource != nil && *cur.BalanceSource == "user" {
			if err := q.SetImportBalances(ctx, dbq.SetImportBalancesParams{
				ID: id, OpeningCents: opening, ClosingCents: closing, BalanceSource: cur.BalanceSource, LinesCents: &sum,
			}); err != nil {
				return err
			}
		}
		if cur.AccountID == nil {
			a, problem := csvAccount, ""
			if a == uuid.Nil && doc.MediaType != statement.MediaCSV { // a CSV is only ever filed by what the file or the person says
				a, problem = matchAccount(accounts, stmt, parser.ID())
			} else if a == uuid.Nil {
				problem = "Choose the account this statement belongs to."
			}
			if a == uuid.Nil {
				return s.hold(ctx, q, id, StatusNeedsInput, ProblemAccountUnknown, problem)
			}
			if err := q.SetImportAccount(ctx, dbq.SetImportAccountParams{ID: id, AccountID: &a}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	if held {
		return true, nil
	}
	cur, err := s.q.LockImport(ctx, dbq.LockImportParams{HouseholdID: hh, ID: id})
	if err != nil {
		return false, err
	}
	return cur.Status != StatusQueued, nil
}

// readBlob reads a stored file. The store authenticates it against its
// reference, so a damaged file comes back as blob.ErrCorrupt.
func (s *Service) readBlob(ctx context.Context, ref blob.Ref) ([]byte, error) {
	r, err := s.blobs.Open(ctx, ref)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	return io.ReadAll(io.LimitReader(r, MaxUploadBytes+1))
}

func safeParse(p statement.Parser, d statement.Document) (st statement.Statement, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = errors.New("parser panicked")
		}
	}()
	return p.Parse(d)
}

// checkStatement validates what a parser returned and fills in a missing
// period from the lines. It returns a client-safe problem, or "".
func checkStatement(st *statement.Statement) string {
	if len(st.Lines) > maxLines {
		return "The statement has too many lines."
	}
	for i := range st.Lines {
		l := &st.Lines[i]
		if l.PostedOn.IsZero() {
			return "A line has no date."
		}
		if l.AmountCents > maxAbsCents || l.AmountCents < -maxAbsCents {
			return "A line has an implausible amount."
		}
		l.Description = clip(strings.TrimSpace(l.Description), 500)
		if l.Description == "" {
			l.Description = "(no description)"
		}
		l.Cardholder = clip(strings.TrimSpace(l.Cardholder), 120)
		l.CategoryHint = clip(strings.TrimSpace(l.CategoryHint), 120)
	}
	for _, b := range []*int64{st.Opening, st.Closing} {
		if b != nil && (*b > maxAbsCents*100 || *b < -maxAbsCents*100) {
			return "A balance is implausible."
		}
	}
	if st.PeriodStart.IsZero() || st.PeriodEnd.IsZero() {
		if len(st.Lines) == 0 {
			return "The statement has no period."
		}
		lo, hi := st.Lines[0].PostedOn, st.Lines[0].PostedOn
		for _, l := range st.Lines {
			if l.PostedOn.Before(lo) {
				lo = l.PostedOn
			}
			if l.PostedOn.After(hi) {
				hi = l.PostedOn
			}
		}
		if st.PeriodStart.IsZero() {
			st.PeriodStart = lo
		}
		if st.PeriodEnd.IsZero() {
			st.PeriodEnd = hi
		}
	}
	if st.PeriodEnd.Before(st.PeriodStart) {
		return "The statement period ends before it starts."
	}
	return ""
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func validKind(k string) bool {
	return slices.Contains([]string{"spend", "income", "transfer", "card_payment", "refund", "fee", "interest"}, k)
}

// matchAccount picks the account a statement belongs to, or explains why not.
// Order: institution + last 4; else the only account of that kind that last
// used this parser. The second rule never picks an account whose last 4 is
// known and differs from the statement's, so a second card of one bank is not
// silently added to the first.
func matchAccount(accounts []dbq.ListAccountsForMatchRow, st statement.Statement, parserID string) (uuid.UUID, string) {
	kindOK := func(a dbq.ListAccountsForMatchRow) bool { return st.AccountKind == "" || a.Kind == st.AccountKind }
	// An account with a different institution than the statement's is never it.
	bankOK := func(a dbq.ListAccountsForMatchRow) bool {
		return sameBank(a.Institution, st.Institution)
	}
	if st.Last4 != "" {
		var hits []uuid.UUID
		for _, a := range accounts {
			if a.Last4 == st.Last4 && kindOK(a) && bankOK(a) {
				hits = append(hits, a.ID)
			}
		}
		switch len(hits) {
		case 1:
			return hits[0], ""
		case 0:
		default:
			return uuid.Nil, "More than one account matches this statement. Choose the account."
		}
	}
	var hits []uuid.UUID
	for _, a := range accounts {
		if a.ParserID == parserID && kindOK(a) && bankOK(a) && (a.Last4 == "" || st.Last4 == "" || a.Last4 == st.Last4) {
			hits = append(hits, a.ID)
		}
	}
	if len(hits) == 1 {
		return hits[0], ""
	}
	return uuid.Nil, "Choose the account this statement belongs to."
}

// sameBank reports whether two institution names can be the same bank. People
// type "American Express" while the parser says "American Express Canada", so
// either may be a whole-word prefix of the other, ignoring case. An empty name
// matches anything.
func sameBank(a, b string) bool {
	x, y := strings.Fields(strings.ToLower(a)), strings.Fields(strings.ToLower(b))
	if len(x) == 0 || len(y) == 0 {
		return true
	}
	if len(x) > len(y) {
		x, y = y, x
	}
	return slices.Equal(x, y[:len(x)])
}

// prepareBalances settles opening and closing for the staged lines: what the
// statement or the person gave, else the opening from the previous committed
// import. It reports held when a balance is missing.
func (s *Service) prepareBalances(ctx context.Context, hh, id uuid.UUID) (held bool, err error) {
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		cur, err := q.LockImport(ctx, dbq.LockImportParams{HouseholdID: hh, ID: id})
		if err != nil || cur.Status != StatusQueued {
			held = true
			return nil //nolint:nilerr // gone or no longer ours
		}
		if cur.AccountID == nil || !cur.PeriodStart.Valid {
			held = true
			return s.hold(ctx, q, id, StatusNeedsInput, ProblemAccountUnknown, "Choose the account this statement belongs to.")
		}
		sum, err := q.SumImportLines(ctx, id)
		if err != nil {
			return err
		}
		source := ""
		if cur.BalanceSource != nil {
			source = *cur.BalanceSource
		}
		opening, closing := cur.OpeningCents, cur.ClosingCents
		if source == "previous" {
			opening = nil // recomputed: the previous import may have changed
		}
		prev, err := q.LatestCommittedBefore(ctx, dbq.LatestCommittedBeforeParams{
			HouseholdID: hh, AccountID: cur.AccountID, ExcludeID: id, PeriodStart: cur.PeriodStart,
		})
		havePrev := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if opening == nil && havePrev && prev.ClosingCents != nil {
			opening = prev.ClosingCents
			if source != "user" {
				source = "previous"
			}
		}
		gap := false
		if havePrev && prev.ClosingCents != nil && opening != nil {
			days := cur.PeriodStart.Time.Sub(prev.PeriodEnd.Time).Hours() / 24
			gap = *opening != *prev.ClosingCents || days > 1.5
			if cur.ParserID == csvfile.ID {
				// A CSV has no printed period: it runs from its first to its last line, so
				// the days between files say nothing. Only the balances can show a hole.
				gap = *opening != *prev.ClosingCents
			}
		}
		if cur.ForcedReason != nil && (cur.OpeningCents == nil || opening == nil || *cur.OpeningCents != *opening) {
			// The numbers an admin forced are not these: ask again.
			if err := q.ClearImportForce(ctx, id); err != nil {
				return err
			}
		}
		var src *string
		if source != "" {
			src = &source
		}
		if err := q.SetImportBalances(ctx, dbq.SetImportBalancesParams{
			ID: id, OpeningCents: opening, ClosingCents: closing, BalanceSource: src, LinesCents: &sum, Gap: gap,
		}); err != nil {
			return err
		}
		switch {
		case opening == nil && closing == nil:
			held = true
			return s.hold(ctx, q, id, StatusNeedsInput, ProblemBalancesMiss, "The opening and closing balances are needed.")
		case opening == nil:
			held = true
			return s.hold(ctx, q, id, StatusNeedsInput, ProblemBalancesMiss, "The opening balance is needed.")
		case closing == nil:
			held = true
			return s.hold(ctx, q, id, StatusNeedsInput, ProblemBalancesMiss, "The closing balance is needed.")
		}
		return nil
	})
	return held, err
}

// periodOverlapDays counts the days two inclusive periods share.
func periodOverlapDays(aStart, aEnd, bStart, bEnd time.Time) int {
	lo, hi := aStart, aEnd
	if bStart.After(lo) {
		lo = bStart
	}
	if bEnd.Before(hi) {
		hi = bEnd
	}
	if hi.Before(lo) {
		return 0
	}
	return int(hi.Sub(lo).Hours()/24+0.5) + 1
}
