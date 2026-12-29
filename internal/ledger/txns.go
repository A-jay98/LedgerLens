package ledger

// The transactions area: listing, one transaction, the user's corrections and
// the CSV export. The cascade that fills these fields in lives in
// internal/categorise; here a field the user sets is stamped source "user",
// which nothing automatic overrides.

import (
	"context"
	"encoding/base64"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
)

const (
	defaultTxnLimit = 50
	maxTxnLimit     = 200
	exportPageSize  = 1000
	maxNoteLen      = 500
)

// TxnFilter selects transactions. Zero fields do not constrain.
type TxnFilter struct {
	Month         string // YYYY-MM
	From, To      *time.Time
	Q             string
	AccountID     *uuid.UUID
	CategoryID    *uuid.UUID // includes its descendants; splits count
	PersonID      *uuid.UUID
	MerchantID    *uuid.UUID
	Kind          string
	Review        *bool
	Auto          *bool // true: only categories filed automatically and not yet confirmed
	Uncategorised *bool
}

// Split is one part of a split transaction.
type Split struct {
	ID          uuid.UUID
	AmountCents int64
	CategoryID  *uuid.UUID
	PersonID    *uuid.UUID
	Shared      bool
	Label       string
	Source      string
}

// TxnLink is the other half of a link, seen from one transaction.
type TxnLink struct {
	ID          uuid.UUID
	Kind        string
	Status      string
	TxnID       uuid.UUID
	AmountCents int64
	PostedOn    time.Time
	AccountID   uuid.UUID
	Description string
}

// Txn is a transaction as the API shows it. Amounts are in the household's
// sign: money out is negative.
type Txn struct {
	ID                  uuid.UUID
	AccountID           uuid.UUID
	ImportID            uuid.UUID
	PostedOn            time.Time
	TxnOn               *time.Time
	AmountCents         int64
	Description         string
	MerchantID          uuid.UUID
	Merchant            string
	Kind                string
	CategoryID          *uuid.UUID
	CategorySource      string
	PersonID            *uuid.UUID
	PersonSource        string
	Shared              bool   // counts for the whole household, split equally
	PersonShare         *int64 // with a person filter: that person's part of AmountCents
	Review              string
	SuggestedCategoryID *uuid.UUID
	SuggestedConfidence *float32
	Note                string
	Splits              []Split
	Links               []TxnLink
}

// TxnPage is one page of a listing.
type TxnPage struct {
	Txns       []Txn
	NextCursor string
	Count      int   // all matches, not only this page
	SumCents   int64 // their amounts
}

// ListTxns returns a page of transactions, newest first, keyset-paginated on
// (posted_on, id).
func (s *Service) ListTxns(ctx context.Context, f TxnFilter, cursor string, limit int) (TxnPage, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return TxnPage{}, err
	}
	if limit <= 0 {
		limit = defaultTxnLimit
	}
	limit = min(limit, maxTxnLimit)
	q := s.setupQueries()
	flt, err := s.resolveFilter(ctx, q, sc.household, f)
	if err != nil {
		return TxnPage{}, err
	}
	cur, err := parseCursor(cursor)
	if err != nil {
		return TxnPage{}, err
	}
	rows, err := q.ListTxns(ctx, flt.list(sc.household, cur, int32(limit+1))) //nolint:gosec // limit is at most 201
	if err != nil {
		return TxnPage{}, err
	}
	out := TxnPage{}
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		out.NextCursor = encodeCursor(last.PostedOn.Time, last.ID)
	}
	if out.Txns, err = s.hydrate(ctx, q, sc.household, rows); err != nil {
		return TxnPage{}, err
	}
	total, err := q.CountTxns(ctx, flt.count(sc.household))
	if err != nil {
		return TxnPage{}, err
	}
	out.Count, out.SumCents = int(total.Matches), total.SumCents
	return out, nil
}

// GetTxn returns one transaction of the household.
func (s *Service) GetTxn(ctx context.Context, id uuid.UUID) (Txn, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return Txn{}, err
	}
	return s.oneTxn(ctx, s.setupQueries(), sc.household, id)
}

func (s *Service) oneTxn(ctx context.Context, q *dbq.Queries, household, id uuid.UUID) (Txn, error) {
	rows, err := q.ListTxns(ctx, dbq.ListTxnsParams{HouseholdID: household, Ids: []uuid.UUID{id}, PageSize: 1})
	if err != nil {
		return Txn{}, err
	}
	if len(rows) == 0 {
		return Txn{}, apperr.NotFound()
	}
	txns, err := s.hydrate(ctx, q, household, rows)
	if err != nil {
		return Txn{}, err
	}
	return txns[0], nil
}

// hydrate adds splits and links to listed rows.
func (s *Service) hydrate(ctx context.Context, q *dbq.Queries, household uuid.UUID, rows []dbq.ListTxnsRow) ([]Txn, error) {
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	splits, err := q.ListTxnSplits(ctx, dbq.ListTxnSplitsParams{HouseholdID: household, TxnIds: ids})
	if err != nil {
		return nil, err
	}
	links, err := q.ListTxnLinks(ctx, dbq.ListTxnLinksParams{HouseholdID: household, TxnIds: ids})
	if err != nil {
		return nil, err
	}
	splitsBy := map[uuid.UUID][]Split{}
	for _, p := range splits {
		splitsBy[p.TxnID] = append(splitsBy[p.TxnID], Split{
			ID: p.ID, AmountCents: p.AmountCents, CategoryID: p.CategoryID, PersonID: personUnlessShared(p.PersonID, p.Shared), Shared: p.Shared, Label: p.Label, Source: p.Source,
		})
	}
	linksBy := map[uuid.UUID][]TxnLink{}
	for _, l := range links {
		linksBy[l.SelfID] = append(linksBy[l.SelfID], TxnLink{
			ID: l.ID, Kind: l.Kind, Status: l.Status, TxnID: l.TxnID, AmountCents: l.AmountCents,
			PostedOn: l.PostedOn.Time, AccountID: l.AccountID, Description: l.Description,
		})
	}
	out := make([]Txn, len(rows))
	for i, r := range rows {
		t := Txn{
			ID: r.ID, AccountID: r.AccountID, ImportID: r.ImportID, PostedOn: r.PostedOn.Time, AmountCents: r.AmountCents,
			Description: r.Description, MerchantID: r.MerchantID, Merchant: r.Merchant, Kind: r.Kind,
			CategoryID: r.CategoryID, CategorySource: deref(r.CategorySource), PersonID: personUnlessShared(r.PersonID, r.Shared),
			PersonSource: deref(r.PersonSource), Shared: r.Shared, Review: deref(r.Review), Note: r.Note,
			Splits: nonNil(splitsBy[r.ID]), Links: nonNil(linksBy[r.ID]),
		}
		if r.TxnOn.Valid {
			d := r.TxnOn.Time
			t.TxnOn = &d
		}
		if r.HasPersonShare {
			share := r.PersonShareCents
			t.PersonShare = &share
		}
		moves := r.Kind == "transfer" || r.Kind == "card_payment"
		if r.SuggestedCategoryID != nil && !moves && t.CategorySource != "user" {
			t.SuggestedCategoryID, t.SuggestedConfidence = r.SuggestedCategoryID, r.SuggestedConfidence
		}
		out[i] = t
	}
	return out, nil
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// filter is a TxnFilter with its references resolved and checked.
type filter struct {
	from, to      pgtype.Date
	q             *string
	account       *uuid.UUID
	merchant      *uuid.UUID
	kind          *string
	review        *bool
	auto          *bool
	categories    []uuid.UUID
	person        *uuid.UUID
	uncategorised *bool
}

func (s *Service) resolveFilter(ctx context.Context, q *dbq.Queries, household uuid.UUID, f TxnFilter) (filter, error) {
	out := filter{account: f.AccountID, merchant: f.MerchantID, person: f.PersonID, review: f.Review, auto: f.Auto, uncategorised: f.Uncategorised}
	from, to := f.From, f.To
	if f.Month != "" {
		m, err := time.Parse("2006-01", f.Month)
		if err != nil {
			return out, apperr.Invalid("month must be YYYY-MM")
		}
		end := m.AddDate(0, 1, -1)
		if from == nil || from.Before(m) {
			from = &m
		}
		if to == nil || to.After(end) {
			to = &end
		}
	}
	if from != nil {
		out.from = pgtype.Date{Time: *from, Valid: true}
	}
	if to != nil {
		out.to = pgtype.Date{Time: *to, Valid: true}
	}
	if t := strings.TrimSpace(f.Q); t != "" {
		if utf8.RuneCountInString(t) > 100 {
			return out, apperr.Invalid("q is too long")
		}
		out.q = &t
	}
	if f.Kind != "" {
		if !slices.Contains(txnKinds, f.Kind) {
			return out, apperr.Invalid("kind is not a transaction kind")
		}
		out.kind = &f.Kind
	}
	if f.CategoryID != nil {
		cats, err := loadCategories(ctx, q, household)
		if err != nil {
			return out, err
		}
		if !slices.ContainsFunc(cats, func(c Category) bool { return c.ID == *f.CategoryID }) {
			return out, apperr.Invalid("categoryId is not a category in this household")
		}
		out.categories = subtree(cats, *f.CategoryID)
	}
	return out, nil
}

// subtree is the category and everything under it, archived children too.
func subtree(cats []Category, root uuid.UUID) []uuid.UUID {
	ids := []uuid.UUID{root}
	for i := 0; i < len(ids); i++ {
		for _, c := range cats {
			if c.ParentID != nil && *c.ParentID == ids[i] && !slices.Contains(ids, c.ID) {
				ids = append(ids, c.ID)
			}
		}
	}
	return ids
}

type cursor struct {
	date pgtype.Date
	id   *uuid.UUID
}

func (f filter) list(household uuid.UUID, cur cursor, size int32) dbq.ListTxnsParams {
	p := dbq.ListTxnsParams{
		HouseholdID: household, FromDate: f.from, ToDate: f.to, Q: f.q, AccountID: f.account,
		MerchantID: f.merchant, Kind: f.kind, Review: f.review, Auto: f.auto, CategoryIds: f.categories,
		PersonID: f.person, Uncategorised: f.uncategorised, PageSize: size,
		CursorDate: cur.date, CursorID: cur.id,
	}
	return p
}

func (f filter) count(household uuid.UUID) dbq.CountTxnsParams {
	return dbq.CountTxnsParams{
		HouseholdID: household, FromDate: f.from, ToDate: f.to, Q: f.q, AccountID: f.account,
		MerchantID: f.merchant, Kind: f.kind, Review: f.review, Auto: f.auto, CategoryIds: f.categories,
		PersonID: f.person, Uncategorised: f.uncategorised,
	}
}

func encodeCursor(posted time.Time, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(posted.Format(time.DateOnly) + "|" + id.String()))
}

func parseCursor(s string) (cursor, error) {
	if s == "" {
		return cursor{}, nil
	}
	bad := apperr.Invalid("cursor is not valid")
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return cursor{}, bad
	}
	day, idText, ok := strings.Cut(string(raw), "|")
	if !ok {
		return cursor{}, bad
	}
	d, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return cursor{}, bad
	}
	id, err := uuid.Parse(idText)
	if err != nil {
		return cursor{}, bad
	}
	return cursor{date: pgtype.Date{Time: d, Valid: true}, id: &id}, nil
}

// personUnlessShared hides a person on a shared row: the previous release can leave one there
// after a rollback, and shared wins.
func personUnlessShared(p *uuid.UUID, shared bool) *uuid.UUID {
	if shared {
		return nil
	}
	return p
}

// TxnPatch is the user's correction of one transaction. Nil fields stay as
// they are; those set become the user's choice. Rule* also remember the choice
// for the merchant.
type TxnPatch struct {
	CategoryID *uuid.UUID
	PersonID   *uuid.UUID
	Shared     bool // count it for everyone; excludes PersonID
	Kind       *string
	Note       *string

	RuleCategory, RulePerson, RuleKind bool
}

// UpdateTxn records the user's choice. It clears the Review reason for good:
// categorising never puts the transaction back. With a Rule flag it also
// creates or replaces the merchant's user rule and asks for a pipeline pass,
// so the merchant's other transactions follow.
func (s *Service) UpdateTxn(ctx context.Context, id uuid.UUID, p TxnPatch) (Txn, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return Txn{}, err
	}
	if p.Note != nil {
		if utf8.RuneCountInString(*p.Note) > maxNoteLen {
			return Txn{}, apperr.Invalid("note is too long")
		}
		if n := strings.TrimSpace(*p.Note); n != *p.Note {
			p.Note = &n
		}
	}
	if p.Kind != nil && !slices.Contains(txnKinds, *p.Kind) {
		return Txn{}, apperr.Invalid("kind is not a transaction kind")
	}
	if p.Shared && p.PersonID != nil {
		return Txn{}, apperr.Invalid("choose a person or shared, not both")
	}
	err = s.inSetupTx(ctx, sc.household, "category", func(q *dbq.Queries, tx pgx.Tx) error {
		cur, err := q.LockTxn(ctx, dbq.LockTxnParams{ID: id, HouseholdID: sc.household})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound()
			}
			return err
		}
		kind := cur.Kind
		if p.Kind != nil {
			kind = *p.Kind
		}
		moves := kind == "transfer" || kind == "card_payment"
		if moves && p.CategoryID != nil {
			return apperr.Invalid("a transfer or card payment has no category")
		}
		if err := s.checkRefs(ctx, q, sc.household, p.CategoryID, p.PersonID); err != nil {
			return err
		}
		category := cur.CategoryID
		if p.CategoryID != nil {
			category = p.CategoryID
		}
		person, shared := personUnlessShared(cur.PersonID, cur.Shared), cur.Shared
		switch {
		case p.PersonID != nil:
			person, shared = p.PersonID, false
		case p.Shared:
			person, shared = nil, true
		}
		if (p.RuleCategory && (category == nil || moves)) || (p.RulePerson && person == nil && !shared) {
			return apperr.Invalid("there is nothing to remember: set the category or person first")
		}
		if err := q.UpdateTxnUser(ctx, dbq.UpdateTxnUserParams{
			ID: id, HouseholdID: sc.household, Kind: p.Kind, CategoryID: p.CategoryID, PersonID: p.PersonID, Shared: ptrIfTrue(p.Shared), Note: p.Note,
		}); err != nil {
			return err
		}
		if p.CategoryID != nil {
			// The person chose the category: an estimate no longer stands for this charge.
			if err := q.DeleteEstimateSplits(ctx, dbq.DeleteEstimateSplitsParams{ID: id, HouseholdID: sc.household}); err != nil {
				return err
			}
		}
		if p.Kind != nil && moves {
			if err := q.ReleaseOrderMatches(ctx, dbq.ReleaseOrderMatchesParams{TxnID: id, HouseholdID: sc.household}); err != nil {
				return err
			}
			if err := q.DeleteTxnSplits(ctx, dbq.DeleteTxnSplitsParams{ID: id, HouseholdID: sc.household}); err != nil {
				return err
			}
			if err := q.ClearTxnCategory(ctx, dbq.ClearTxnCategoryParams{ID: id, HouseholdID: sc.household}); err != nil {
				return err
			}
		}
		after := map[string]any{"noteChanged": p.Note != nil}
		if p.Kind != nil {
			after["kind"] = *p.Kind
		}
		if p.CategoryID != nil {
			after["categoryId"] = *p.CategoryID
		}
		if p.PersonID != nil {
			after["personId"] = *p.PersonID
		}
		if p.Shared {
			after["shared"] = true
		}
		if err := audit.Record(ctx, tx, "txn.update", auditTarget("txn", id),
			map[string]any{"kind": cur.Kind, "categoryId": cur.CategoryID, "personId": cur.PersonID, "shared": cur.Shared}, after); err != nil {
			return err
		}
		if !p.RuleCategory && !p.RulePerson && !p.RuleKind {
			return nil
		}
		var rc, rp *uuid.UUID
		var rs bool
		var rk string
		if p.RuleCategory {
			rc = category
		}
		if p.RulePerson {
			rp, rs = person, shared
		}
		if p.RuleKind {
			rk = kind
		}
		if err := s.rememberMerchant(ctx, q, tx, sc.household, cur.MerchantKey, rc, rp, rs, rk); err != nil {
			return err
		}
		return s.applyToPast(ctx, tx, sc.household, true)
	})
	if err != nil {
		return Txn{}, err
	}
	return s.oneTxn(ctx, s.setupQueries(), sc.household, id)
}

// checkRefs verifies a category (not archived) and a person belong to the
// household.
func (s *Service) checkRefs(ctx context.Context, q *dbq.Queries, household uuid.UUID, category, person *uuid.UUID) error {
	if category != nil {
		cats, err := loadCategories(ctx, q, household)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(cats, func(c Category) bool { return c.ID == *category })
		if i < 0 {
			return apperr.Invalid("categoryId is not a category in this household")
		}
		if cats[i].Archived {
			return apperr.Invalid("categoryId is archived")
		}
	}
	if person != nil {
		ok, err := personsInHousehold(ctx, q, household, []uuid.UUID{*person})
		if err != nil {
			return err
		}
		if !ok {
			return apperr.Invalid("personId is not a person in this household")
		}
	}
	return nil
}

// rememberMerchant creates or replaces the merchant's plain user rule (the one
// with no account, direction or amount limit). The fields given are set; what
// the rule already decided and is not mentioned stays.
func (s *Service) rememberMerchant(ctx context.Context, q *dbq.Queries, tx pgx.Tx, household uuid.UUID, merchantKey string,
	category, person *uuid.UUID, shared bool, kind string,
) error {
	existing, err := q.FindMerchantUserRule(ctx, dbq.FindMerchantUserRuleParams{HouseholdID: household, Pattern: merchantKey})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		id := uuid.Must(uuid.NewV7())
		if err := q.InsertHouseholdRule(ctx, dbq.InsertHouseholdRuleParams{
			ID: id, HouseholdID: household, Source: SourceUser, Priority: defaultRulePriority,
			MatchType: MatchMerchant, Pattern: merchantKey, SetCategoryID: category, SetPersonID: person, SetShared: shared,
			SetKind: ptrIfSet(kind), CreatedBy: actor(ctx),
		}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, "rule.create", auditTarget("rule", id), nil,
			map[string]any{"matchType": MatchMerchant, "category": category, "person": person, "shared": shared, "kind": kind, "from": "transaction"})
	case err != nil:
		return err
	}
	if category == nil {
		category = existing.SetCategoryID
	}
	switch {
	case person != nil:
		shared = false
	case shared:
	default: // the rule keeps what it already says about people
		person, shared = personUnlessShared(existing.SetPersonID, existing.SetShared), existing.SetShared
	}
	if kind == "" {
		kind = deref(existing.SetKind)
	}
	if err := q.SetMerchantRuleFields(ctx, dbq.SetMerchantRuleFieldsParams{
		ID: existing.ID, HouseholdID: household, SetCategoryID: category, SetPersonID: person, SetShared: shared, SetKind: ptrIfSet(kind),
	}); err != nil {
		return err
	}
	return audit.Record(ctx, tx, "rule.update", auditTarget("rule", existing.ID),
		map[string]any{"category": existing.SetCategoryID, "person": existing.SetPersonID, "shared": existing.SetShared, "kind": deref(existing.SetKind)},
		map[string]any{"category": category, "person": person, "shared": shared, "kind": kind, "from": "transaction"})
}

// ExportTxnsCSV validates the filter and returns a function that writes every
// transaction it matches, newest first, in pages so a large export never sits
// in memory. Cells of text columns that a spreadsheet would read as a formula
// (leading = + - @) are prefixed with '. Validation fails here, before any
// output exists.
func (s *Service) ExportTxnsCSV(ctx context.Context, f TxnFilter) (func(io.Writer) error, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return nil, err
	}
	q := s.setupQueries()
	flt, err := s.resolveFilter(ctx, q, sc.household, f)
	if err != nil {
		return nil, err
	}
	return func(w io.Writer) error {
		names, err := s.exportNames(ctx, q, sc.household)
		if err != nil {
			return err
		}
		cw := csv.NewWriter(w)
		if err := cw.Write([]string{"date", "account", "merchant", "description", "amount", "kind", "category", "person", "review", "note"}); err != nil {
			return err
		}
		var cur cursor
		for {
			rows, err := q.ListTxns(ctx, flt.list(sc.household, cur, exportPageSize))
			if err != nil {
				return err
			}
			txns, err := s.hydrate(ctx, q, sc.household, rows)
			if err != nil {
				return err
			}
			for _, t := range txns {
				if err := cw.Write(names.row(t)); err != nil {
					return err
				}
			}
			if len(rows) < exportPageSize {
				break
			}
			last := rows[len(rows)-1]
			id := last.ID
			cur = cursor{date: last.PostedOn, id: &id}
			cw.Flush()
			if err := cw.Error(); err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		cw.Flush()
		return cw.Error()
	}, nil
}

type exportNames struct {
	accounts, persons, categories map[uuid.UUID]string
}

func (s *Service) exportNames(ctx context.Context, q *dbq.Queries, household uuid.UUID) (exportNames, error) {
	n := exportNames{accounts: map[uuid.UUID]string{}, persons: map[uuid.UUID]string{}, categories: map[uuid.UUID]string{}}
	accs, err := q.ListHouseholdAccounts(ctx, household)
	if err != nil {
		return n, err
	}
	for _, a := range accs {
		n.accounts[a.ID] = a.Name
	}
	ps, err := q.ListHouseholdPersons(ctx, household)
	if err != nil {
		return n, err
	}
	for _, p := range ps {
		n.persons[p.ID] = p.DisplayName
	}
	cats, err := loadCategories(ctx, q, household)
	if err != nil {
		return n, err
	}
	byID := make(map[uuid.UUID]Category, len(cats))
	for _, c := range cats {
		byID[c.ID] = c
	}
	for _, c := range cats {
		name := c.Name
		if c.ParentID != nil {
			if p, ok := byID[*c.ParentID]; ok {
				name = p.Name + " > " + c.Name
			}
		}
		n.categories[c.ID] = name
	}
	return n, nil
}

func (n exportNames) row(t Txn) []string {
	category, person := "", ""
	if t.CategoryID != nil {
		category = n.categories[*t.CategoryID]
	}
	if t.PersonID != nil {
		person = n.persons[*t.PersonID]
	}
	if t.Shared {
		person = "Shared"
	}
	if len(t.Splits) > 0 {
		category, person = "Split", "Split"
	}
	return []string{
		t.PostedOn.Format(time.DateOnly), csvText(n.accounts[t.AccountID]), csvText(t.Merchant), csvText(t.Description),
		cents(t.AmountCents), t.Kind, csvText(category), csvText(person), t.Review, csvText(t.Note),
	}
}

// csvText defuses spreadsheet formulas in a free-text cell.
func csvText(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// cents formats an amount as plain decimal dollars: -1234 → -12.34.
func cents(v int64) string {
	sign, abs := "", v
	if v < 0 {
		sign, abs = "-", -v
	}
	return fmt.Sprintf("%s%d.%02d", sign, abs/100, abs%100)
}
