package insights

import (
	"testing"

	"github.com/a-jay98/ledgerlens/internal/testdb"

	"github.com/google/uuid"
)

// partSums returns each person's total and the grand total of txn_part rows for
// the household's out-flow, to check shares against the true amounts.
func (f *fx) partSums() (perPerson map[uuid.UUID]int64, total int64) {
	f.t.Helper()
	perPerson = map[uuid.UUID]int64{}
	rows, err := f.pool.Query(f.ctx, `SELECT person_id, sum(amount_cents)::bigint FROM txn_part WHERE household_id = $1 GROUP BY person_id`, f.hh)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var p *uuid.UUID
		var c int64
		if err := rows.Scan(&p, &c); err != nil {
			f.t.Fatal(err)
		}
		total += c
		if p != nil {
			perPerson[*p] = c
		}
	}
	return perPerson, total
}

func TestSharedSpendingSharesAddUpToTheCent(t *testing.T) {
	pool := testdb.New(t)
	f := newHousehold(t, pool)
	a, b, c := f.person("A"), f.person("B"), f.person("C")
	acct := f.account("Card", "credit", false)
	f.cover(acct, "2025-06-01", "2025-06-30")

	var want int64
	// Odd amounts of both signs, split two and three ways.
	for i, cents := range []int64{-1001, -1, -2, -333, -99999, 5, 1} {
		id := f.txn(acct, "2025-06-10", cents, "spend", "Shop", nil, nil)
		f.exec(`UPDATE txn SET shared = true WHERE id = $1`, id)
		want += cents
		_ = i
	}
	// One person's own spending beside it.
	f.txn(acct, "2025-06-11", -500, "spend", "Cafe", nil, &a)
	want -= 500

	per, total := f.partSums()
	eq(t, "grand total equals the sum of the transactions", total, want)
	// Every person got a share, and shares of one transaction differ by at most a cent.
	if len(per) != 3 {
		t.Fatalf("want 3 people with shares, got %d", len(per))
	}
	for _, p := range []uuid.UUID{a, b, c} {
		if _, ok := per[p]; !ok {
			t.Fatalf("person %s has no share", p)
		}
	}
	rows, err := pool.Query(f.ctx, `
		SELECT txn_id, max(amount_cents) - min(amount_cents), count(*) FROM txn_part
		WHERE household_id = $1 AND shared GROUP BY txn_id`, f.hh)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var spread, n int64
		if err := rows.Scan(&id, &spread, &n); err != nil {
			t.Fatal(err)
		}
		if n != 3 || spread > 1 {
			t.Fatalf("txn %s: %d shares spread by %d cents", id, n, spread)
		}
	}
}

func TestSharedSplitPartsAndInheritance(t *testing.T) {
	pool := testdb.New(t)
	f := newHousehold(t, pool)
	a, b := f.person("A"), f.person("B")
	acct := f.account("Card", "credit", false)
	f.cover(acct, "2025-06-01", "2025-06-30")

	// A transaction owned by A, split: one part shared, one part A's, one part B's.
	id := f.txn(acct, "2025-06-10", -1001, "spend", "Shop", nil, &a)
	f.split(id, -501, nil)
	f.split(id, -300, nil)
	f.split(id, -200, nil)
	f.exec(`UPDATE txn_split SET shared = true WHERE txn_id = $1 AND amount_cents = -501`, id)
	f.exec(`UPDATE txn_split SET person_id = $2 WHERE txn_id = $1 AND amount_cents = -200`, id, b)

	per, total := f.partSums()
	eq(t, "total", total, -1001)
	// Shared -501 → -251 and -250 (one extra cent to somebody); A also has the inherited -300; B has -200.
	if got := per[a] + per[b]; got != -1001 {
		t.Fatalf("a+b = %d", got)
	}
	if d := per[a] - per[b]; d < -400 || d > 400 {
		t.Fatalf("shares look off: a=%d b=%d", per[a], per[b])
	}

	// A shared transaction with a split part that names nobody inherits "shared".
	id2 := f.txn(acct, "2025-06-12", -1000, "spend", "Rent", nil, nil)
	f.exec(`UPDATE txn SET shared = true WHERE id = $1`, id2)
	f.split(id2, -600, nil)
	f.split(id2, -400, nil)
	var n int
	if err := pool.QueryRow(f.ctx, `SELECT count(*) FROM txn_part WHERE txn_id = $1 AND shared`, id2).Scan(&n); err != nil {
		t.Fatal(err)
	}
	eq(t, "two parts × two people", n, 4)
}

func TestSharedHomeAgreesWithHouseholdAndPersonViews(t *testing.T) {
	pool := testdb.New(t)
	f := newHousehold(t, pool)
	a, b := f.person("A"), f.person("B")
	acct := f.account("Card", "credit", false)
	f.cover(acct, "2025-06-01", "2025-06-30")
	id := f.txn(acct, "2025-06-10", -10001, "spend", "Shop", nil, nil)
	f.exec(`UPDATE txn SET shared = true WHERE id = $1`, id)
	f.txn(acct, "2025-06-11", -2000, "spend", "Cafe", nil, &a)

	svc := f.service("2025-07-22")
	all, err := svc.Home(f.ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	ha, err := svc.Home(f.ctx, nil, &a)
	if err != nil {
		t.Fatal(err)
	}
	hb, err := svc.Home(f.ctx, nil, &b)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "household counts it once", all.Out.Cents, int64(12001))
	eq(t, "views add up to the household", ha.Out.Cents+hb.Out.Cents, all.Out.Cents)
	if d := ha.Out.Cents - 2000 - hb.Out.Cents; d < -1 || d > 1 {
		t.Fatalf("shared part should be split evenly: a=%d b=%d", ha.Out.Cents, hb.Out.Cents)
	}
}

// The previous release does not know the flag and can leave a person on a shared
// row (its cascade pass resets it to the primary holder). Shared must still win,
// so a rollback neither fails nor changes any total.
func TestSharedWinsOverAPersonLeftByAnOlderRelease(t *testing.T) {
	f := newHousehold(t, testdb.New(t))
	a, b := f.person("A"), f.person("B")
	acct := f.account("Card", "credit", false)
	f.cover(acct, "2025-06-01", "2025-06-30")
	id := f.txn(acct, "2025-06-10", -1001, "spend", "Shop", nil, &a)
	f.exec(`UPDATE txn SET shared = true WHERE id = $1`, id)
	per, total := f.partSums()
	eq(t, "total", total, int64(-1001))
	if per[a] == 0 || per[b] == 0 || per[a]+per[b] != -1001 {
		t.Fatalf("both people should hold a share: %v", per)
	}
}
