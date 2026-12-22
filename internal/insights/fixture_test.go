package insights

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/a-jay98/ledgerlens/internal/identity"
	"github.com/a-jay98/ledgerlens/internal/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Main(m)) }

// fx is a household with hand-written rows inserted directly.
type fx struct {
	t    *testing.T
	pool *pgxpool.Pool
	hh   uuid.UUID
	ctx  context.Context
	imp  map[uuid.UUID]uuid.UUID // account -> an import its transactions hang on
	mer  map[string]uuid.UUID
}

func (f *fx) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.pool.Exec(context.Background(), sql, args...); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
}

// newHousehold adds a household to the database.
func newHousehold(t *testing.T, pool *pgxpool.Pool) *fx {
	t.Helper()
	f := &fx{t: t, pool: pool, hh: uuid.New(), imp: map[uuid.UUID]uuid.UUID{}, mer: map[string]uuid.UUID{}}
	f.exec(`INSERT INTO household (id, name) VALUES ($1, 'H')`, f.hh)
	f.ctx = identity.WithPrincipal(t.Context(), &identity.Principal{Status: identity.StatusActive, HouseholdID: f.hh})
	return f
}

func (f *fx) person(name string) uuid.UUID {
	id := uuid.New()
	f.exec(`INSERT INTO person (id, household_id, display_name) VALUES ($1, $2, $3)`, id, f.hh, name)
	return id
}

func (f *fx) category(key, name, kind string, parent *uuid.UUID) uuid.UUID {
	id := uuid.New()
	var k *string
	if key != "" {
		k = &key
	}
	f.exec(`INSERT INTO category (id, household_id, parent_id, key, name, kind) VALUES ($1, $2, $3, $4, $5, $6)`, id, f.hh, parent, k, name, kind)
	return id
}

func (f *fx) account(name, kind string, archived bool) uuid.UUID {
	id := uuid.New()
	f.exec(`INSERT INTO account (id, household_id, name, kind, archived_at) VALUES ($1, $2, $3, $4, CASE WHEN $5 THEN now() END)`, id, f.hh, name, kind, archived)
	return id
}

func day(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

// cover adds a committed import for the account over a period.
func (f *fx) cover(acct uuid.UUID, from, to string) {
	f.t.Helper()
	file, imp := uuid.New(), uuid.New()
	f.exec(`INSERT INTO statement_file (id, household_id, sha256, media_type, size_bytes, via) VALUES ($1, $2, $3, 'application/pdf', 1, 'web')`,
		file, f.hh, strings.Repeat("a", 32)+strings.ReplaceAll(file.String(), "-", ""))
	f.exec(`INSERT INTO import (id, household_id, file_id, account_id, status, period_start, period_end, forced_reason, committed_at)
	        VALUES ($1, $2, $3, $4, 'committed', $5, $6, 'test', now())`, imp, f.hh, file, acct, day(from), day(to))
	if _, ok := f.imp[acct]; !ok {
		f.imp[acct] = imp
	}
}

func (f *fx) merchant(name string) uuid.UUID {
	if id, ok := f.mer[name]; ok {
		return id
	}
	id := uuid.New()
	f.exec(`INSERT INTO merchant (id, household_id, key, display_name) VALUES ($1, $2, $3, $3)`, id, f.hh, name)
	f.mer[name] = id
	return id
}

// txn inserts a transaction; cents are signed (spending negative).
func (f *fx) txn(acct uuid.UUID, on string, cents int64, kind, merchant string, cat, person *uuid.UUID) uuid.UUID {
	f.t.Helper()
	id := uuid.New()
	imp, ok := f.imp[acct]
	if !ok {
		f.t.Fatal("cover the account before adding transactions")
	}
	f.exec(`INSERT INTO txn (id, household_id, account_id, import_id, fingerprint, posted_on, amount_cents, description, merchant_id, kind, category_id, person_id)
	        VALUES ($1, $2, $3, $4, ($1::uuid)::text, $5, $6, $7, $8, $9, $10, $11)`,
		id, f.hh, acct, imp, day(on), cents, merchant, f.merchant(merchant), kind, cat, person)
	return id
}

func (f *fx) split(txn uuid.UUID, cents int64, cat *uuid.UUID) {
	f.exec(`INSERT INTO txn_split (id, txn_id, amount_cents, category_id, source) VALUES ($1, $2, $3, $4, 'user')`, uuid.New(), txn, cents, cat)
}

// series makes a recurring series and optionally attaches transactions to it.
func (f *fx) series(acct uuid.UUID, merchant, kind, status string, last int64, next string, txns ...uuid.UUID) uuid.UUID {
	id := uuid.New()
	f.exec(`INSERT INTO recurring_series (id, household_id, merchant_id, account_id, kind, cadence, status, last_cents, min_cents, max_cents, first_on, last_on, next_on, occurrences)
	        VALUES ($1, $2, $3, $4, $5, 'monthly', $6, $7, $7, $7, '2025-01-01', '2025-06-01', $8, 6)`,
		id, f.hh, f.merchant(merchant), acct, kind, status, last, day(next))
	for _, t := range txns {
		f.exec(`INSERT INTO recurring_txn (series_id, txn_id) VALUES ($1, $2)`, id, t)
	}
	return id
}

func (f *fx) service(now string) *Service {
	return New(Config{Pool: f.pool, Now: func() time.Time { return day(now) }})
}

func ptrTo[T any](v T) *T { return &v }

// d is dollars as cents.
func d(dollars int64) int64 { return dollars * 100 }
