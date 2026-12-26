package ledger

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/pipeline"
)

// Transaction kinds a rule may set.
var txnKinds = []string{"spend", "income", "transfer", "card_payment", "refund", "fee", "interest"}

// defaultRulePriority is what every rule gets today; priority exists so the
// LLM or an advanced editor can order rules inside a source later.
const defaultRulePriority = 100

// previewScanLimit bounds how many of the newest transactions a preview reads.
const previewScanLimit = 50_000

// previewSampleSize is how many matching transactions a preview returns.
const previewSampleSize = 10

// StoredRule is a rule with what the list shows beside it.
type StoredRule struct {
	Rule
	Hits      int
	CreatedAt time.Time
}

// RuleInput is what creating, replacing or previewing a rule takes.
type RuleInput struct {
	MatchType   string
	Pattern     string
	AccountID   *uuid.UUID
	Direction   string
	MinAbsCents *int64
	MaxAbsCents *int64
	Category    *uuid.UUID
	Person      *uuid.UUID
	Shared      bool // set the person to "everyone"; excludes Person
	Kind        string
	// ApplyToPast re-runs the after-import pipeline once the rule is saved, so
	// it reaches existing transactions the user has not edited.
	ApplyToPast bool
}

// RuleSample is a transaction a preview matched.
type RuleSample struct {
	ID             uuid.UUID
	AccountID      uuid.UUID
	ImportID       uuid.UUID
	PostedOn       time.Time
	TxnOn          *time.Time
	AmountCents    int64
	Description    string
	MerchantID     uuid.UUID
	Merchant       string
	Kind           string
	CategoryID     *uuid.UUID
	CategorySource string
	PersonID       *uuid.UUID
	PersonSource   string
	Shared         bool
	Review         string
	Note           string
}

// RulePreview says how many of the newest transactions a rule would match
// (scanning at most 50,000) and shows a few.
type RulePreview struct {
	Matches int
	Sample  []RuleSample
}

// ListRules returns the rules in the order they run.
func (s *Service) ListRules(ctx context.Context) ([]StoredRule, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return nil, err
	}
	q := s.setupQueries()
	rows, err := q.ListHouseholdRules(ctx, sc.household)
	if err != nil {
		return nil, err
	}
	hits, err := q.CountRuleHits(ctx, sc.household)
	if err != nil {
		return nil, err
	}
	hitsByRule := make(map[uuid.UUID]int, len(hits))
	for _, h := range hits {
		if h.RuleID != nil {
			hitsByRule[*h.RuleID] = int(h.Hits)
		}
	}
	out := make([]StoredRule, len(rows))
	for i, r := range rows {
		out[i] = StoredRule{
			Rule: Rule{
				ID: r.ID, Source: r.Source, Priority: int(r.Priority), MatchType: r.MatchType, Pattern: r.Pattern,
				AccountID: r.AccountID, AccountKind: deref(r.AccountKind), Direction: deref(r.Direction),
				MinAbsCents: r.MinAbsCents, MaxAbsCents: r.MaxAbsCents,
				SetCategory: r.SetCategoryID, SetPerson: personUnlessShared(r.SetPersonID, r.SetShared), SetShared: r.SetShared, SetKind: deref(r.SetKind),
			},
			Hits: hitsByRule[r.ID], CreatedAt: r.CreatedAt,
		}
	}
	slices.SortFunc(out, func(a, b StoredRule) int { return CompareRules(a.Rule, b.Rule) })
	return out, nil
}

// CreateRule adds a user rule.
func (s *Service) CreateRule(ctx context.Context, in RuleInput) (StoredRule, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return StoredRule{}, err
	}
	id := uuid.Must(uuid.NewV7())
	// Serialised with category archiving, which refuses while a rule uses it.
	err = s.inSetupTx(ctx, sc.household, "category", func(q *dbq.Queries, tx pgx.Tx) error {
		in, err = s.validateRule(ctx, q, sc.household, in, nil, true)
		if err != nil {
			return err
		}
		if err := q.InsertHouseholdRule(ctx, dbq.InsertHouseholdRuleParams{
			ID: id, HouseholdID: sc.household, Source: SourceUser, Priority: defaultRulePriority,
			MatchType: in.MatchType, Pattern: in.Pattern, AccountID: in.AccountID,
			Direction: ptrIfSet(in.Direction), MinAbsCents: in.MinAbsCents, MaxAbsCents: in.MaxAbsCents,
			SetCategoryID: in.Category, SetPersonID: in.Person, SetShared: in.Shared, SetKind: ptrIfSet(in.Kind), CreatedBy: actor(ctx),
		}); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, "rule.create", auditTarget("rule", id), nil, ruleAudit(in)); err != nil {
			return err
		}
		return s.applyToPast(ctx, tx, sc.household, in.ApplyToPast)
	})
	if err != nil {
		return StoredRule{}, err
	}
	return s.oneRule(ctx, id)
}

// UpdateRule replaces a rule. Whatever it was (seed, llm), it is a user rule
// afterwards.
func (s *Service) UpdateRule(ctx context.Context, id uuid.UUID, in RuleInput) (StoredRule, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return StoredRule{}, err
	}
	err = s.inSetupTx(ctx, sc.household, "category", func(q *dbq.Queries, tx pgx.Tx) error {
		before, err := q.GetHouseholdRule(ctx, dbq.GetHouseholdRuleParams{ID: id, HouseholdID: sc.household})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound()
			}
			return err
		}
		in, err = s.validateRule(ctx, q, sc.household, in, before.SetCategoryID, true)
		if err != nil {
			return err
		}
		if err := q.UpdateHouseholdRule(ctx, dbq.UpdateHouseholdRuleParams{
			ID: id, HouseholdID: sc.household, MatchType: in.MatchType, Pattern: in.Pattern, AccountID: in.AccountID,
			Direction: ptrIfSet(in.Direction), MinAbsCents: in.MinAbsCents, MaxAbsCents: in.MaxAbsCents,
			SetCategoryID: in.Category, SetPersonID: in.Person, SetShared: in.Shared, SetKind: ptrIfSet(in.Kind), CreatedBy: actor(ctx),
		}); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, "rule.update", auditTarget("rule", id),
			map[string]any{"source": before.Source, "matchType": before.MatchType}, ruleAudit(in)); err != nil {
			return err
		}
		return s.applyToPast(ctx, tx, sc.household, in.ApplyToPast)
	})
	if err != nil {
		return StoredRule{}, err
	}
	return s.oneRule(ctx, id)
}

// DeleteRule removes a rule. Transactions it decided keep their values.
func (s *Service) DeleteRule(ctx context.Context, id uuid.UUID) error {
	sc, err := s.scope(ctx)
	if err != nil {
		return err
	}
	return s.inSetupTx(ctx, sc.household, "", func(q *dbq.Queries, tx pgx.Tx) error {
		n, err := q.DeleteHouseholdRule(ctx, dbq.DeleteHouseholdRuleParams{ID: id, HouseholdID: sc.household})
		if err != nil {
			return err
		}
		if n == 0 {
			return apperr.NotFound()
		}
		return audit.Record(ctx, tx, "rule.delete", auditTarget("rule", id), nil, nil)
	})
}

// PreviewRule counts the transactions a rule would match, with the same
// matcher the categoriser uses. Nothing is saved.
func (s *Service) PreviewRule(ctx context.Context, in RuleInput) (RulePreview, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return RulePreview{}, err
	}
	q := s.setupQueries()
	in, err = s.validateRule(ctx, q, sc.household, in, nil, false)
	if err != nil {
		return RulePreview{}, err
	}
	set, err := Compile([]Rule{{
		MatchType: in.MatchType, Pattern: in.Pattern, AccountID: in.AccountID, Direction: in.Direction,
		MinAbsCents: in.MinAbsCents, MaxAbsCents: in.MaxAbsCents,
	}})
	if err != nil {
		return RulePreview{}, apperr.Invalid("the pattern is not valid")
	}
	rows, err := q.ListRulePreviewCandidates(ctx, dbq.ListRulePreviewCandidatesParams{HouseholdID: sc.household, Limit: previewScanLimit})
	if err != nil {
		return RulePreview{}, err
	}
	out := RulePreview{Sample: []RuleSample{}}
	for _, r := range rows {
		if _, ok := set.First(Subject{
			Descriptor: r.Description, MerchantKey: r.MerchantKey, AmountCents: r.AmountCents,
			AccountID: r.AccountID, AccountKind: r.AccountKind,
		}); !ok {
			continue
		}
		out.Matches++
		if len(out.Sample) < previewSampleSize {
			out.Sample = append(out.Sample, sampleOf(r))
		}
	}
	return out, nil
}

func sampleOf(r dbq.ListRulePreviewCandidatesRow) RuleSample {
	s := RuleSample{
		ID: r.ID, AccountID: r.AccountID, ImportID: r.ImportID, PostedOn: r.PostedOn.Time, AmountCents: r.AmountCents,
		Description: r.Description, MerchantID: r.MerchantID, Merchant: r.MerchantName, Kind: r.Kind,
		CategoryID: r.CategoryID, CategorySource: deref(r.CategorySource), PersonID: personUnlessShared(r.PersonID, r.Shared),
		PersonSource: deref(r.PersonSource), Shared: r.Shared, Review: deref(r.Review), Note: r.Note,
	}
	if r.TxnOn.Valid {
		t := r.TxnOn.Time
		s.TxnOn = &t
	}
	return s
}

func (s *Service) oneRule(ctx context.Context, id uuid.UUID) (StoredRule, error) {
	all, err := s.ListRules(ctx)
	if err != nil {
		return StoredRule{}, err
	}
	for _, r := range all {
		if r.ID == id {
			return r, nil
		}
	}
	return StoredRule{}, apperr.NotFound()
}

// applyToPast asks for a pipeline pass once the rule's transaction commits.
func (s *Service) applyToPast(ctx context.Context, tx pgx.Tx, household uuid.UUID, apply bool) error {
	if !apply || s.jobs == nil {
		return nil
	}
	return pipeline.EnqueueTx(ctx, s.jobs, tx, household)
}

func ruleAudit(in RuleInput) map[string]any {
	return map[string]any{"matchType": in.MatchType, "category": in.Category, "person": in.Person, "shared": in.Shared, "kind": in.Kind}
}

// validateRule checks a rule and returns it normalised. Everything it refers
// to must belong to the household.
func (s *Service) validateRule(ctx context.Context, q *dbq.Queries, household uuid.UUID, in RuleInput, keepCategory *uuid.UUID, needSetter bool) (RuleInput, error) {
	pattern := strings.TrimSpace(in.Pattern)
	if n := utf8.RuneCountInString(pattern); n < 1 || n > 200 || strings.ContainsFunc(pattern, unicode.IsControl) {
		return in, apperr.Invalid("pattern must be 1 to 200 characters")
	}
	switch in.MatchType {
	case MatchMerchant:
		pattern, _ = NormaliseMerchant(pattern)
		// A descriptor folded into another place matches through that place.
		if key, err := q.PlaceAliasTarget(ctx, dbq.PlaceAliasTargetParams{HouseholdID: household, Key: pattern}); err == nil {
			pattern = key
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return in, err
		}
	case MatchPrefix, MatchContains:
		pattern = collapse(pattern)
	case MatchRegex:
	default:
		return in, apperr.Invalid("matchType must be merchant, prefix, contains or regex")
	}
	in.Pattern = pattern
	if _, err := compileRule(Rule{MatchType: in.MatchType, Pattern: in.Pattern}); err != nil {
		return in, apperr.Invalid("the pattern is not a valid regular expression")
	}
	switch in.Direction {
	case "", DirIn, DirOut:
	default:
		return in, apperr.Invalid("direction must be in or out")
	}
	if (in.MinAbsCents != nil && *in.MinAbsCents < 0) || (in.MaxAbsCents != nil && *in.MaxAbsCents < 0) {
		return in, apperr.Invalid("amount limits cannot be negative")
	}
	if in.MinAbsCents != nil && in.MaxAbsCents != nil && *in.MinAbsCents > *in.MaxAbsCents {
		return in, apperr.Invalid("minAbsCents is above maxAbsCents")
	}
	if in.Kind != "" && !slices.Contains(txnKinds, in.Kind) {
		return in, apperr.Invalid("kind is not a transaction kind")
	}
	if in.Shared && in.Person != nil {
		return in, apperr.Invalid("a rule sets a person or shared, not both")
	}
	if needSetter && in.Category == nil && in.Person == nil && !in.Shared && in.Kind == "" {
		return in, apperr.Invalid("a rule must set a category, a person, shared or a kind")
	}
	if in.AccountID != nil {
		n, err := q.CountHouseholdAccountsIn(ctx, dbq.CountHouseholdAccountsInParams{Household: household, Ids: []uuid.UUID{*in.AccountID}})
		if err != nil {
			return in, err
		}
		if n != 1 {
			return in, apperr.Invalid("accountId is not an account in this household")
		}
	}
	if in.Person != nil {
		ok, err := personsInHousehold(ctx, q, household, []uuid.UUID{*in.Person})
		if err != nil {
			return in, err
		}
		if !ok {
			return in, apperr.Invalid("personId is not a person in this household")
		}
	}
	if in.Category != nil {
		cats, err := loadCategories(ctx, q, household)
		if err != nil {
			return in, err
		}
		i := slices.IndexFunc(cats, func(c Category) bool { return c.ID == *in.Category })
		if i < 0 {
			return in, apperr.Invalid("categoryId is not a category in this household")
		}
		if cats[i].Archived && (keepCategory == nil || *keepCategory != cats[i].ID) {
			return in, apperr.Invalid("categoryId is archived")
		}
	}
	return in, nil
}
