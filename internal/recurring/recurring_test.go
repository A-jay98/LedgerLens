package recurring

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/identity"
	"github.com/a-jay98/ledgerlens/internal/insights"
	"github.com/a-jay98/ledgerlens/internal/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Main(m)) }

// fx is a household with hand-written rows.
type fx struct {
	t    *testing.T
	pool *pgxpool.Pool
	hh   uuid.UUID
	ctx  context.Context
	acct uuid.UUID
	imp  uuid.UUID
	mer  map[string]uuid.UUID
	cat  map[string]uuid.UUID
	now  time.Time
}

func (f *fx) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.pool.Exec(context.Background(), sql, args...); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
}

func newFx(t *testing.T, pool *pgxpool.Pool, now string) *fx {
	t.Helper()
	f := &fx{t: t, pool: pool, hh: uuid.New(), acct: uuid.New(), mer: map[string]uuid.UUID{}, cat: map[string]uuid.UUID{}, now: d(now)}
	f.exec(`INSERT INTO household (id, name) VALUES ($1, 'H')`, f.hh)
	f.ctx = identity.WithPrincipal(t.Context(), &identity.Principal{Status: identity.StatusActive, HouseholdID: f.hh})
	f.exec(`INSERT INTO account (id, household_id, name, kind) VALUES ($1, $2, 'Card', 'credit')`, f.acct, f.hh)
	// root categories with the keys the seed gives them, and one child each
	for _, c := range [][3]string{{"home", "Home", "spend"}, {"subscriptions", "Subscriptions", "spend"}, {"food", "Food", "spend"}, {"income", "Income", "income"}} {
		f.cat[c[0]] = f.category(c[0], c[1], c[2], nil)
		f.cat[c[0]+".sub"] = f.category(c[0]+".sub", c[1]+" child", c[2], ptr(f.cat[c[0]]))
	}
	return f
}

func ptr[T any](v T) *T { return &v }

func (f *fx) category(key, name, kind string, parent *uuid.UUID) uuid.UUID {
	id := uuid.New()
	f.exec(`INSERT INTO category (id, household_id, parent_id, key, name, kind) VALUES ($1, $2, $3, $4, $5, $6)`, id, f.hh, parent, key, name, kind)
	return id
}

// cover adds a committed import covering the account over a period.
func (f *fx) cover(from, to string) {
	f.t.Helper()
	file, imp := uuid.New(), uuid.New()
	f.exec(`INSERT INTO statement_file (id, household_id, sha256, media_type, size_bytes, via) VALUES ($1, $2, $3, 'application/pdf', 1, 'web')`,
		file, f.hh, strings.Repeat("a", 32)+strings.ReplaceAll(file.String(), "-", ""))
	f.exec(`INSERT INTO import (id, household_id, file_id, account_id, status, period_start, period_end, forced_reason, committed_at)
	        VALUES ($1, $2, $3, $4, 'committed', $5, $6, 'test', now())`, imp, f.hh, file, f.acct, d(from), d(to))
	if f.imp == uuid.Nil {
		f.imp = imp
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

func (f *fx) txn(on string, cents int64, kind, merchant, cat string) uuid.UUID {
	f.t.Helper()
	id := uuid.New()
	var c *uuid.UUID
	if cat != "" {
		c = ptr(f.cat[cat])
	}
	f.exec(`INSERT INTO txn (id, household_id, account_id, import_id, fingerprint, posted_on, amount_cents, description, merchant_id, kind, category_id)
	        VALUES ($1, $2, $3, $4, ($1::uuid)::text, $5, $6, $7, $8, $9, $10)`, id, f.hh, f.acct, f.imp, d(on), cents, merchant, f.merchant(merchant), kind, c)
	return id
}

// monthly adds one charge a month on the given day from first to last (YYYY-MM).
func (f *fx) monthly(first, last string, day int, cents int64, kind, merchant, cat string) {
	f.t.Helper()
	for m := d(first + "-01"); !m.After(d(last + "-01")); m = m.AddDate(0, 1, 0) {
		f.txn(fmt.Sprintf("%s-%02d", m.Format("2006-01"), day), cents, kind, merchant, cat)
	}
}

func (f *fx) run() {
	f.t.Helper()
	if err := New(Config{Pool: f.pool, Now: func() time.Time { return f.now }}).Run(context.Background(), f.hh); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fx) svc() *Service { return New(Config{Pool: f.pool, Now: func() time.Time { return f.now }}) }

func (f *fx) bills() Bills {
	f.t.Helper()
	b, err := f.svc().Bills(f.ctx, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	return b
}

func find(t *testing.T, b Bills, name string) Series {
	t.Helper()
	for _, s := range b.Series {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no series %q in %+v", name, b.Series)
	return Series{}
}

func eq[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

// scenario is "today" 2025-07-20 with statements through the 20th.
func scenario(t *testing.T) *fx {
	f := newFx(t, testdb.New(t), "2025-07-20")
	f.cover("2024-07-01", "2025-07-20")
	f.monthly("2024-08", "2025-07", 1, -150000, "spend", "Landlord", "home.sub")
	f.monthly("2025-02", "2025-04", 5, -1549, "spend", "Streamer", "subscriptions.sub")
	f.monthly("2025-05", "2025-07", 5, -1699, "spend", "Streamer", "subscriptions.sub")
	f.monthly("2025-01", "2025-04", 10, -3000, "spend", "Gym", "subscriptions.sub") // stopped: ended
	f.monthly("2025-01", "2025-06", 1, -9000, "spend", "Insurer", "home.sub")       // July's is missing: missed
	f.monthly("2025-01", "2025-07", 15, 300000, "income", "Employer", "income.sub")
	f.monthly("2025-01", "2025-06", 28, -2000, "spend", "Phone", "home.sub") // due 28 Jul, still ahead
	for i, c := range []int64{-8000, -12500, -6000, -15000, -9900, -9500} {  // varying amounts, but a Home bill
		f.txn(fmt.Sprintf("2025-0%d-12", i+2), c, "spend", "Hydro", "home.sub")
	}
	for i, on := range []string{"2025-06-02", "2025-06-05", "2025-06-11", "2025-06-12", "2025-06-19", "2025-06-27", "2025-07-01", "2025-07-04", "2025-07-13"} {
		f.txn(on, -int64(3000+(i*2371)%9000), "spend", "Supermarket", "food.sub")
	}
	f.txn("2025-07-09", -50000, "spend", "OneOff", "")
	f.txn("2025-07-10", -120000, "transfer", "Landlord", "")
	f.txn("2025-06-10", -120000, "transfer", "Landlord", "")
	f.txn("2025-05-10", -120000, "transfer", "Landlord", "")
	return f
}

func TestRunDetectsTheScenario(t *testing.T) {
	f := scenario(t)
	f.run()
	b := f.bills()

	rent := find(t, b, "Landlord")
	eq(t, "rent kind", rent.Kind, KindBill)
	eq(t, "rent cadence", rent.Cadence, Monthly)
	eq(t, "rent amount", rent.Amount, int64(150000))
	eq(t, "rent next", rent.NextOn.Format("2006-01-02"), "2025-08-01")
	eq(t, "rent history", len(rent.History), 12)
	eq(t, "transfers are not rent", rent.Missed, false)

	st := find(t, b, "Streamer")
	eq(t, "streamer kind", st.Kind, KindSubscription)
	eq(t, "streamer amount", st.Amount, int64(1699))
	if st.Change == nil || *st.Change != 150 || st.ChangedOn.Format("2006-01-02") != "2025-05-05" {
		t.Errorf("price change = %v %v", st.Change, st.ChangedOn)
	}
	eq(t, "streamer min", st.Min, int64(1549))
	eq(t, "streamer max", st.Max, int64(1699))

	gym := find(t, b, "Gym")
	eq(t, "gym status", gym.Status, "ended")
	eq(t, "gym missed", gym.Missed, false)

	ins := find(t, b, "Insurer")
	eq(t, "insurer status", ins.Status, "active")
	eq(t, "insurer missed", ins.Missed, true)

	pay := find(t, b, "Employer")
	eq(t, "pay kind", pay.Kind, KindIncome)
	eq(t, "pay amount", pay.Amount, int64(300000))

	hydro := find(t, b, "Hydro")
	eq(t, "hydro kind", hydro.Kind, KindBill)
	eq(t, "hydro min", hydro.Min, int64(6000))
	eq(t, "hydro max", hydro.Max, int64(15000))

	for _, n := range []string{"Supermarket", "OneOff"} {
		for _, s := range b.Series {
			if s.Name == n {
				t.Errorf("%s detected as recurring", n)
			}
		}
	}

	// Monthly totals: bills = rent 1500 + insurer 90 + phone 20 + hydro 95 (last); subscriptions = streamer 16.99.
	eq(t, "fixed", b.FixedMonthly, int64(150000+9000+2000+9500))
	eq(t, "subscriptions", b.SubscriptionsMonthly, int64(1699))
	eq(t, "income", b.SteadyIncome, int64(300000))
	// Next 30 days (to 19 Aug): phone 28 Jul, rent 1 Aug, streamer 5 Aug, hydro 12 Aug; income is not a charge.
	var names []string
	for _, u := range b.Upcoming {
		names = append(names, u.Name)
	}
	eq(t, "upcoming", strings.Join(names, ","), "Phone,Landlord,Streamer,Hydro")

	// June's split: bills and the streamer are recurring; the supermarket is not.
	// July is only covered to the 20th, so the month to show is June.
	eq(t, "split month", b.Split.Month, "2025-06")
	eq(t, "split fixed", b.Split.Fixed, int64(150000+9000+2000+9900))
	eq(t, "split subs", b.Split.Subscriptions, int64(1699))
	var rest int64
	if err := f.pool.QueryRow(context.Background(), `SELECT -sum(amount_cents) FROM txn WHERE household_id = $1 AND merchant_id = $2 AND posted_on < '2025-07-01'`, f.hh, f.mer["Supermarket"]).Scan(&rest); err != nil {
		t.Fatal(err)
	}
	eq(t, "split flexible", b.Split.Flexible, rest)
}

func TestHomeAndBillsAgreeOnMissed(t *testing.T) {
	f := scenario(t)
	f.run()
	b := f.bills()
	var missed int
	for _, s := range b.Series {
		if s.Missed {
			missed++
		}
	}
	h, err := insights.New(insights.Config{Pool: f.pool, Now: func() time.Time { return f.now }}).Home(f.ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "missed on Bills", missed, 1)
	eq(t, "missed on Home", h.NeedsYou.MissedBills, missed)
	eq(t, "upcoming on Home is the first of Bills'", h.Upcoming[0].Name, b.Upcoming[0].Name)

	// A late statement is not a missed bill: with the statement stopping on 3 Jul, the 1 Jul bill is not yet missed.
	f.exec(`UPDATE import SET period_end = '2025-07-03' WHERE household_id = $1`, f.hh)
	b = f.bills()
	h, err = insights.New(insights.Config{Pool: f.pool, Now: func() time.Time { return f.now }}).Home(f.ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range b.Series {
		eq(t, s.Name+" missed without statements", s.Missed, false)
	}
	eq(t, "home missed without statements", h.NeedsYou.MissedBills, 0)
}

type row struct {
	Merchant, Kind, Cadence, Status string
	Last, Min, Max                  int64
	Next                            string
	N                               int
	Txns                            int
}

func snapshot(t *testing.T, f *fx) []row {
	t.Helper()
	rows, err := f.pool.Query(context.Background(), `
		SELECT m.display_name, s.kind, s.cadence, s.status, s.last_cents, s.min_cents, s.max_cents, s.next_on::text, s.occurrences,
		       (SELECT count(*) FROM recurring_txn rt WHERE rt.series_id = s.id)
		FROM recurring_series s JOIN merchant m ON m.id = s.merchant_id WHERE s.household_id = $1 ORDER BY 1, 3, 5`, f.hh)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.Merchant, &r.Kind, &r.Cadence, &r.Status, &r.Last, &r.Min, &r.Max, &r.Next, &r.N, &r.Txns); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func TestRunIsIdempotent(t *testing.T) {
	f := scenario(t)
	f.run()
	first := snapshot(t, f)
	var id1 uuid.UUID
	f.exec(`SELECT 1`)
	if err := f.pool.QueryRow(context.Background(), `SELECT id FROM recurring_series WHERE household_id = $1 ORDER BY id LIMIT 1`, f.hh).Scan(&id1); err != nil {
		t.Fatal(err)
	}
	f.run()
	f.run()
	second := snapshot(t, f)
	if fmt.Sprint(first) != fmt.Sprint(second) || len(first) < 6 {
		t.Fatalf("not idempotent:\n%v\n%v", first, second)
	}
	var id2 uuid.UUID
	if err := f.pool.QueryRow(context.Background(), `SELECT id FROM recurring_series WHERE household_id = $1 ORDER BY id LIMIT 1`, f.hh).Scan(&id2); err != nil {
		t.Fatal(err)
	}
	eq(t, "series keep their ids", id1, id2)
	for _, r := range first {
		eq(t, r.Merchant+" attaches every charge", r.Txns, r.N)
	}
}

func TestTwoSeriesAtOneMerchantKeepTheirIdentity(t *testing.T) {
	f := newFx(t, testdb.New(t), "2025-07-20")
	f.cover("2025-01-01", "2025-07-20")
	f.monthly("2025-03", "2025-07", 5, -1000, "spend", "Cloud", "subscriptions.sub")
	f.monthly("2025-03", "2025-07", 5, -5000, "spend", "Cloud", "subscriptions.sub")
	f.run()
	f.run()
	s := snapshot(t, f)
	if len(s) != 2 || s[0].Last == s[1].Last {
		t.Fatalf("series: %+v", s)
	}
}

func TestUserChoicesSurviveDetection(t *testing.T) {
	f := scenario(t)
	f.run()
	b := f.bills()
	st := find(t, b, "Streamer")
	hydro := find(t, b, "Hydro")
	ins := find(t, b, "Insurer")
	svc := f.svc()

	// Kind: the user's pick stays.
	if _, err := svc.UpdateRecurring(f.ctx, st.ID, Update{Kind: ptr(KindBill)}); err != nil {
		t.Fatal(err)
	}
	// Dismissed: kept, never counted, never re-detected as a new one.
	if _, err := svc.UpdateRecurring(f.ctx, hydro.ID, Update{Status: ptr("dismissed")}); err != nil {
		t.Fatal(err)
	}
	// Cancelled: kept until a new charge arrives.
	if _, err := svc.UpdateRecurring(f.ctx, ins.ID, Update{Status: ptr("cancelled")}); err != nil {
		t.Fatal(err)
	}
	f.run()
	b = f.bills()
	eq(t, "kind kept", find(t, b, "Streamer").Kind, KindBill)
	eq(t, "dismissed kept", find(t, b, "Hydro").Status, "dismissed")
	eq(t, "dismissed not re-detected", len(snapshot(t, f)), 7)
	eq(t, "cancelled kept", find(t, b, "Insurer").Status, "cancelled")
	eq(t, "cancelled is not missed", find(t, b, "Insurer").Missed, false)
	eq(t, "fixed excludes dismissed and cancelled", b.FixedMonthly, int64(150000+2000+1699))

	// A new charge on the cancelled one brings it back and flags it.
	f.now = d("2025-08-12")
	f.cover("2025-07-21", "2025-08-12")
	f.txn("2025-08-01", -9000, "spend", "Insurer", "home.sub")
	f.run()
	b = f.bills()
	got := find(t, b, "Insurer")
	eq(t, "reactivated status", got.Status, "active")
	eq(t, "reactivated flag", got.Reactivated, true)
	eq(t, "dismissed still dismissed", find(t, b, "Hydro").Status, "dismissed")

	// Acting on it clears the flag.
	if _, err := svc.UpdateRecurring(f.ctx, got.ID, Update{Status: ptr("active")}); err != nil {
		t.Fatal(err)
	}
	eq(t, "flag cleared", find(t, f.bills(), "Insurer").Reactivated, false)
}

func TestUpdateRecurringValidatesAndScopes(t *testing.T) {
	pool := testdb.New(t)
	a := newFx(t, pool, "2025-07-20")
	a.cover("2025-01-01", "2025-07-20")
	a.monthly("2025-03", "2025-07", 5, -1000, "spend", "Cloud", "subscriptions.sub")
	a.monthly("2025-03", "2025-07", 20, 5000, "income", "Pay", "income.sub")
	a.run()
	other := newFx(t, pool, "2025-07-20")
	other.cover("2025-01-01", "2025-07-20")
	other.monthly("2025-03", "2025-07", 5, -2000, "spend", "Cloud", "subscriptions.sub")
	other.run()
	if len(other.bills().Series) != 1 || len(a.bills().Series) != 2 {
		t.Fatal("households must not see each other's series")
	}
	cloud := find(t, a.bills(), "Cloud")
	pay := find(t, a.bills(), "Pay")
	svc := a.svc()

	for name, tc := range map[string]struct {
		ctx context.Context
		id  uuid.UUID
		in  Update
		st  int
	}{
		"other household":  {other.ctx, cloud.ID, Update{Status: ptr("cancelled")}, http.StatusNotFound},
		"unknown id":       {a.ctx, uuid.New(), Update{Status: ptr("cancelled")}, http.StatusNotFound},
		"empty":            {a.ctx, cloud.ID, Update{}, http.StatusBadRequest},
		"bad status":       {a.ctx, cloud.ID, Update{Status: ptr("ended")}, http.StatusBadRequest},
		"bad kind":         {a.ctx, cloud.ID, Update{Kind: ptr("salary")}, http.StatusBadRequest},
		"charge as income": {a.ctx, cloud.ID, Update{Kind: ptr(KindIncome)}, http.StatusBadRequest},
		"income as charge": {a.ctx, pay.ID, Update{Kind: ptr(KindBill)}, http.StatusBadRequest},
	} {
		_, err := svc.UpdateRecurring(tc.ctx, tc.id, tc.in)
		var ae *apperr.Error
		if e, ok := apperr.As(err); ok {
			ae = e
		}
		if ae == nil || ae.Status != tc.st {
			t.Errorf("%s: err = %v, want status %d", name, err, tc.st)
		}
	}
	if find(t, other.bills(), "Cloud").Status != "active" {
		t.Error("the other household's series changed")
	}
	if _, err := svc.UpdateRecurring(a.ctx, cloud.ID, Update{Kind: ptr(KindBill), Status: ptr("cancelled")}); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_event WHERE action = 'recurring.update' AND target_id = $1`, cloud.ID.String()).Scan(&n); err != nil {
		t.Fatal(err)
	}
	eq(t, "audit rows", n, 1)
	if _, err := svc.Bills(a.ctx, ptr(uuid.New())); err == nil {
		t.Error("an unknown person must be rejected")
	}
}
