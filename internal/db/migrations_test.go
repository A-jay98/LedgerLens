package db_test

import (
	"testing"

	"github.com/jackc/pgx/v5/stdlib"

	"github.com/a-jay98/ledgerlens/internal/db"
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
