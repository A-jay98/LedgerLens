package ledger

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/a-jay98/ledgerlens/internal/db/dbq"
)

type seedCategory struct {
	key, name, icon string
	slot            int
	kind            string
	children        []string
}

// seedCategories is the starting tree. Keys are the lower-cased names, with
// children under their parent (home.rent_mortgage); code finds a built-in
// category by key whatever the household renamed it to.
var seedCategories = []seedCategory{
	{key: "home", name: "Home", icon: "home", slot: 1, kind: CategorySpend, children: []string{"Rent & mortgage", "Utilities", "Internet & phone", "Insurance", "Supplies & repairs"}},
	{key: "food", name: "Food", icon: "food", slot: 2, kind: CategorySpend, children: []string{"Groceries", "Dining out", "Delivery", "Coffee"}},
	{key: "transport", name: "Transport", icon: "car", slot: 3, kind: CategorySpend, children: []string{"Gas", "Transit", "Rideshare", "Parking", "Car insurance", "Car upkeep"}},
	{key: "shopping", name: "Shopping", icon: "bag", slot: 4, kind: CategorySpend, children: []string{"Online orders", "Clothing", "Electronics", "Household"}},
	{key: "subscriptions", name: "Subscriptions", icon: "repeat", slot: 5, kind: CategorySpend, children: []string{"Streaming", "Apps & cloud", "Memberships"}},
	{key: "health", name: "Health", icon: "heart", slot: 6, kind: CategorySpend, children: []string{"Pharmacy", "Dental & vision", "Fitness"}},
	{key: "fun", name: "Fun", icon: "star", slot: 7, kind: CategorySpend, children: []string{"Events", "Hobbies", "Books & games"}},
	{key: "travel", name: "Travel", icon: "plane", slot: 8, kind: CategorySpend, children: []string{"Flights", "Lodging"}},
	{key: "personal_care", name: "Personal care", icon: "heart", slot: 6, kind: CategorySpend, children: []string{"Beauty & cosmetics", "Hair & salon", "Toiletries"}},
	{key: "pets", name: "Pets", icon: "star", slot: 7, kind: CategorySpend, children: []string{"Pet food", "Vet & grooming"}},
	{key: "family", name: "Family & education", icon: "home", slot: 2, kind: CategorySpend, children: []string{"Childcare", "Kids", "School & courses"}},
	{key: "other", name: "Other", icon: "dots", slot: 0, kind: CategorySpend, children: []string{"Gifts", "Charity", "Bank fees", "Cash"}},
	{key: "income", name: "Income", icon: "wallet", slot: 0, kind: CategoryIncome, children: []string{"Salary", "Government", "Interest", "Gift received", "Other income"}},
}

// seedKey is the stable key of a built-in child: parent.slug of its name.
func seedKey(parent, name string) string {
	b := make([]byte, 0, len(name))
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'A' && c <= 'Z':
			b = append(b, c+'a'-'A')
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			b = append(b, c)
		case len(b) > 0 && b[len(b)-1] != '_':
			b = append(b, '_')
		}
	}
	for len(b) > 0 && b[len(b)-1] == '_' {
		b = b[:len(b)-1]
	}
	return parent + "." + string(b)
}

type seedRule struct {
	key         string
	matchType   string
	pattern     string
	accountKind string
	direction   string
	category    string // category key
	kind        string
}

// seedRules are common statement wordings, not verified per bank. Anything
// they miss goes to Review.
var seedRules = []seedRule{
	{"card_payment.payment_received", MatchContains, "PAYMENT RECEIVED", KindCredit, DirIn, "", "card_payment"},
	{"card_payment.payment_thank_you_dash", MatchContains, "PAYMENT - THANK YOU", KindCredit, DirIn, "", "card_payment"},
	{"card_payment.payment_thank_you", MatchContains, "PAYMENT THANK YOU", KindCredit, DirIn, "", "card_payment"},
	{"income.payroll", MatchContains, "PAYROLL", KindChequing, DirIn, "income.salary", "income"},
	{"fee.monthly_fee", MatchContains, "MONTHLY FEE", "", DirOut, "other.bank_fees", "fee"},
	{"fee.service_charge", MatchContains, "SERVICE CHARGE", "", DirOut, "other.bank_fees", "fee"},
	{"interest.interest", MatchPrefix, "INTEREST", "", "", "", "interest"},
	{"cash.atm_withdrawal", MatchContains, "ATM WITHDRAWAL", "", DirOut, "other.cash", ""},
	{"cash.abm_withdrawal", MatchContains, "ABM WITHDRAWAL", "", DirOut, "other.cash", ""},
}

// EnsureDefaults adds the starting categories and rules a household has not
// had yet. It is idempotent: a category is found by its key, so a renamed or
// archived one is never added again, and a seed rule is recorded when it is
// created, so one the user deleted does not come back. Call it in the
// transaction that creates the household and again at server start.
func EnsureDefaults(ctx context.Context, tx pgx.Tx, household uuid.UUID) error {
	q := dbq.New(tx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "category:"+household.String()); err != nil {
		return err
	}
	for i, c := range seedCategories {
		if err := q.SeedCategory(ctx, dbq.SeedCategoryParams{
			ID: uuid.Must(uuid.NewV7()), HouseholdID: household, Key: ptr(c.key), Name: c.name, Kind: c.kind,
			ColorSlot: int16(c.slot), Icon: c.icon, Sort: int32(i), //nolint:gosec // small constants
		}); err != nil {
			return fmt.Errorf("seed category %s: %w", c.key, err)
		}
		parent, err := q.GetCategoryIDByKey(ctx, dbq.GetCategoryIDByKeyParams{HouseholdID: household, Key: ptr(c.key)})
		if errors.Is(err, pgx.ErrNoRows) {
			continue // the household has its own category of that name; leave its children out
		}
		if err != nil {
			return fmt.Errorf("seed category %s: %w", c.key, err)
		}
		for j, name := range c.children {
			if err := q.SeedCategory(ctx, dbq.SeedCategoryParams{
				ID: uuid.Must(uuid.NewV7()), HouseholdID: household, ParentID: &parent, Key: ptr(seedKey(c.key, name)),
				Name: name, Kind: c.kind, ColorSlot: int16(c.slot), Icon: c.icon, Sort: int32(j), //nolint:gosec // small constants
			}); err != nil {
				return fmt.Errorf("seed category %s: %w", seedKey(c.key, name), err)
			}
		}
	}
	for _, r := range seedRules {
		var category *uuid.UUID
		if r.category != "" {
			id, err := q.GetCategoryIDByKey(ctx, dbq.GetCategoryIDByKeyParams{HouseholdID: household, Key: ptr(r.category)})
			if errors.Is(err, pgx.ErrNoRows) {
				continue // its category is not built in here; try again next start
			}
			if err != nil {
				return fmt.Errorf("seed rule %s: %w", r.key, err)
			}
			category = &id
		}
		if _, err := q.MarkSeedApplied(ctx, dbq.MarkSeedAppliedParams{HouseholdID: household, Key: "rule." + r.key}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				continue // applied before, perhaps since deleted
			}
			return err
		}
		if err := q.InsertSeedRule(ctx, dbq.InsertSeedRuleParams{
			ID: uuid.Must(uuid.NewV7()), HouseholdID: household, MatchType: r.matchType, Pattern: r.pattern,
			AccountKind: ptrIfSet(r.accountKind), Direction: ptrIfSet(r.direction), SetCategoryID: category, SetKind: ptrIfSet(r.kind),
		}); err != nil {
			return fmt.Errorf("seed rule %s: %w", r.key, err)
		}
	}
	return nil
}

// EnsureAllDefaults runs EnsureDefaults for every household, one transaction
// each. The server calls it at start, so a release that adds seeds reaches
// existing households.
func (s *Service) EnsureAllDefaults(ctx context.Context) error {
	ids, err := s.setupQueries().ListAllHouseholdIDs(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error { return EnsureDefaults(ctx, tx, id) }); err != nil {
			return fmt.Errorf("ensure defaults: %w", err)
		}
	}
	return nil
}

func ptr[T any](v T) *T { return &v }
