package ledger

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/a-jay98/ledgerlens/internal/identity"
	"github.com/a-jay98/ledgerlens/internal/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Main(m)) }

// queryTracer remembers the last statement whose text contains a marker.
type queryTracer struct {
	mu   sync.Mutex
	sql  string
	args []any
}

func (q *queryTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if strings.Contains(d.SQL, "-- name: ListTxns ") {
		q.mu.Lock()
		q.sql, q.args = d.SQL, d.Args
		q.mu.Unlock()
	}
	return ctx
}

func (*queryTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestListUsesTheDateIndexOnALargeHousehold(t *testing.T) {
	cfg := testdb.Config(t)
	tr := &queryTracer{}
	cfg.ConnConfig.Tracer = tr
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	ctx := t.Context()
	hh, person, account, imp := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	file := uuid.New()
	for _, q := range []string{
		fmt.Sprintf(`INSERT INTO household (id, name) VALUES ('%s', 'H')`, hh),
		fmt.Sprintf(`INSERT INTO person (id, household_id, display_name) VALUES ('%s', '%s', 'P')`, person, hh),
		fmt.Sprintf(`INSERT INTO account (id, household_id, name, kind) VALUES ('%s', '%s', 'A', 'credit')`, account, hh),
		fmt.Sprintf(`INSERT INTO statement_file (id, household_id, sha256, media_type, size_bytes, via) VALUES ('%s', '%s', '%064x', 'text/plain', 1, 'web')`, file, hh, 1),
		fmt.Sprintf(`INSERT INTO import (id, household_id, file_id, account_id) VALUES ('%s', '%s', '%s', '%s')`, imp, hh, file, account),
		fmt.Sprintf(`INSERT INTO merchant (id, household_id, key, display_name) VALUES ('%s', '%s', 'M', 'M')`, uuid.New(), hh),
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO txn (id, household_id, account_id, import_id, fingerprint, posted_on, amount_cents, description, merchant_id, kind)
		SELECT gen_random_uuid(), $1, $2, $3, 'f' || g, DATE '2024-01-01' + (g % 700), -g, 'SHOP ' || g, m.id, 'spend'
		FROM generate_series(1, 10000) g, merchant m WHERE m.household_id = $1`, hh, account, imp); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `ANALYZE`); err != nil {
		t.Fatal(err)
	}

	svc := New(Config{Pool: pool})
	uctx := identity.WithPrincipal(ctx, &identity.Principal{UserID: uuid.New(), Status: identity.StatusActive, HouseholdID: hh})

	explain := func(name string) string {
		t.Helper()
		tr.mu.Lock()
		sql, args := tr.sql, tr.args
		tr.mu.Unlock()
		rows, err := pool.Query(ctx, "EXPLAIN (ANALYZE, FORMAT TEXT) "+sql, args...)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		defer rows.Close()
		var plan strings.Builder
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				t.Fatal(err)
			}
			plan.WriteString(line + "\n")
		}
		p := plan.String()
		if !strings.Contains(p, "txn_household_date") || strings.Contains(p, "Seq Scan on txn") || strings.Contains(p, "Sort") {
			t.Fatalf("%s: not served by the date index:\n%s", name, p)
		}
		return p
	}

	page, err := svc.ListTxns(uctx, TxnFilter{}, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Txns) != 50 || page.Count != 10000 || page.NextCursor == "" {
		t.Fatalf("page %d count %d", len(page.Txns), page.Count)
	}
	explain("first page")
	if _, err := svc.ListTxns(uctx, TxnFilter{}, page.NextCursor, 50); err != nil {
		t.Fatal(err)
	}
	explain("next page")
	if _, err := svc.ListTxns(uctx, TxnFilter{Q: "shop 12"}, "", 50); err != nil {
		t.Fatal(err)
	}
	explain("text search")
}
