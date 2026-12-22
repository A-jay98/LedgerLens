package imports

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/blob"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/pipeline"
	"github.com/a-jay98/ledgerlens/internal/statement/csvfile"
)

func (s *Service) view(ctx context.Context, hh, id uuid.UUID) (Import, error) {
	r, err := s.q.GetImportView(ctx, dbq.GetImportViewParams{HouseholdID: hh, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Import{}, apperr.NotFound()
	}
	if err != nil {
		return Import{}, err
	}
	return viewOf(r), nil
}

// List returns the household's imports, newest first.
func (s *Service) List(ctx context.Context, hh uuid.UUID, account *uuid.UUID, limit int) ([]Import, error) {
	if limit < 1 || limit > 200 {
		limit = 50
	}
	rows, err := s.q.ListImportViews(ctx, dbq.ListImportViewsParams{HouseholdID: hh, AccountID: account, MaxRows: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]Import, len(rows))
	for i, r := range rows {
		out[i] = viewOfList(r)
	}
	return out, nil
}

// Get returns an import with its staged lines, which of them the household
// already has, and the lines that would explain an imbalance.
func (s *Service) Get(ctx context.Context, hh, id uuid.UUID) (Detail, error) {
	im, err := s.view(ctx, hh, id)
	if err != nil {
		return Detail{}, err
	}
	rows, err := s.q.ListImportLines(ctx, id)
	if err != nil {
		return Detail{}, err
	}
	d := Detail{Import: im, Lines: make([]Line, len(rows))}
	dup := map[int]bool{}
	if im.AccountID != nil && len(rows) > 0 {
		fps, _, _ := fingerprints(*im.AccountID, rows)
		existing, err := s.q.ExistingFingerprints(ctx, dbq.ExistingFingerprintsParams{HouseholdID: hh, Fingerprints: fps})
		if err != nil {
			return Detail{}, err
		}
		owner := make(map[string]uuid.UUID, len(existing))
		for _, e := range existing {
			owner[e.Fingerprint] = e.ImportID
		}
		for i, fp := range fps {
			// Already in the ledger from another import. Its own rows are not duplicates.
			if o, ok := owner[fp]; ok && o != id {
				dup[i] = true
			}
		}
	}
	amounts := make(map[int]int64, len(rows))
	order := make([]int, len(rows))
	for i, r := range rows {
		order[i] = int(r.LineNo)
		amounts[int(r.LineNo)] = r.AmountCents
		l := Line{
			LineNo: int(r.LineNo), PostedOn: *dateOf(r.PostedOn), TxnOn: dateOf(r.TxnOn), AmountCents: r.AmountCents,
			Description: r.Description, Cardholder: r.Cardholder, Duplicate: dup[i],
		}
		d.Lines[i] = l
	}
	if im.Diff != nil && im.Status == StatusUnbalanced {
		d.Suspects = suspects(amounts, order, *im.Diff)
	}
	if d.CSV, err = s.csvPreview(ctx, hh, im); err != nil {
		return Detail{}, err
	}
	if d.SuggestedAccount, err = s.csvSuggestion(ctx, hh, im); err != nil {
		return Detail{}, err
	}
	return d, nil
}

// Answers is what a person tells a held import.
type Answers struct {
	AccountID    *uuid.UUID
	OpeningCents *int64
	ClosingCents *int64
	AllowOverlap bool
	// FlipLines are line numbers whose sign was read the wrong way round.
	FlipLines []int
	// CSV maps a CSV file's columns. It is saved on the account (the one in
	// AccountID, else the import's) and the file is read again with it.
	CSV *csvfile.Profile
}

// Resolve applies the answers to a held import and queues it again from the
// lines already staged (so flipped signs and a chosen account are kept).
func (s *Service) Resolve(ctx context.Context, hh uuid.UUID, id uuid.UUID, a Answers) (Import, error) {
	flips := slices.Clone(a.FlipLines)
	slices.Sort(flips)
	flips = slices.Compact(flips)
	for _, n := range flips {
		if n < 1 || n > maxLines {
			return Import{}, apperr.Invalid("Unknown line number.")
		}
	}
	for _, b := range []*int64{a.OpeningCents, a.ClosingCents} {
		if b != nil && (*b > maxAbsCents*100 || *b < -maxAbsCents*100) {
			return Import{}, apperr.Invalid("A balance is implausible.")
		}
	}
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		cur, err := q.LockImport(ctx, dbq.LockImportParams{HouseholdID: hh, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound()
		}
		if err != nil {
			return err
		}
		if cur.Status != StatusNeedsInput && cur.Status != StatusUnbalanced {
			return apperr.Conflict("This import is not waiting for an answer.")
		}
		if a.CSV != nil {
			if csv, err := s.isCSV(ctx, hh, id); err != nil {
				return err
			} else if !csv {
				return apperr.Invalid("A column mapping only applies to a CSV file.")
			}
		} else {
			switch str(cur.Problem) {
			case ProblemUnknownLayout, ProblemUnreadable, ProblemParseError, ProblemCurrency:
				return apperr.Conflict("This file could not be read. Retry it after the app is updated.")
			}
		}
		if a.AccountID != nil {
			if err := s.checkAccount(ctx, q, hh, *a.AccountID); err != nil {
				return err
			}
		}
		if a.CSV != nil {
			account := a.AccountID
			if account == nil {
				account = cur.AccountID
			}
			if account != nil && a.AccountID == nil {
				if err := s.checkAccount(ctx, q, hh, *account); err != nil {
					return err
				}
			}
			if err := s.applyCSVProfile(ctx, q, tx, hh, id, account, *a.CSV); err != nil {
				return err
			}
		}
		if len(flips) > 0 {
			n, err := q.FlipImportLines(ctx, dbq.FlipImportLinesParams{ImportID: id, LineNos: toInt32(flips)})
			if err != nil {
				return err
			}
			if int(n) != len(flips) {
				return apperr.Invalid("Unknown line number.")
			}
		}
		decided := a.AccountID != nil || a.OpeningCents != nil || a.ClosingCents != nil || len(flips) > 0
		if err := q.ApplyImportAnswers(ctx, dbq.ApplyImportAnswersParams{
			ID: id, AccountID: a.AccountID, OpeningCents: a.OpeningCents, ClosingCents: a.ClosingCents,
			AllowOverlap: a.AllowOverlap, ClearForce: decided,
		}); err != nil {
			return err
		}
		if err := q.QueueImport(ctx, id); err != nil {
			return err
		}
		if err := s.enqueueParse(ctx, tx, hh, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, "import.resolve", audit.Target{Type: "import", ID: id.String()}, nil, map[string]any{
			"account_set": a.AccountID != nil, "balances_set": a.OpeningCents != nil || a.ClosingCents != nil,
			"flipped": len(flips), "allow_overlap": a.AllowOverlap, "csv_mapped": a.CSV != nil,
		})
	})
	if err != nil {
		return Import{}, err
	}
	return s.view(ctx, hh, id)
}

func toInt32(v []int) []int32 {
	out := make([]int32, len(v))
	for i, n := range v {
		out[i] = int32(n) //nolint:gosec // validated to 1..maxLines by Resolve
	}
	return out
}

// Retry parses the stored file again. A held or failed import starts over
// (keeping its account); a discarded one becomes a new import of the same file.
func (s *Service) Retry(ctx context.Context, hh, id uuid.UUID) (Import, error) {
	outID := id
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		cur, err := q.LockImport(ctx, dbq.LockImportParams{HouseholdID: hh, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound()
		}
		if err != nil {
			return err
		}
		switch cur.Status {
		case StatusQueued:
			return nil
		case StatusCommitted:
			return apperr.Conflict("This import is committed. Discard it first to import the file again.")
		case StatusDiscarded:
			n, err := q.InsertImport(ctx, dbq.InsertImportParams{ID: newID(), HouseholdID: hh, FileID: cur.FileID, AccountID: cur.AccountID})
			if errors.Is(err, pgx.ErrNoRows) { // someone already did
				outID, err = q.GetLiveImportIDByFile(ctx, dbq.GetLiveImportIDByFileParams{HouseholdID: hh, FileID: cur.FileID})
				return err
			} else if err != nil {
				return err
			}
			outID = n
			if err := s.enqueueParse(ctx, tx, hh, n); err != nil {
				return err
			}
			return audit.Record(ctx, tx, "import.retry", audit.Target{Type: "import", ID: n.String()}, nil, map[string]any{"from": id})
		}
		if err := q.ResetImportLines(ctx, id); err != nil {
			return err
		}
		if err := q.ResetImportForRetry(ctx, id); err != nil {
			return err
		}
		if err := s.enqueueParse(ctx, tx, hh, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, "import.retry", audit.Target{Type: "import", ID: id.String()}, nil, nil)
	})
	if err != nil {
		return Import{}, err
	}
	return s.view(ctx, hh, outID)
}

// Discard drops an import. A committed one gives up its transactions, except
// those another committed import of the account also covers: they move to it,
// so a duplicate import never leaves a hole behind.
func (s *Service) Discard(ctx context.Context, hh, id uuid.UUID) error {
	return s.inTx(ctx, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		cur, err := q.LockImport(ctx, dbq.LockImportParams{HouseholdID: hh, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound()
		}
		if err != nil {
			return err
		}
		if cur.Status == StatusDiscarded {
			return nil
		}
		removed, moved := 0, 0
		if cur.Status == StatusCommitted && cur.AccountID != nil {
			if err := q.LockAccount(ctx, cur.AccountID.String()); err != nil {
				return err
			}
			mine, err := q.ListImportTxnFingerprints(ctx, dbq.ListImportTxnFingerprintsParams{HouseholdID: hh, ImportID: id})
			if err != nil {
				return err
			}
			heir, err := s.heirs(ctx, q, hh, *cur.AccountID, id)
			if err != nil {
				return err
			}
			byImport := map[uuid.UUID][]uuid.UUID{}
			for _, t := range mine {
				if to, ok := heir[t.Fingerprint]; ok {
					byImport[to] = append(byImport[to], t.ID)
				}
			}
			for to, ids := range byImport {
				if err := q.ReassignTxns(ctx, dbq.ReassignTxnsParams{HouseholdID: hh, ToImport: to, Ids: ids}); err != nil {
					return err
				}
				moved += len(ids)
			}
			n, err := q.DeleteTxnsOfImport(ctx, dbq.DeleteTxnsOfImportParams{HouseholdID: hh, ImportID: id})
			if err != nil {
				return err
			}
			removed = int(n)
		}
		if err := q.ResetImportLines(ctx, id); err != nil {
			return err
		}
		if err := q.MarkImportDiscarded(ctx, id); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, "import.discard", audit.Target{Type: "import", ID: id.String()},
			map[string]any{"status": cur.Status}, map[string]any{"transactions_removed": removed, "transactions_moved": moved}); err != nil {
			return err
		}
		if removed+moved > 0 && s.jobs != nil {
			return pipeline.EnqueueTx(ctx, s.jobs, tx, hh)
		}
		return nil
	})
}

// heirs maps the fingerprints another committed import of the account staged to
// that import, so a discarded import's shared transactions can move to it.
func (s *Service) heirs(ctx context.Context, q *dbq.Queries, hh, account, except uuid.UUID) (map[string]uuid.UUID, error) {
	periods, err := q.ListCommittedPeriods(ctx, dbq.ListCommittedPeriodsParams{HouseholdID: hh, AccountID: &account, ExcludeID: except})
	if err != nil {
		return nil, err
	}
	out := map[string]uuid.UUID{}
	for _, p := range periods {
		lines, err := q.ListImportLines(ctx, p.ID)
		if err != nil {
			return nil, err
		}
		fps, _, _ := fingerprints(account, lines)
		for _, fp := range fps {
			if _, ok := out[fp]; !ok {
				out[fp] = p.ID
			}
		}
	}
	return out, nil
}

// Force commits an unbalanced import anyway. The reason and the difference are
// kept on the import and in the audit trail. Callers check the admin role.
func (s *Service) Force(ctx context.Context, hh, id, by uuid.UUID, reason string) (Import, error) {
	reason = strings.TrimSpace(reason)
	if len([]rune(reason)) < 3 || len([]rune(reason)) > 500 {
		return Import{}, apperr.Invalid("Give a reason of 3 to 500 characters.")
	}
	if err := s.finalise(ctx, hh, id, &forceRequest{By: by, Reason: reason}); err != nil {
		return Import{}, err
	}
	return s.view(ctx, hh, id)
}

// File is an original upload.
type File struct {
	Body io.ReadCloser
	Size int64
	Name string
}

// OpenFile opens the original file of an import.
func (s *Service) OpenFile(ctx context.Context, hh, id uuid.UUID) (File, error) {
	f, err := s.q.GetImportFile(ctx, dbq.GetImportFileParams{HouseholdID: hh, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return File{}, apperr.NotFound()
	}
	if err != nil {
		return File{}, err
	}
	r, err := s.blobs.Open(ctx, blob.Ref(f.Sha256))
	if errors.Is(err, blob.ErrNotFound) {
		return File{}, apperr.NotFound()
	}
	if err != nil {
		return File{}, err
	}
	return File{Body: r, Size: f.SizeBytes, Name: f.Filename}, nil
}

// Redacted returns the statement's text layout with digits and names masked
// (see docs/imports.md), for building a parser without sharing the statement.
func (s *Service) Redacted(ctx context.Context, hh, id uuid.UUID) (string, error) {
	if s.redact == nil || s.extractor == nil {
		return "", apperr.ErrNotImplemented
	}
	f, err := s.OpenFile(ctx, hh, id)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(f.Body, MaxUploadBytes+1))
	if err != nil {
		return "", err
	}
	doc, err := s.extractor.Extract(ctx, f.Name, data)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", apperr.New(422, "unreadable", "The file could not be read.")
	}
	return s.redact(doc), nil
}
