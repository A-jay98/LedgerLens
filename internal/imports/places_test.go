package imports_test

import (
	"testing"

	"github.com/a-jay98/ledgerlens/internal/ledger"
)

// A descriptor the user grouped into another place keeps landing there on
// later imports, instead of coming back as a merchant of its own.
func TestImportFollowsAMerchantAlias(t *testing.T) {
	e := newEnv(t)
	wantProblem(t, e.process(e.upload(october("")).ID), "committed", "")

	groceryKey, _ := ledger.NormaliseMerchant("GROCER MART 0042")
	coffeeKey, _ := ledger.NormaliseMerchant("COFFEE SHOP #12")
	var grocery, coffee string
	for key, dst := range map[string]*string{groceryKey: &grocery, coffeeKey: &coffee} {
		if err := e.pool.QueryRow(t.Context(), `SELECT id::text FROM merchant WHERE household_id = $1 AND key = $2`, e.hh, key).Scan(dst); err != nil {
			t.Fatal(err)
		}
	}
	// What ledger.NamePlace does when both are given one name.
	ctx := t.Context()
	if _, err := e.pool.Exec(ctx, `INSERT INTO merchant_alias (household_id, key, merchant_id) VALUES ($1, $2, $3::uuid)`, e.hh, groceryKey, coffee); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `UPDATE txn SET merchant_id = $2::uuid WHERE household_id = $1 AND merchant_id = $3::uuid`, e.hh, coffee, grocery); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `DELETE FROM merchant WHERE household_id = $1 AND id = $2::uuid`, e.hh, grocery); err != nil {
		t.Fatal(err)
	}

	nov := fx{
		institution: "Testbank", last4: "1234", kind: "credit", start: "2026-11-01", end: "2026-11-30",
		opening: c(-10000), closing: c(-11500),
		lines: []string{"2026-11-05 -1000 GROCER MART 0099", "2026-11-06 -500 COFFEE SHOP #3"},
	}
	wantProblem(t, e.process(e.upload(nov).ID), "committed", "")

	if n := e.count(`SELECT count(*) FROM merchant WHERE household_id = $1 AND key = $2`, e.hh, groceryKey); n != 0 {
		t.Fatalf("the grouped descriptor came back as its own merchant (%d)", n)
	}
	if n := e.count(`SELECT count(*) FROM txn WHERE household_id = $1 AND merchant_id = $2::uuid`, e.hh, coffee); n != 4 {
		t.Fatalf("kept merchant has %d transactions, want 4 (two per descriptor)", n)
	}
}
