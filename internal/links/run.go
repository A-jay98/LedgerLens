package links

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
)

const pageSize = 5000

// Run is the links step of the after-import pipeline. It looks at the whole
// household: it proposes links, makes the unmistakable ones, drops proposals
// that no longer hold and lets every live link set its transactions' kind,
// and for a refund its category and person. It is idempotent, never proposes a
// rejected pair again and never overwrites what the user set.
func (s *Service) Run(ctx context.Context, household uuid.UUID) error {
	var made counts
	var suggested int
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, household); err != nil {
			return err
		}
		q := dbq.New(tx)
		txns, err := loadTxns(ctx, q, household)
		if err != nil {
			return err
		}
		rows, err := q.ListHouseholdLinks(ctx, household)
		if err != nil {
			return err
		}
		existing := make([]Existing, len(rows))
		for i, r := range rows {
			existing[i] = Existing{ID: r.ID, From: r.FromTxn, To: r.ToTxn, Kind: r.Kind, Status: r.Status}
		}
		desired := Match(txns, existing)

		type pairKey struct {
			from, to uuid.UUID
			kind     string
		}
		want := make(map[pairKey]Pair, len(desired))
		for _, p := range desired {
			want[pairKey{p.From, p.To, p.Kind}] = p
		}
		var stale []uuid.UUID
		for _, e := range existing {
			if e.Status == StatusSuggested {
				if _, ok := want[pairKey{e.From, e.To, e.Kind}]; !ok {
					stale = append(stale, e.ID)
				}
			}
		}
		if len(stale) > 0 {
			if _, err := q.DeleteSuggestedLinks(ctx, dbq.DeleteSuggestedLinksParams{HouseholdID: household, Ids: stale}); err != nil {
				return err
			}
		}
		// A pair that exists with another kind (a suggestion that changed
		// from transfer to card payment) was dropped above; the key differs.
		have := map[unordered]string{}
		for _, e := range existing {
			if e.Status != StatusSuggested || !slicesContains(stale, e.ID) {
				have[key(e.From, e.To)] = e.Status
			}
		}
		live := make([]Existing, 0, len(existing)+len(desired))
		for _, e := range existing {
			if e.Status == StatusAuto || e.Status == StatusConfirmed {
				live = append(live, e)
			}
		}
		for _, p := range desired {
			st, there := have[key(p.From, p.To)]
			if there && (st != StatusSuggested || p.Status != StatusAuto) {
				continue
			}
			if err := q.UpsertLink(ctx, dbq.UpsertLinkParams{
				ID: uuid.New(), HouseholdID: household, FromTxn: p.From, ToTxn: p.To, Kind: p.Kind, Status: p.Status,
			}); err != nil {
				return err
			}
			if p.Status == StatusAuto {
				made.add(p.Kind)
				live = append(live, Existing{From: p.From, To: p.To, Kind: p.Kind, Status: StatusAuto})
			} else {
				suggested++
			}
		}
		if err := applyLive(ctx, q, household, live); err != nil {
			return err
		}
		if made.total() == 0 {
			return nil
		}
		return audit.Record(ctx, tx, "link.auto", audit.HouseholdTarget(household), nil, map[string]any{
			"transfers": made.transfer, "card_payments": made.card, "refunds": made.refund,
		})
	})
	if err != nil {
		return err
	}
	slog.InfoContext(ctx, "links: pass done", "household", household,
		"auto", made.total(), "suggested_new", suggested)
	return nil
}

type counts struct{ transfer, card, refund int }

func (c *counts) add(kind string) {
	switch kind {
	case KindTransfer:
		c.transfer++
	case KindCardPayment:
		c.card++
	default:
		c.refund++
	}
}

func (c counts) total() int { return c.transfer + c.card + c.refund }

func slicesContains(ids []uuid.UUID, id uuid.UUID) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

func lock(ctx context.Context, tx pgx.Tx, household uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "links:"+household.String())
	return err
}

func loadTxns(ctx context.Context, q *dbq.Queries, household uuid.UUID) ([]Txn, error) {
	var out []Txn
	after := uuid.Nil
	for {
		rows, err := q.ListLinkTxns(ctx, dbq.ListLinkTxnsParams{HouseholdID: household, After: after, PageSize: pageSize})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			out = append(out, Txn{
				ID: r.ID, Account: r.AccountID, AccountKind: r.AccountKind, Merchant: r.MerchantID,
				Day: r.PostedOn.Time, Amount: r.AmountCents, Kind: r.Kind, KindSource: r.KindSource, Split: r.Split,
			})
		}
		if len(rows) < pageSize {
			return out, nil
		}
		after = rows[len(rows)-1].ID
	}
}

// applyLive makes every transaction of a live link agree with it. Without
// force a kind or category the user set stays as it is.
func applyLive(ctx context.Context, q *dbq.Queries, household uuid.UUID, live []Existing) error {
	moves := map[string][]uuid.UUID{}
	for _, l := range live {
		if l.Kind == KindRefund {
			if _, err := q.ApplyRefund(ctx, dbq.ApplyRefundParams{HouseholdID: household, RefundID: l.From, PurchaseID: l.To}); err != nil {
				return err
			}
			continue
		}
		moves[l.Kind] = append(moves[l.Kind], l.From, l.To)
	}
	for kind, ids := range moves {
		if _, err := q.ApplyMoveKind(ctx, dbq.ApplyMoveKindParams{HouseholdID: household, Kind: kind, Ids: ids}); err != nil {
			return err
		}
	}
	return nil
}
