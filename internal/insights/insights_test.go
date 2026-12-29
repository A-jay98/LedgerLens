package insights

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/testdb"
)

// main is the fixture the hand-computed numbers below refer to. All amounts are
// whole dollars so the arithmetic can be checked on paper.
//
//	months Jan..Jun 2025 are complete, July has data to the 20th (C1, C2) while
//	C3 covers all of July.
//	Food (top) has child Restaurants; Travel; Salary (key salary).
//	      groceries d5    restaurants d25   other
//	Jan   300             100
//	Feb   350             150
//	Mar   200             100
//	Apr   400             200               flight 900 (Travel, d15), gift +200 (no category, d10)
//	May   300             150
//	Jun   250             100               travel 100 (d15)
//	Jul   150 (d5)        50 (d12), 10 (d20) refund +120 Travel (d10)
//	Salary +3000 on the 1st of every month. Card payments and a transfer move money
//	between own accounts and must count for nothing.
type main struct {
	*fx
	svc                *Service
	c1, c2, c3         uuid.UUID
	p1, p2             uuid.UUID
	food, rest, travel uuid.UUID
	salary             uuid.UUID
	other              *fx // a second household with large numbers
}

func newMain(t *testing.T) *main {
	t.Helper()
	pool := testdb.New(t)
	f := newHousehold(t, pool)
	m := &main{fx: f}
	m.p1, m.p2 = f.person("One"), f.person("Two")
	m.food = f.category("food", "Food", "spend", nil)
	m.rest = f.category("", "Restaurants", "spend", &m.food)
	m.travel = f.category("travel", "Travel", "spend", nil)
	m.salary = f.category("income.salary", "Salary", "income", nil)
	m.c1, m.c2, m.c3 = f.account("Card", "credit", false), f.account("Chequing", "chequing", false), f.account("Savings", "savings", false)
	arch := f.account("Old", "credit", true)
	f.cover(arch, "2025-01-01", "2025-02-28") // archived accounts never hold a month back
	for _, a := range []uuid.UUID{m.c1, m.c2} {
		f.cover(a, "2025-01-01", "2025-06-30")
		f.cover(a, "2025-07-01", "2025-07-20")
	}
	f.cover(m.c3, "2025-03-01", "2025-07-31")

	groceries := []int64{300, 350, 200, 400, 300, 250}
	restaurants := []int64{100, 150, 100, 200, 150, 100}
	for i := range groceries {
		mo := "2025-0" + string(rune('1'+i)) + "-"
		f.txn(m.c2, mo+"01", d(3000), "income", "Payroll", &m.salary, &m.p1)
		f.txn(m.c1, mo+"05", -d(groceries[i]), "spend", "Grocer", &m.food, &m.p1)
		f.txn(m.c1, mo+"25", -d(restaurants[i]), "spend", "Diner", &m.rest, &m.p2)
		f.txn(m.c2, mo+"28", -d(1000), "card_payment", "Card payment", nil, nil)
		f.txn(m.c1, mo+"28", d(1000), "card_payment", "Card payment", nil, nil)
	}
	f.txn(m.c1, "2025-04-15", -d(900), "spend", "Airline", &m.travel, &m.p1)
	f.txn(m.c2, "2025-04-10", d(200), "income", "Aunt", nil, &m.p1)
	f.txn(m.c1, "2025-06-15", -d(100), "spend", "Hotel", &m.travel, &m.p1)

	f.txn(m.c2, "2025-07-01", d(3000), "income", "Payroll", &m.salary, &m.p1)
	f.txn(m.c1, "2025-07-05", -d(150), "spend", "Grocer", &m.food, &m.p1)
	f.txn(m.c1, "2025-07-10", d(120), "refund", "Airline", &m.travel, &m.p1)
	f.txn(m.c1, "2025-07-12", -d(50), "spend", "Diner", &m.rest, &m.p2)
	f.txn(m.c2, "2025-07-15", -d(500), "card_payment", "Card payment", nil, nil)
	f.txn(m.c1, "2025-07-15", d(500), "card_payment", "Card payment", nil, nil)
	f.txn(m.c2, "2025-07-16", -d(200), "transfer", "Move", nil, nil)
	f.txn(m.c3, "2025-07-16", d(200), "transfer", "Move", nil, nil)
	f.txn(m.c1, "2025-07-20", -d(10), "spend", "Coffee", &m.rest, &m.p2)

	// A second household whose numbers would show up anywhere a filter is missing.
	o := newHousehold(t, pool)
	oc, oa := o.category("food", "Food", "spend", nil), o.account("Card", "credit", false)
	o.cover(oa, "2025-01-01", "2025-07-31")
	for _, mo := range []string{"2025-05-10", "2025-06-10", "2025-07-10"} {
		o.txn(oa, mo, -d(99999), "spend", "Big", &oc, nil)
	}
	m.other = o
	m.svc = f.service("2025-07-22")
	return m
}

func eq[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

func eqPtr(t *testing.T, what string, got *int64, want int64) {
	t.Helper()
	if got == nil {
		t.Errorf("%s absent, want %d", what, want)
		return
	}
	eq(t, what, *got, want)
}

func eqSlice(t *testing.T, what string, got, want []int64) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

func TestMonths(t *testing.T) {
	m := newMain(t)
	l, err := m.svc.Months(m.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, mi := range l.Months {
		names = append(names, mi.Month)
	}
	if !slices.Equal(names, []string{"2025-01", "2025-02", "2025-03", "2025-04", "2025-05", "2025-06", "2025-07"}) {
		t.Fatalf("months = %v", names)
	}
	for _, mi := range l.Months[:6] {
		if !mi.Complete || len(mi.MissingAccountIDs) != 0 {
			t.Errorf("%s: complete=%v missing=%v", mi.Month, mi.Complete, mi.MissingAccountIDs)
		}
	}
	// The archived account and, before March, the savings account do not count.
	eq(t, "jan through", l.Months[0].CoveredThrough.Format("2006-01-02"), "2025-01-31")
	jul := l.Months[6]
	if jul.Complete {
		t.Error("July should be incomplete")
	}
	want := []uuid.UUID{m.c1, m.c2}
	slices.SortFunc(want, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	if !slices.Equal(jul.MissingAccountIDs, want) {
		t.Errorf("missing = %v, want %v", jul.MissingAccountIDs, want)
	}
	eq(t, "jul through", jul.CoveredThrough.Format("2006-01-02"), "2025-07-20")
	// The savings account reaches the end of July, so July is the default.
	eq(t, "default", l.Default, "2025-07")
}

func TestDefaultMonthIsLatestCoveredByAnAccount(t *testing.T) {
	f := newHousehold(t, testdb.New(t))
	a, b := f.account("A", "credit", false), f.account("B", "chequing", false)
	f.cover(a, "2025-01-01", "2025-03-31")
	f.cover(b, "2025-01-01", "2025-03-20")
	f.txn(a, "2025-03-05", -d(10), "spend", "X", nil, nil)
	f.txn(a, "2025-04-02", -d(10), "spend", "X", nil, nil) // a transaction past every statement's end
	l, err := f.service("2025-04-10").Months(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "default", l.Default, "2025-03") // A reaches 31 March; April has no coverage at all
	eq(t, "mar complete", l.Months[0].Complete, false)
	eq(t, "mar missing", len(l.Months[0].MissingAccountIDs), 1)
}

func TestHomeJulyIncompleteMonth(t *testing.T) {
	m := newMain(t)
	h, err := m.svc.Home(m.ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "month", h.Month, "2025-07")
	eq(t, "complete", h.Complete, false)
	// In: salary only. Out: 150+50+10 food minus the 120 refund; the card payments
	// and the transfer count for nothing.
	eq(t, "in", h.In.Cents, d(3000))
	eqPtr(t, "in usual", h.In.Usual, d(3000))
	eq(t, "out", h.Out.Cents, d(90))
	eqPtr(t, "out usual", h.Out.Usual, d(450)) // median(400,500,300,1500,450,450) = (450+450)/2
	eqSlice(t, "out history", h.Out.History, []int64{d(400), d(500), d(300), d(1500), d(450), d(450), d(90)})
	eq(t, "kept", h.Kept.Cents, d(2910))
	eqPtr(t, "kept usual", h.Kept.Usual, d(2550)) // median(2600,2500,2700,1700,2550,2550)
	eqSlice(t, "in history", h.In.History, []int64{d(3000), d(3000), d(3000), d(3200), d(3000), d(3000), d(3000)})

	// Pace: data reaches the 20th. Spending through the 20th in Jan..Jun is
	// 300, 350, 200, 1300 (groceries + flight), 300, 350 -> median (300+350)/2.
	eq(t, "day", h.Pace.Day, 20)
	eq(t, "days", h.Pace.DaysInMonth, 31)
	eq(t, "spent", h.Pace.SpentCents, d(90))
	eqPtr(t, "usual by day", h.Pace.UsualByDay, d(325))
	eqPtr(t, "usual month", h.Pace.UsualMonth, d(450))
	eqPtr(t, "projected", h.Pace.Projected, 12462) // 9000 * 45000 / 32500 = 12461.5 -> 12462

	// Categories: Food 210 (usual median(400,500,300,600,450,350)=425; through the 20th
	// median of groceries 200,250,300,300,350,400 = 300), Travel -120 (usual 0).
	if len(h.Categories) != 2 {
		t.Fatalf("categories = %+v", h.Categories)
	}
	f, tr := h.Categories[0], h.Categories[1]
	eq(t, "food id", *f.ID, m.food)
	eq(t, "food", f.Cents, d(210))
	eqPtr(t, "food usual", f.Usual, d(425))
	eqPtr(t, "food usual by day", f.UsualByDay, d(300))
	eq(t, "travel id", *tr.ID, m.travel)
	eq(t, "travel (refund larger than its spend)", tr.Cents, -d(120))
	eqPtr(t, "travel usual", tr.Usual, 0)

	eq(t, "wins on an incomplete month", len(h.Wins), 0)
	eq(t, "streak", h.UnderUsualStreak, 0) // June 450 is not under its usual 450
	eq(t, "upcoming", len(h.Upcoming), 0)
	eq(t, "needs you", h.NeedsYou, NeedsYou{})
}

func TestHomeJuneCompleteMonthAndWins(t *testing.T) {
	m := newMain(t)
	h, err := m.svc.Home(m.ctx, ptrTo("2025-06"), nil)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "complete", h.Complete, true)
	eq(t, "out", h.Out.Cents, d(450))
	eqPtr(t, "out usual", h.Out.Usual, d(450)) // median(400,500,300,1500,450)
	eq(t, "day", h.Pace.Day, 30)
	eqPtr(t, "usual by day", h.Pace.UsualByDay, d(450))
	eq(t, "no projection after month end", h.Pace.Projected == nil, true)
	// Food 350 is below May 450 and April 600 but not March 300: lowest in 3 months,
	// saving 450 - 350 = 100 against the cheaper of the two it beat.
	if len(h.Wins) != 1 {
		t.Fatalf("wins = %+v", h.Wins)
	}
	w := h.Wins[0]
	eq(t, "win category", w.CategoryID, m.food)
	eq(t, "win reason", w.Reason, WinLowestInMonths)
	eq(t, "win months", w.Months, 3)
	eq(t, "win saved", w.SavedCents, d(100))
}

func TestHomePerson(t *testing.T) {
	m := newMain(t)
	two, err := m.svc.Home(m.ctx, nil, &m.p2)
	if err != nil {
		t.Fatal(err)
	}
	// Person two bought the restaurants only: 50 + 10 in July.
	eq(t, "p2 out", two.Out.Cents, d(60))
	eq(t, "p2 in", two.In.Cents, 0)
	eqPtr(t, "p2 out usual", two.Out.Usual, d(125)) // median(100,150,100,200,150,100)
	eqSlice(t, "p2 history", two.Out.History, []int64{d(100), d(150), d(100), d(200), d(150), d(100), d(60)})
	// The pace day is how far the data reaches, whoever bought.
	eq(t, "p2 day", two.Pace.Day, 20)
	one, err := m.svc.Home(m.ctx, nil, &m.p1)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "p1 out", one.Out.Cents, d(30)) // groceries 150 less the refund 120
	eq(t, "p1 in", one.In.Cents, d(3000))
}

func TestOtherHouseholdAndPersonScope(t *testing.T) {
	m := newMain(t)
	// The other household spent 999.99 a month; none of it may appear here.
	h, err := m.svc.Home(m.ctx, ptrTo("2025-06"), nil)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "out", h.Out.Cents, d(450))
	// A person of another household is refused, not treated as "nobody".
	other := m.other.person("Stranger")
	for name, call := range map[string]func() error{
		"home":   func() error { _, err := m.svc.Home(m.ctx, nil, &other); return err },
		"flow":   func() error { _, err := m.svc.Flow(m.ctx, nil, &other); return err },
		"trends": func() error { _, err := m.svc.Trends(m.ctx, nil, &other); return err },
	} {
		var ae *apperr.Error
		if err := call(); !errors.As(err, &ae) || ae.Code != apperr.CodeInvalidValue {
			t.Errorf("%s with a stranger: %v", name, err)
		}
	}
	// And the other household sees only its own.
	oh, err := m.svc.Home(m.other.ctx, ptrTo("2025-06"), nil)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "other out", oh.Out.Cents, d(99999))
}

func TestHomeUpcomingAndMissedBills(t *testing.T) {
	m := newMain(t)
	m.series(m.c1, "Landlord", "bill", "active", -d(1500), "2025-07-28")      // due in 6 days
	m.series(m.c1, "Streamer", "subscription", "active", -1099, "2025-08-30") // beyond 30 days
	m.series(m.c1, "Gym", "subscription", "active", -d(30), "2025-07-01")     // 21 days late: missed
	m.series(m.c1, "Phone", "bill", "active", -d(50), "2025-07-19")           // 3 days late: within grace
	m.series(m.c1, "Old", "bill", "cancelled", -d(10), "2025-07-25")          // cancelled
	m.series(m.c2, "Wages", "income", "active", d(3000), "2025-07-30")        // income is not a charge
	h, err := m.svc.Home(m.ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Upcoming) != 1 || h.Upcoming[0].Name != "Landlord" || h.Upcoming[0].Cents != d(1500) || h.Upcoming[0].On.Format("2006-01-02") != "2025-07-28" {
		t.Fatalf("upcoming = %+v", h.Upcoming)
	}
	eq(t, "missed", h.NeedsYou.MissedBills, 1)
}

func TestHomeNeedsYou(t *testing.T) {
	m := newMain(t)
	m.exec(`UPDATE txn SET review = 'new_merchant' WHERE household_id = $1 AND merchant_id = $2`, m.hh, m.merchant("Grocer"))
	file := uuid.New()
	m.exec(`INSERT INTO statement_file (id, household_id, sha256, media_type, size_bytes, via) VALUES ($1, $2, repeat('b', 64), 'application/pdf', 1, 'web')`, file, m.hh)
	m.exec(`INSERT INTO import (id, household_id, file_id, status, problem) VALUES ($1, $2, $3, 'needs_input', 'unknown_layout')`, uuid.New(), m.hh, file)
	// A held import of the other household and a discarded one of this must not count.
	m.exec(`INSERT INTO statement_file (id, household_id, sha256, media_type, size_bytes, via) VALUES ($1, $2, repeat('c', 64), 'application/pdf', 1, 'web')`, uuid.New(), m.hh)
	svc := New(Config{Pool: m.pool, Now: m.svc.now, DueStatements: func(_ context.Context, hh uuid.UUID) (int, error) {
		if hh != m.hh {
			t.Errorf("due statements asked about another household")
		}
		return 2, nil
	}})
	h, err := svc.Home(m.ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "review", h.NeedsYou.Review, 7) // seven grocery transactions, Jan..Jul
	eq(t, "due", h.NeedsYou.DueStatements, 2)
	eq(t, "uncertain", h.UncertainCents, d(150)) // July's grocery charge waits in Review
}

func TestFlowJuly(t *testing.T) {
	m := newMain(t)
	f, err := m.svc.Flow(m.ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "month", f.Month, "2025-07")
	eq(t, "income", f.IncomeCents, d(3000))
	eq(t, "spent", f.SpentCents, d(90))
	if len(f.Income) != 1 || f.Income[0].Name != "Salary" || f.Income[0].Cents != d(3000) || *f.Income[0].PersonID != m.p1 {
		t.Fatalf("income = %+v", f.Income)
	}
	// Direct spend per category, biggest first; the refund leaves Travel negative.
	want := []FlowCategory{{&m.food, d(150)}, {&m.rest, d(60)}, {&m.travel, -d(120)}}
	if len(f.Categories) != 3 {
		t.Fatalf("categories = %+v", f.Categories)
	}
	for i, w := range want {
		eq(t, "category id", *f.Categories[i].CategoryID, *w.CategoryID)
		eq(t, "category cents", f.Categories[i].Cents, w.Cents)
	}
	// Only the card spent; its biggest top-level category is Food (210 with Restaurants).
	if len(f.Accounts) != 1 || f.Accounts[0].AccountID != m.c1 || f.Accounts[0].Cents != d(90) || *f.Accounts[0].TopCategoryID != m.food {
		t.Fatalf("accounts = %+v", f.Accounts)
	}
	// Person two: the restaurants only.
	p2, err := m.svc.Flow(m.ctx, nil, &m.p2)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "p2 spent", p2.SpentCents, d(60))
	eq(t, "p2 income", p2.IncomeCents, 0)
}

func TestFlowSplitsGoToTheirOwnCategories(t *testing.T) {
	f := newHousehold(t, testdb.New(t))
	food, travel := f.category("", "Food", "spend", nil), f.category("", "Travel", "spend", nil)
	a := f.account("Card", "credit", false)
	f.cover(a, "2025-03-01", "2025-03-31")
	// One 100 purchase, 60 groceries and 40 travel; and an unsplit 25 with no category.
	big := f.txn(a, "2025-03-05", -d(100), "spend", "Mart", &food, nil)
	f.split(big, -d(60), &food)
	f.split(big, -d(40), &travel)
	f.txn(a, "2025-03-06", -d(25), "spend", "Mystery", nil, nil)
	fl, err := f.service("2025-04-01").Flow(f.ctx, ptrTo("2025-03"), nil)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "spent", fl.SpentCents, d(125))
	got := map[uuid.UUID]int64{}
	uncategorised := int64(0)
	for _, c := range fl.Categories {
		if c.CategoryID == nil {
			uncategorised = c.Cents
			continue
		}
		got[*c.CategoryID] = c.Cents
	}
	eq(t, "food", got[food], d(60))
	eq(t, "travel", got[travel], d(40))
	eq(t, "uncategorised", uncategorised, d(25))
	// Homes's month totals use the same parts.
	h, err := f.service("2025-04-01").Home(f.ctx, ptrTo("2025-03"), nil)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "out", h.Out.Cents, d(125))
}

func TestTrends(t *testing.T) {
	m := newMain(t)
	tr, err := m.svc.Trends(m.ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.Months) != 7 {
		t.Fatalf("months = %d, want only those with data", len(tr.Months))
	}
	apr := tr.Months[3]
	eq(t, "apr", apr.Month, "2025-04")
	eq(t, "apr in", apr.In, d(3200))
	eq(t, "apr one-off in", apr.OneOffIn, d(200)) // the gift; salary is never a one-off
	eq(t, "apr out", apr.Out, d(1500))
	eq(t, "apr one-off out", apr.OneOffOut, d(900)) // the flight is over the 500 floor and Travel's median is 0
	eq(t, "apr kept", apr.Kept, d(1700))
	eqPtr(t, "apr steady in", apr.SteadyIn, d(3000))
	eqPtr(t, "apr steady out", apr.SteadyOut, d(450)) // median(400,500,300,600)
	eq(t, "jan steady needs two months", tr.Months[0].SteadyIn == nil && tr.Months[0].SteadyOut == nil, true)
	eqPtr(t, "feb steady out", tr.Months[1].SteadyOut, d(450)) // median(400,500)
	eqPtr(t, "mar steady out", tr.Months[2].SteadyOut, d(400)) // median(400,500,300)
	eqPtr(t, "jun steady out", tr.Months[5].SteadyOut, d(450)) // median(400,500,300,600,450,450)
	jul := tr.Months[6]
	eq(t, "jul complete", jul.Complete, false)
	eq(t, "jul in", jul.In, d(3000))
	eq(t, "jul out", jul.Out, d(90))
	eq(t, "jul one-off out", jul.OneOffOut, 0)
	eq(t, "jul kept", jul.Kept, d(2910))
	eqPtr(t, "jul steady out is that of the last complete months", jul.SteadyOut, d(450))

	if len(tr.Categories) != 2 {
		t.Fatalf("categories = %+v", tr.Categories)
	}
	food, travel := tr.Categories[0], tr.Categories[1]
	eq(t, "food id", *food.ID, m.food)
	eqSlice(t, "food", food.Cents, []int64{d(400), d(500), d(300), d(600), d(450), d(350), d(210)})
	eqPtr(t, "food usual", food.Usual, d(425))
	eq(t, "travel id", *travel.ID, m.travel)
	eqSlice(t, "travel", travel.Cents, []int64{0, 0, 0, d(900), 0, d(100), -d(120)})
	eqPtr(t, "travel usual", travel.Usual, 0)

	// A shorter window keeps the steady values computed over the whole history.
	short, err := m.svc.Trends(m.ctx, ptrTo(3), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(short.Months) != 3 || short.Months[0].Month != "2025-05" {
		t.Fatalf("short months = %+v", short.Months)
	}
	eqPtr(t, "may steady out", short.Months[0].SteadyOut, d(450))
	eqSlice(t, "short food", short.Categories[0].Cents, []int64{d(450), d(350), d(210)})
	for _, bad := range []int{2, 37} {
		var ae *apperr.Error
		if _, err := m.svc.Trends(m.ctx, &bad, nil); !errors.As(err, &ae) || ae.Code != apperr.CodeInvalidValue {
			t.Errorf("months=%d: %v", bad, err)
		}
	}
}

func TestOneOffRules(t *testing.T) {
	f := newHousehold(t, testdb.New(t))
	home, health := f.category("", "Home", "spend", nil), f.category("", "Health", "spend", nil)
	pay, other := f.category("income.salary", "Salary", "income", nil), f.category("", "Side work", "income", nil)
	a := f.account("Chequing", "chequing", false)
	f.cover(a, "2025-01-01", "2025-04-30")
	for _, mo := range []string{"01", "02", "03"} {
		f.txn(a, "2025-"+mo+"-03", -d(400), "spend", "Hardware", &home, nil)
		f.txn(a, "2025-"+mo+"-01", d(2000), "income", "Payroll", &pay, nil)
	}
	f.txn(a, "2025-04-03", -d(700), "spend", "Hardware", &home, nil) // over 500 but under 2 x median 400 = 800
	f.txn(a, "2025-04-04", -d(900), "spend", "Hardware", &home, nil) // over both
	f.txn(a, "2025-04-01", d(2000), "income", "Payroll", &pay, nil)
	f.txn(a, "2025-02-09", -d(800), "spend", "Dentist", &health, nil) // one-off: no series, median 0, over the floor
	rent := f.txn(a, "2025-04-09", -d(800), "spend", "Insurer", &health, nil)
	f.series(a, "Insurer", "bill", "active", -d(800), "2025-05-09", rent) // in a series, so not a one-off
	f.txn(a, "2025-03-15", d(700), "income", "Client", &other, nil)       // not salary, no series: a one-off
	f.txn(a, "2025-03-16", d(300), "income", "Tax office", nil, nil)      // uncategorised income too
	famRent := f.txn(a, "2025-02-20", d(250), "income", "Lodger", &other, nil)
	f.series(a, "Lodger", "income", "active", d(250), "2025-03-20", famRent) // recurring income: not a one-off

	tr, err := f.service("2025-05-02").Trends(f.ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.Months) != 4 {
		t.Fatalf("months = %+v", tr.Months)
	}
	eq(t, "jan out one-off", tr.Months[0].OneOffOut, 0)
	eq(t, "feb out one-off", tr.Months[1].OneOffOut, d(800))
	eq(t, "mar out one-off", tr.Months[2].OneOffOut, 0)
	eq(t, "apr out one-off", tr.Months[3].OneOffOut, d(900)) // 700 is under 2 x 400; 800 insurance is recurring
	eq(t, "mar in one-off", tr.Months[2].OneOffIn, d(1000))
	eq(t, "feb in one-off", tr.Months[1].OneOffIn, 0)
	eq(t, "feb in", tr.Months[1].In, d(2250))
	eqPtr(t, "mar steady in", tr.Months[2].SteadyIn, d(2000)) // median(2000, 2250, 3000-1000)
}

func TestNoData(t *testing.T) {
	f := newHousehold(t, testdb.New(t))
	svc := f.service("2025-07-22")
	l, err := svc.Months(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Months) != 0 || l.Default != "" || l.Months == nil {
		t.Fatalf("months = %+v", l)
	}
	h, err := svc.Home(f.ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "month falls back to the current one", h.Month, "2025-07")
	eq(t, "out", h.Out.Cents, 0)
	eq(t, "usual", h.Out.Usual == nil, true)
	eqSlice(t, "history", h.Out.History, []int64{0})
	eq(t, "day", h.Pace.Day, 0)
	eq(t, "categories", h.Categories != nil && len(h.Categories) == 0, true)
	eq(t, "wins", h.Wins != nil && len(h.Wins) == 0, true)
	eq(t, "upcoming", h.Upcoming != nil, true)
	fl, err := svc.Flow(f.ctx, nil, nil)
	if err != nil || fl.Income == nil || fl.Categories == nil || fl.Accounts == nil {
		t.Fatalf("flow = %+v, %v", fl, err)
	}
	tr, err := svc.Trends(f.ctx, nil, nil)
	if err != nil || tr.Months == nil || tr.Categories == nil || len(tr.Months) != 0 {
		t.Fatalf("trends = %+v, %v", tr, err)
	}
}

func TestOneMonthOfData(t *testing.T) {
	f := newHousehold(t, testdb.New(t))
	food := f.category("", "Food", "spend", nil)
	a := f.account("Card", "credit", false)
	f.cover(a, "2025-06-01", "2025-06-30")
	f.txn(a, "2025-06-04", -d(80), "spend", "Grocer", &food, nil)
	f.txn(a, "2025-06-20", -d(20), "spend", "Grocer", &food, nil)
	f.txn(a, "2025-06-01", d(1000), "income", "Payroll", nil, nil)
	svc := f.service("2025-07-02")
	h, err := svc.Home(f.ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "month", h.Month, "2025-06")
	eq(t, "complete", h.Complete, true)
	eq(t, "out", h.Out.Cents, d(100))
	eq(t, "no usual with one month", h.Out.Usual == nil && h.In.Usual == nil && h.Kept.Usual == nil, true)
	eq(t, "no usual by day", h.Pace.UsualByDay == nil && h.Pace.UsualMonth == nil && h.Pace.Projected == nil, true)
	eqSlice(t, "history is just this month", h.Out.History, []int64{d(100)})
	eq(t, "no wins", len(h.Wins), 0)
	eq(t, "category usual", h.Categories[0].Usual == nil, true)
	tr, err := svc.Trends(f.ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.Months) != 1 || tr.Months[0].SteadyIn != nil || tr.Categories[0].Usual != nil {
		t.Fatalf("trends = %+v", tr)
	}
}

func TestProjectionOnlyFromDayFive(t *testing.T) {
	f := newHousehold(t, testdb.New(t))
	a := f.account("Card", "credit", false)
	for _, mo := range []string{"01", "02"} {
		f.cover(a, "2025-"+mo+"-01", map[string]string{"01": "2025-01-31", "02": "2025-02-28"}[mo])
		f.txn(a, "2025-"+mo+"-02", -d(100), "spend", "X", nil, nil)
		f.txn(a, "2025-"+mo+"-10", -d(100), "spend", "X", nil, nil)
	}
	f.cover(a, "2025-03-01", "2025-03-04")
	f.txn(a, "2025-03-02", -d(100), "spend", "X", nil, nil)
	f.txn(a, "2025-03-04", -d(50), "spend", "X", nil, nil)
	svc := f.service("2025-03-05")
	march := ptrTo("2025-03")
	h, err := svc.Home(f.ctx, march, nil)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "day", h.Pace.Day, 4)
	eq(t, "no projection before day 5", h.Pace.Projected == nil, true)
	eqPtr(t, "usual by day", h.Pace.UsualByDay, d(100)) // Jan and Feb both 100 by the 4th
	f.txn(a, "2025-03-05", -d(10), "spend", "X", nil, nil)
	h, err = svc.Home(f.ctx, march, nil)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "day", h.Pace.Day, 5)
	eqPtr(t, "projected", h.Pace.Projected, 32000) // 160 spent / 100 usual by day 5 * 200 usual month
}
