package db_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/a-jay98/ledgerlens/internal/db"
	"github.com/a-jay98/ledgerlens/internal/ledger"
	"github.com/a-jay98/ledgerlens/internal/testdb"
)

// TestLedgerMigrationsRollBackAndReapply rolls 00005 and 00004 back, checks
// their tables are gone, then applies them again.
func TestLedgerMigrationsRollBackAndReapply(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	sqlDB := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = sqlDB.Close() })
	p, err := db.NewGoose(sqlDB)
	if err != nil {
		t.Fatal(err)
	}
	has := func(table string) bool {
		var n int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM pg_class WHERE relname = $1 AND relkind IN ('r', 'v')", table).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 1
	}
	tables := []string{"account", "txn", "txn_split", "txn_part", "import", "import_line", "goal", "recurring_series"}
	for _, tb := range tables {
		if !has(tb) {
			t.Fatalf("%s missing after migrate", tb)
		}
	}
	if _, err := p.DownTo(ctx, 3); err != nil {
		t.Fatalf("down to 3: %v", err)
	}
	for _, tb := range tables {
		if has(tb) {
			t.Fatalf("%s still exists after rollback", tb)
		}
	}
	if !has("household") {
		t.Fatal("rollback went below 00003")
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("re-apply: %v", err)
	}
	for _, tb := range tables {
		if !has(tb) {
			t.Fatalf("%s missing after re-apply", tb)
		}
	}
}

// TestUpgradeKeepsExistingHousehold keeps a household: a database at 00003 holding a user,
// household and person migrates to the current schema without losing them, the
// household can then be given its starting categories (as server start does),
// and the 00003-era identity tables still answer the queries they had.
func TestUpgradeKeepsExistingHousehold(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	sqlDB := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = sqlDB.Close() })
	p, err := db.NewGoose(sqlDB)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, 3); err != nil {
		t.Fatalf("down to 3: %v", err)
	}
	user, hh, person := uuid.New(), uuid.New(), uuid.New()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO app_user (id, display_name, is_admin) VALUES ($1, 'Old Admin', true)`, []any{user}},
		{`INSERT INTO household (id, name, created_by) VALUES ($1, 'Old Home', $2)`, []any{hh, user}},
		{`INSERT INTO membership (user_id, household_id, role) VALUES ($1, $2, 'owner')`, []any{user, hh}},
		{`INSERT INTO person (id, household_id, user_id, display_name) VALUES ($1, $2, $3, 'Old Admin')`, []any{person, hh, user}},
	} {
		if _, err := pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatalf("seed 00003 data: %v", err)
		}
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM person p JOIN membership m ON m.household_id = p.household_id WHERE p.id = $1 AND m.user_id = $2`, person, user).Scan(&n); err != nil || n != 1 {
		t.Fatalf("household, member and person survive: n=%d err=%v", n, err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := ledger.EnsureDefaults(ctx, tx, hh); err != nil {
		t.Fatalf("defaults: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM category WHERE household_id = $1`, hh).Scan(&n); err != nil || n == 0 {
		t.Fatalf("the upgraded household gets its categories: n=%d err=%v", n, err)
	}
}
