package imports

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/ledger"
	"github.com/a-jay98/ledgerlens/internal/pipeline"
)

// forceRequest asks finalise to commit an unbalanced import.
type forceRequest struct {
	By     uuid.UUID
	Reason string
}

// finalise is the only place that writes the ledger. In one transaction, under
// the account's advisory lock, it re-reads the staged lines and checks
//
//	opening + sum(lines) = closing   (the gate, to the cent)
//	no overlap with a committed import that would add lines
//
// and then inserts the transactions, skipping fingerprints the household
// already has. Anything else leaves the ledger untouched and records why on
// the import.
func (s *Service) finalise(ctx context.Context, hh, id uuid.UUID, force *forceRequest) error {
	return s.inTx(ctx, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		imp, err := q.LockImport(ctx, dbq.LockImportParams{HouseholdID: hh, ID: id})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound()
			}
			return err
		}
		switch {
		case force != nil && imp.Status != StatusUnbalanced:
			return apperr.Conflict("Only an unbalanced import can be forced.")
		case force == nil && imp.Status != StatusQueued:
			return nil // a discard, a retry or another job got here first
		}
		if imp.AccountID == nil || imp.OpeningCents == nil || imp.ClosingCents == nil || !imp.PeriodStart.Valid || !imp.PeriodEnd.Valid {
			return errors.New("imports: finalise called before the import was prepared")
		}
		if force != nil {
			if err := q.SetImportForced(ctx, dbq.SetImportForcedParams{ID: id, ForcedBy: &force.By, ForcedReason: &force.Reason}); err != nil {
				return err
			}
			imp.ForcedReason = &force.Reason
		}
		acc, err := q.GetAccountForImport(ctx, dbq.GetAccountForImportParams{HouseholdID: hh, ID: *imp.AccountID})
		if err != nil {
			return err // the account row is gone: infrastructure-level surprise, retry
		}
		if acc.ArchivedAt != nil {
			return s.hold(ctx, q, id, StatusNeedsInput, ProblemAccountUnknown, "The account is archived. Choose another.")
		}
		// Serialise with every other commit to this account, then judge.
		if err := q.LockAccount(ctx, acc.ID.String()); err != nil {
			return err
		}
		lines, err := q.ListImportLines(ctx, id)
		if err != nil {
			return err
		}
		var sum int64
		for _, l := range lines {
			sum += l.AmountCents
		}
		opening, closing := *imp.OpeningCents, *imp.ClosingCents
		forced := imp.ForcedReason != nil
		diff := opening + sum - closing
		if !forced && diff != 0 {
			if err := q.SetImportBalances(ctx, dbq.SetImportBalancesParams{
				ID: id, OpeningCents: imp.OpeningCents, ClosingCents: imp.ClosingCents, BalanceSource: imp.BalanceSource, LinesCents: &sum,
				Gap: imp.Gap,
			}); err != nil {
				return err
			}
			return s.hold(ctx, q, id, StatusUnbalanced, ProblemUnbalanced, "The lines do not add up to the closing balance.")
		}

		fps, keys, displays := fingerprints(acc.ID, lines)
		existing, err := q.ExistingFingerprints(ctx, dbq.ExistingFingerprintsParams{HouseholdID: hh, Fingerprints: fps})
		if err != nil {
			return err
		}
		have := make(map[string]bool, len(existing))
		for _, e := range existing {
			have[e.Fingerprint] = true
		}
		fresh := 0
		for _, fp := range fps {
			if !have[fp] {
				fresh++
			}
		}
		skipped := len(fps) - fresh

		if fresh > 0 && !imp.AllowOverlap {
			others, err := q.ListCommittedPeriods(ctx, dbq.ListCommittedPeriodsParams{HouseholdID: hh, AccountID: &acc.ID, ExcludeID: id})
			if err != nil {
				return err
			}
			for _, o := range others {
				days := periodOverlapDays(imp.PeriodStart.Time, imp.PeriodEnd.Time, o.PeriodStart.Time, o.PeriodEnd.Time)
				// A shared boundary day is normal, unless lines are being
				// skipped as already present: then a genuine repeat of one
				// of them could be skipped with them, so a person decides.
				if days > 1 || (days == 1 && skipped > 0) {
					return s.hold(ctx, q, id, StatusNeedsInput, ProblemOverlap,
						"The period overlaps an earlier import. Confirm to add only the lines not already there.")
				}
			}
		}

		inserted, err := s.insertTxns(ctx, q, hh, acc.ID, id, lines, fps, keys, displays)
		if err != nil {
			return err
		}
		if err := q.MarkImportCommitted(ctx, dbq.MarkImportCommittedParams{ID: id, LinesCents: &sum, CommittedAt: ptr(s.now())}); err != nil {
			return err
		}
		if imp.ParserID != "" {
			if err := q.SetAccountParser(ctx, dbq.SetAccountParserParams{HouseholdID: hh, ID: acc.ID, ParserID: imp.ParserID}); err != nil {
				return err
			}
		}
		after := map[string]any{"account_id": acc.ID, "lines": len(lines), "new": inserted, "forced": forced}
		action := "import.commit"
		if force != nil {
			action = "import.force"
			after["difference_cents"] = diff
			after["reason"] = force.Reason
		}
		if err := audit.Record(ctx, tx, action, audit.Target{Type: "import", ID: id.String()}, nil, after); err != nil {
			return err
		}
		if inserted > 0 && s.jobs != nil {
			// Inside the transaction: the pass exists only if the rows do.
			return pipeline.EnqueueTx(ctx, s.jobs, tx, hh)
		}
		return nil
	})
}

func ptr[T any](v T) *T { return &v }

// fingerprints names every staged line: SHA-256 over the account, posting
// date, amount, normalised merchant and the line's ordinal among identical
// lines in the file. Two identical purchases on one day are two lines, and the
// same statement read from a second file yields the same names.
func fingerprints(account uuid.UUID, lines []dbq.ListImportLinesRow) (fps, keys, displays []string) {
	type id struct {
		posted time.Time
		amount int64
		key    string
	}
	seen := map[id]int{}
	for _, l := range lines {
		key, display := ledger.NormaliseMerchant(l.Description)
		k := id{l.PostedOn.Time, l.AmountCents, key}
		seen[k]++
		fps = append(fps, fingerprint(account, l.PostedOn.Time, l.AmountCents, key, seen[k]))
		keys = append(keys, key)
		displays = append(displays, display)
	}
	return fps, keys, displays
}

func fingerprint(account uuid.UUID, posted time.Time, amount int64, key string, nth int) string {
	h := sha256.New()
	// Length-prefixed fields: no value can bleed into its neighbour.
	field := func(b []byte) {
		var n [4]byte
		binary.BigEndian.PutUint32(n[:], uint32(len(b))) //nolint:gosec // fields are a few dozen bytes
		h.Write(n[:])
		h.Write(b)
	}
	field(account[:])
	field([]byte(posted.Format("2006-01-02")))
	field([]byte(fmt.Sprint(amount)))
	field([]byte(key))
	field([]byte(fmt.Sprint(nth)))
	return hex.EncodeToString(h.Sum(nil))
}

// insertTxns upserts the merchants and inserts the lines that are new.
func (s *Service) insertTxns(ctx context.Context, q *dbq.Queries, hh, account, importID uuid.UUID,
	lines []dbq.ListImportLinesRow, fps, keys, displays []string,
) (int, error) {
	// One merchant per distinct key.
	// Sorted by key: two commits sharing merchants lock them in one order.
	first := map[string]string{}
	for i, k := range keys {
		if _, ok := first[k]; !ok {
			first[k] = displays[i]
		}
	}
	// Held to commit: a merge cannot fold a merchant between the alias lookup and the insert.
	if err := q.PlaceHouseholdLock(ctx, hh); err != nil {
		return 0, err
	}
	// A descriptor the user grouped into another place keeps pointing there.
	aliased, err := q.PlaceAliases(ctx, dbq.PlaceAliasesParams{HouseholdID: hh, Keys: slices.Collect(maps.Keys(first))})
	if err != nil {
		return 0, err
	}
	byKey := make(map[string]uuid.UUID, len(first))
	for _, a := range aliased {
		byKey[a.Key] = a.MerchantID
		delete(first, a.Key)
	}
	var mk, md []string
	var mid []uuid.UUID
	for _, k := range slices.Sorted(maps.Keys(first)) {
		mk, md, mid = append(mk, k), append(md, first[k]), append(mid, newID())
	}
	var merchants []dbq.UpsertMerchantsRow
	if len(mk) > 0 {
		merchants, err = q.UpsertMerchants(ctx, dbq.UpsertMerchantsParams{HouseholdID: hh, Ids: mid, Keys: mk, DisplayNames: md})
		if err != nil {
			return 0, err
		}
	}
	for _, m := range merchants {
		byKey[m.Key] = m.ID
	}

	p := dbq.InsertTxnsParams{HouseholdID: hh, AccountID: account, ImportID: importID}
	creditCard, err := s.isCredit(ctx, q, hh, account)
	if err != nil {
		return 0, err
	}
	for i, l := range lines {
		mID, ok := byKey[keys[i]]
		if !ok {
			return 0, errors.New("imports: merchant missing after upsert")
		}
		kind, source := initialKind(l, creditCard)
		p.Ids = append(p.Ids, newID())
		p.Fingerprints = append(p.Fingerprints, fps[i])
		p.PostedOn = append(p.PostedOn, l.PostedOn)
		p.TxnOn = append(p.TxnOn, l.TxnOn)
		p.Amounts = append(p.Amounts, l.AmountCents)
		p.Descriptions = append(p.Descriptions, l.Description)
		p.MerchantIds = append(p.MerchantIds, mID)
		p.Kinds = append(p.Kinds, kind)
		p.KindSources = append(p.KindSources, source)
		p.CategoryHints = append(p.CategoryHints, l.CategoryHint)
	}
	if len(p.Ids) == 0 {
		return 0, nil
	}
	added, err := q.InsertTxns(ctx, p)
	if err != nil {
		return 0, err
	}
	return len(added), nil
}

func (s *Service) isCredit(ctx context.Context, q *dbq.Queries, hh, account uuid.UUID) (bool, error) {
	a, err := q.GetAccountForImport(ctx, dbq.GetAccountForImportParams{HouseholdID: hh, ID: account})
	return a.Kind == "credit", err
}

// initialKind is the kind a line starts with: the statement's hint, else out =
// spend and in = refund on a card / income elsewhere. Categorising refines it.
func initialKind(l dbq.ListImportLinesRow, creditCard bool) (kind, source string) {
	if l.KindHint != nil && validKind(*l.KindHint) {
		return *l.KindHint, "statement"
	}
	switch {
	case l.AmountCents <= 0:
		return "spend", "default"
	case creditCard:
		return "refund", "default"
	}
	return "income", "default"
}
