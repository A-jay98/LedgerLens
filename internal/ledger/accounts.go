package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
)

// Account kinds.
const (
	KindCredit   = "credit"
	KindChequing = "chequing"
	KindSavings  = "savings"
)

// Holder roles.
const (
	RolePrimary    = "primary"
	RoleJoint      = "joint"
	RoleAuthorized = "authorized"
)

// Holder is a person on an account. StatementName and CardLast4 are how a
// statement's cardholder sections are matched back to the person.
type Holder struct {
	PersonID      uuid.UUID
	Role          string
	CardLast4     string
	StatementName string
}

// CSVProfile says how to read an account's CSV exports (columns 0-based).
// Its JSON form is what is stored on the account and what the API returns.
type CSVProfile struct {
	AmountColumn      *int   `json:"amountColumn,omitempty"`
	BalanceColumn     *int   `json:"balanceColumn,omitempty"`
	CardColumn        *int   `json:"cardColumn,omitempty"`
	CreditColumn      *int   `json:"creditColumn,omitempty"`
	CurrencyColumn    *int   `json:"currencyColumn,omitempty"`
	DateColumn        int    `json:"dateColumn"`
	DateFormat        string `json:"dateFormat"`
	DebitColumn       *int   `json:"debitColumn,omitempty"`
	DescriptionColumn int    `json:"descriptionColumn"`
	HasHeader         *bool  `json:"hasHeader,omitempty"`
	InvertAmount      *bool  `json:"invertAmount,omitempty"`
}

// Account is a bank account or card. Balance fields come from the latest
// committed import and are nil until one exists; a card that owes $100 has
// balance -10000.
type Account struct {
	ID          uuid.UUID
	Name        string
	Institution string
	Kind        string
	Last4       string
	CycleDay    *int
	CSV         *CSVProfile
	Holders     []Holder
	// DefaultShared: spending counts for the whole household unless a statement
	// names the cardholder, a rule says otherwise or the user chose.
	DefaultShared bool
	Archived      bool
	BalanceCents  *int64
	BalanceOn     *time.Time
}

// AccountInput is what creating or replacing an account takes.
type AccountInput struct {
	Name          string
	Institution   string
	Kind          string
	Last4         string
	CycleDay      *int
	CSV           *CSVProfile
	Holders       []Holder
	DefaultShared bool
}

var last4Pattern = regexp.MustCompile(`^([0-9]{4})?$`)

// ListAccounts returns the household's accounts, archived ones last.
func (s *Service) ListAccounts(ctx context.Context) ([]Account, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return nil, err
	}
	return s.loadAccounts(ctx, s.setupQueries(), sc.household)
}

func (s *Service) loadAccounts(ctx context.Context, q *dbq.Queries, household uuid.UUID) ([]Account, error) {
	rows, err := q.ListHouseholdAccounts(ctx, household)
	if err != nil {
		return nil, err
	}
	holders, err := q.ListHouseholdAccountHolders(ctx, household)
	if err != nil {
		return nil, err
	}
	byAccount := make(map[uuid.UUID][]Holder, len(rows))
	for _, h := range holders {
		byAccount[h.AccountID] = append(byAccount[h.AccountID], Holder{
			PersonID: h.PersonID, Role: h.Role, CardLast4: h.CardLast4, StatementName: h.StatementName,
		})
	}
	out := make([]Account, len(rows))
	for i, r := range rows {
		a := Account{
			ID: r.ID, Name: r.Name, Institution: r.Institution, Kind: r.Kind, Last4: r.Last4,
			Holders: byAccount[r.ID], Archived: r.ArchivedAt != nil, BalanceCents: r.BalanceCents, DefaultShared: r.DefaultShared,
		}
		if a.Holders == nil {
			a.Holders = []Holder{}
		}
		if r.CycleDay != nil {
			d := int(*r.CycleDay)
			a.CycleDay = &d
		}
		if len(r.CsvProfile) > 0 {
			var p CSVProfile
			if err := json.Unmarshal(r.CsvProfile, &p); err != nil {
				return nil, err
			}
			a.CSV = &p
		}
		if r.BalanceOn.Valid && r.BalanceCents != nil {
			t := r.BalanceOn.Time
			a.BalanceOn = &t
		}
		out[i] = a
	}
	return out, nil
}

func (s *Service) loadAccount(ctx context.Context, q *dbq.Queries, household, id uuid.UUID) (Account, error) {
	all, err := s.loadAccounts(ctx, q, household)
	if err != nil {
		return Account{}, err
	}
	for _, a := range all {
		if a.ID == id {
			return a, nil
		}
	}
	return Account{}, apperr.NotFound()
}

// CreateAccount adds an account.
func (s *Service) CreateAccount(ctx context.Context, in AccountInput) (Account, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return Account{}, err
	}
	in, profile, err := validateAccount(in)
	if err != nil {
		return Account{}, err
	}
	id := uuid.Must(uuid.NewV7())
	var out Account
	err = s.inSetupTx(ctx, sc.household, "", func(q *dbq.Queries, tx pgx.Tx) error {
		if err := checkHolders(ctx, q, sc.household, in.Holders); err != nil {
			return err
		}
		if err := q.InsertAccount(ctx, dbq.InsertAccountParams{
			ID: id, HouseholdID: sc.household, Name: in.Name, Institution: in.Institution, Kind: in.Kind,
			Last4: in.Last4, CycleDay: cycleDay(in.CycleDay), CsvProfile: profile, DefaultShared: in.DefaultShared,
		}); err != nil {
			return err
		}
		if err := insertHolders(ctx, q, sc.household, id, in.Holders); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, "account.create", auditTarget("account", id), nil, accountAudit(in)); err != nil {
			return err
		}
		out, err = s.loadAccount(ctx, q, sc.household, id)
		return err
	})
	return out, err
}

// UpdateAccount replaces an account's details and holders.
func (s *Service) UpdateAccount(ctx context.Context, id uuid.UUID, in AccountInput) (Account, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return Account{}, err
	}
	in, profile, err := validateAccount(in)
	if err != nil {
		return Account{}, err
	}
	var out Account
	err = s.inSetupTx(ctx, sc.household, "", func(q *dbq.Queries, tx pgx.Tx) error {
		if _, err := q.LockHouseholdAccount(ctx, dbq.LockHouseholdAccountParams{ID: id, HouseholdID: sc.household}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound()
			}
			return err
		}
		if err := checkHolders(ctx, q, sc.household, in.Holders); err != nil {
			return err
		}
		before, err := s.loadAccount(ctx, q, sc.household, id)
		if err != nil {
			return err
		}
		if err := q.UpdateHouseholdAccount(ctx, dbq.UpdateHouseholdAccountParams{
			ID: id, HouseholdID: sc.household, Name: in.Name, Institution: in.Institution, Kind: in.Kind,
			Last4: in.Last4, CycleDay: cycleDay(in.CycleDay), CsvProfile: profile, DefaultShared: in.DefaultShared,
		}); err != nil {
			return err
		}
		if err := q.DeleteAccountHolders(ctx, dbq.DeleteAccountHoldersParams{AccountID: id, Household: sc.household}); err != nil {
			return err
		}
		if err := insertHolders(ctx, q, sc.household, id, in.Holders); err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, "account.update", auditTarget("account", id),
			accountAudit(AccountInput{Kind: before.Kind, Holders: before.Holders, DefaultShared: before.DefaultShared}), accountAudit(in)); err != nil {
			return err
		}
		if before.DefaultShared != in.DefaultShared {
			// Transactions the user has not decided follow the new default.
			if err := s.applyToPast(ctx, tx, sc.household, true); err != nil {
				return err
			}
		}
		out, err = s.loadAccount(ctx, q, sc.household, id)
		return err
	})
	return out, err
}

// ArchiveAccount hides an account from pickers and reminders; its
// transactions stay. Archiving twice is fine.
func (s *Service) ArchiveAccount(ctx context.Context, id uuid.UUID) error {
	sc, err := s.scope(ctx)
	if err != nil {
		return err
	}
	return s.inSetupTx(ctx, sc.household, "", func(q *dbq.Queries, tx pgx.Tx) error {
		if _, err := q.LockHouseholdAccount(ctx, dbq.LockHouseholdAccountParams{ID: id, HouseholdID: sc.household}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound()
			}
			return err
		}
		if err := q.ArchiveHouseholdAccount(ctx, dbq.ArchiveHouseholdAccountParams{ID: id, HouseholdID: sc.household}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, "account.archive", auditTarget("account", id), nil, nil)
	})
}

func cycleDay(d *int) *int16 {
	if d == nil {
		return nil
	}
	v := int16(*d) //nolint:gosec // validated to 1..31
	return &v
}

func accountAudit(in AccountInput) map[string]any {
	roles := make([]string, len(in.Holders))
	for i, h := range in.Holders {
		roles[i] = h.Role
	}
	return map[string]any{"kind": in.Kind, "holderRoles": roles, "defaultShared": in.DefaultShared}
}

// validateAccount normalises and checks everything that needs no database,
// and returns the CSV profile in its stored form.
func validateAccount(in AccountInput) (AccountInput, []byte, error) {
	name, err := cleanName("name", in.Name, 80)
	if err != nil {
		return in, nil, err
	}
	in.Name = name
	if in.Institution, err = cleanOptional("institution", in.Institution, 80); err != nil {
		return in, nil, err
	}
	switch in.Kind {
	case KindCredit, KindChequing, KindSavings:
	default:
		return in, nil, apperr.Invalid("kind must be credit, chequing or savings")
	}
	if !last4Pattern.MatchString(in.Last4) {
		return in, nil, apperr.Invalid("last4 must be four digits or empty")
	}
	if in.CycleDay != nil && (*in.CycleDay < 1 || *in.CycleDay > 31) {
		return in, nil, apperr.Invalid("cycleDay must be 1 to 31")
	}
	var profile []byte
	if in.CSV != nil {
		if err := validateCSVProfile(*in.CSV); err != nil {
			return in, nil, err
		}
		if profile, err = json.Marshal(in.CSV); err != nil {
			return in, nil, err
		}
	}
	if len(in.Holders) == 0 {
		return in, nil, apperr.Invalid("an account needs at least one holder")
	}
	seen := make(map[uuid.UUID]bool, len(in.Holders))
	primaries := 0
	holders := make([]Holder, len(in.Holders))
	for i, h := range in.Holders {
		switch h.Role {
		case RolePrimary:
			primaries++
		case RoleJoint, RoleAuthorized:
		default:
			return in, nil, apperr.Invalid("holder role must be primary, joint or authorized")
		}
		if h.PersonID == uuid.Nil || seen[h.PersonID] {
			return in, nil, apperr.Invalid("each holder must be a different person")
		}
		seen[h.PersonID] = true
		if !last4Pattern.MatchString(h.CardLast4) {
			return in, nil, apperr.Invalid("holder cardLast4 must be four digits or empty")
		}
		if h.StatementName, err = cleanOptional("holder statementName", h.StatementName, 80); err != nil {
			return in, nil, err
		}
		holders[i] = h
	}
	if primaries != 1 {
		return in, nil, apperr.Invalid("an account needs exactly one primary holder")
	}
	in.Holders = holders
	return in, profile, nil
}

func cleanOptional(field, raw string, limit int) (string, error) {
	if raw == "" {
		return "", nil
	}
	return cleanName(field, raw, limit)
}

func validateCSVProfile(p CSVProfile) error {
	cols := []*int{p.AmountColumn, p.BalanceColumn, p.CardColumn, p.CreditColumn, p.CurrencyColumn, p.DebitColumn}
	for _, c := range cols {
		if c != nil && (*c < 0 || *c > 255) {
			return apperr.Invalid("csvProfile columns must be 0 to 255")
		}
	}
	if p.DateColumn < 0 || p.DateColumn > 255 || p.DescriptionColumn < 0 || p.DescriptionColumn > 255 {
		return apperr.Invalid("csvProfile columns must be 0 to 255")
	}
	hasAmount := p.AmountColumn != nil
	hasSplit := p.DebitColumn != nil || p.CreditColumn != nil
	switch {
	case hasAmount && hasSplit:
		return apperr.Invalid("csvProfile takes an amount column or debit and credit columns, not both")
	case !hasAmount && (p.DebitColumn == nil || p.CreditColumn == nil):
		return apperr.Invalid("csvProfile needs an amount column, or both debit and credit columns")
	}
	if p.DateFormat == "" || len(p.DateFormat) > 40 {
		return apperr.Invalid("csvProfile dateFormat is required")
	}
	// A layout must carry a year, month and day: formatting a known date and
	// parsing it back has to give that date (a layout such as yyyy-mm-dd is
	// all literals and would parse to year 0).
	ref := time.Date(2006, 1, 2, 0, 0, 0, 0, time.UTC)
	if t, err := time.Parse(p.DateFormat, ref.Format(p.DateFormat)); err != nil || t.Year() != 2006 || t.Month() != 1 || t.Day() != 2 {
		return apperr.Invalid("csvProfile dateFormat is not a valid Go date layout")
	}
	return nil
}

func checkHolders(ctx context.Context, q *dbq.Queries, household uuid.UUID, holders []Holder) error {
	ids := make([]uuid.UUID, len(holders))
	for i, h := range holders {
		ids[i] = h.PersonID
	}
	ok, err := personsInHousehold(ctx, q, household, ids)
	if err != nil {
		return err
	}
	if !ok {
		return apperr.Invalid("a holder is not a person in this household")
	}
	return nil
}

func insertHolders(ctx context.Context, q *dbq.Queries, household, account uuid.UUID, holders []Holder) error {
	for _, h := range holders {
		if err := q.InsertAccountHolder(ctx, dbq.InsertAccountHolderParams{
			AccountID: account, Household: household, PersonID: h.PersonID, Role: h.Role, CardLast4: h.CardLast4, StatementName: h.StatementName,
		}); err != nil {
			return err
		}
	}
	return nil
}
