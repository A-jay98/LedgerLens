package db_test

import (
	"errors"
	"os"
	"testing"

	"github.com/a-jay98/ledgerlens/internal/db"
	"github.com/a-jay98/ledgerlens/internal/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Main(m)) }

func TestMigrateIsIdempotentAndSchemaCurrent(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t) // already migrated once
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	check, err := db.NewSchemaCheck(pool)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = check.Close() })
	if err := check.Ping(ctx); err != nil {
		t.Fatalf("schema check after migrate: %v", err)
	}
	var riverTables int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM pg_tables WHERE tablename = 'river_job'").Scan(&riverTables); err != nil || riverTables != 1 {
		t.Fatalf("river_job table: %d, %v", riverTables, err)
	}
}

func TestSchemaCheckDetectsPendingMigration(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	if _, err := pool.Exec(ctx, "DELETE FROM goose_db_version WHERE version_id = (SELECT max(version_id) FROM goose_db_version)"); err != nil {
		t.Fatal(err)
	}
	check, err := db.NewSchemaCheck(pool)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = check.Close() })
	if err := check.Ping(ctx); !errors.Is(err, db.ErrSchemaBehind) {
		t.Fatalf("Ping = %v, want ErrSchemaBehind", err)
	}
}

func TestSchemaCheckDetectsPendingRiverMigration(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	if _, err := pool.Exec(ctx, "DELETE FROM river_migration WHERE version = (SELECT max(version) FROM river_migration)"); err != nil {
		t.Fatal(err)
	}
	check, err := db.NewSchemaCheck(pool)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = check.Close() })
	if err := check.Ping(ctx); !errors.Is(err, db.ErrSchemaBehind) {
		t.Fatalf("Ping = %v, want ErrSchemaBehind", err)
	}
}
