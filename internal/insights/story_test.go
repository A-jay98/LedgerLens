package insights

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/identity"
	"github.com/a-jay98/ledgerlens/internal/testdb"
)

// storyHH: complete months 2025-01..03, income $2000, spending $1000, $900, $800.
type storyHH struct {
	*fx
	acct, food, salary uuid.UUID
	svc                *Service
}

func (g *storyHH) player(name string) (uuid.UUID, context.Context) {
	user, person := uuid.New(), uuid.New()
	g.exec(`INSERT INTO app_user (id, display_name) VALUES ($1, $2)`, user, name)
	g.exec(`INSERT INTO person (id, household_id, user_id, display_name) VALUES ($1, $2, $3, $4)`, person, g.hh, user, name)
	return person, identity.WithPrincipal(g.t.Context(), &identity.Principal{UserID: user, Status: identity.StatusActive, HouseholdID: g.hh})
}

func buildStory(t *testing.T) *storyHH {
	t.Helper()
	f := newHousehold(t, testdb.New(t))
	g := &storyHH{fx: f}
	g.acct = f.account("Chequing", "chequing", false)
	g.food = f.category("food", "Food", "spend", nil)
	g.salary = f.category("income.salary", "Salary", "income", nil)
	for i, spent := range []int64{1000, 900, 800} {
		mo := fmt.Sprintf("2025-%02d", i+1)
		f.statement(g.acct, mo, 1)
		f.txn(g.acct, mo+"-01", d(2000), "income", "Payroll", &g.salary, nil)
		f.txn(g.acct, mo+"-10", -d(spent), "spend", "Grocer", &g.food, nil)
	}
	g.svc = f.service("2025-04-03")
	return g
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != code {
		t.Fatalf("err = %v, want code %s", err, code)
	}
}

func TestStoryHidesGuessesUntilYouHaveGuessed(t *testing.T) {
	g := buildStory(t)
	_, ana := g.player("Ana")
	_, ben := g.player("Ben")
	month := "2025-03" // actual $800

	st, err := g.svc.Story(ana, nil)
	if err != nil || st.Month != month || st.Status != "ready" {
		t.Fatalf("default story = %+v, %v", st, err)
	}
	if st.ActualCents != nil || st.Offers == nil || len(st.Offers) != 0 || st.KeptCents != nil {
		t.Fatalf("numbers shown before guessing: %+v", st)
	}

	// Ben guesses first; Ana still sees nothing of it.
	if _, err := g.svc.GuessStory(ben, month, d(790)); err != nil {
		t.Fatal(err)
	}
	st, _ = g.svc.Story(ana, &month)
	if len(st.Others) != 1 || !st.Others[0].Guessed || st.Others[0].GuessCents != nil || st.Verdict != "pending" {
		t.Fatalf("partner's guess leaked: %+v", st.Others)
	}

	// Ana guesses; now both are visible and Ben was closer.
	st, err = g.svc.GuessStory(ana, month, d(850))
	if err != nil {
		t.Fatal(err)
	}
	if st.ActualCents == nil || *st.ActualCents != d(800) || st.Verdict != "decided" || st.WinnerPersonID == nil || *st.WinnerPersonID != st.Others[0].PersonID {
		t.Fatalf("verdict = %+v", st)
	}
	if *st.Me.OffCents != d(50) || *st.Others[0].OffCents != d(10) || *st.Others[0].GuessCents != d(790) {
		t.Fatalf("offs = %+v / %+v", st.Me, st.Others[0])
	}
	if len(st.Offers) == 0 {
		t.Fatal("no dares offered after guessing")
	}
	// A guess is final.
	_, err = g.svc.GuessStory(ana, month, d(800))
	wantCode(t, err, apperr.CodeConflict)
	// Ben sees Ana's guess too.
	bs, _ := g.svc.Story(ben, &month)
	if bs.Others[0].GuessCents == nil || *bs.Others[0].GuessCents != d(850) {
		t.Fatalf("ben sees %+v", bs.Others[0])
	}
}

func TestStoryTieAndSoloAndSkip(t *testing.T) {
	g := buildStory(t)
	_, ana := g.player("Ana")
	month := "2025-03"
	// Alone: no contest, but the guess is still scored.
	st, err := g.svc.GuessStory(ana, month, d(805))
	if err != nil || st.Verdict != "pending" || len(st.Others) != 0 || *st.Me.OffCents != d(5) {
		t.Fatalf("solo = %+v, %v", st, err)
	}
	// Skipping: finish without a guess shows the numbers but no dare can be picked.
	_, ben := g.player("Ben")
	if _, err := g.svc.FinishStory(ben, month, ptrTo(DareUnderTotal)); err == nil {
		t.Fatal("dare without a guess accepted")
	}
	st, err = g.svc.FinishStory(ben, month, nil)
	if err != nil || st.Status != "finished" || st.ActualCents == nil {
		t.Fatalf("skip = %+v, %v", st, err)
	}
	// Ben skipped, so he sees Ana's guess, which has no rival: still pending.
	if st.Others[0].GuessCents == nil || st.Verdict != "pending" {
		t.Fatalf("after skip: %+v", st)
	}
	// A skipped story cannot be guessed afterwards.
	_, err = g.svc.GuessStory(ben, month, d(1))
	wantCode(t, err, apperr.CodeConflict)

	// Two equal distances tie.
	_, cy := g.player("Cy")
	g.exec(`INSERT INTO story_play (household_id, month, person_id, guess_cents, guessed_at)
	        SELECT $1, '2025-03-01', id, $2, now() FROM person WHERE display_name = 'Cy' AND household_id = $1`, g.hh, d(795))
	st, _ = g.svc.Story(cy, &month)
	if st.Verdict != "tie" {
		t.Fatalf("verdict for Cy = %s", st.Verdict)
	}
	st, _ = g.svc.Story(ana, &month)
	if st.Verdict != "tie" {
		t.Fatalf("verdict = %s, want tie ($805 and $795 are both $5 off)", st.Verdict)
	}
}

func TestStoryNotReadyShowsNoNumbers(t *testing.T) {
	g := buildStory(t)
	_, ana := g.player("Ana")
	// April has a transaction but its statement has not arrived.
	g.txn(g.acct, "2025-04-02", -d(50), "spend", "Grocer", &g.food, nil)
	month := "2025-04"
	st, err := g.svc.Story(ana, &month)
	if err != nil || st.Status != "not_ready" || st.ActualCents != nil || len(st.MissingAccountIDs) != 1 {
		t.Fatalf("story = %+v, %v", st, err)
	}
	_, err = g.svc.GuessStory(ana, month, d(100))
	wantCode(t, err, apperr.CodeConflict)
	empty := "2024-01"
	if st, err = g.svc.Story(ana, &empty); err != nil || st.Status != "not_ready" {
		t.Fatalf("month without data: %+v, %v", st, err)
	}
}

func TestStoryUncertainMonthCrownsNoWinner(t *testing.T) {
	g := buildStory(t)
	_, ana := g.player("Ana")
	_, ben := g.player("Ben")
	// $300 of March's $800 still waits in Review.
	id := g.txn(g.acct, "2025-03-15", -d(300), "spend", "Costco", nil, nil)
	g.exec(`UPDATE txn SET review = 'new_merchant' WHERE id = $1`, id)
	month := "2025-03" // actual now $1100
	if _, err := g.svc.GuessStory(ana, month, d(1000)); err != nil {
		t.Fatal(err)
	}
	st, err := g.svc.GuessStory(ben, month, d(1090))
	if err != nil {
		t.Fatal(err)
	}
	if !st.Approximate || st.InFocusPct != 72 || st.Verdict != "unsure" || st.WinnerPersonID != nil {
		t.Fatalf("story = %+v", st)
	}
	// An approximate month never earns the guess badge, however close.
	gl, err := g.svc.Goals(ben, nil)
	if err != nil {
		t.Fatal(err)
	}
	if badgeMap(gl)[BadgeGoodGuess].Earned {
		t.Fatal("good_guess earned on an uncertain month")
	}
}

func TestStoryDareAndBadges(t *testing.T) {
	g := buildStory(t)
	ana, anaCtx := g.player("Ana")
	month := "2025-02" // actual $900; April is not there yet, so March is the dare month
	if _, err := g.svc.GuessStory(anaCtx, month, d(902)); err != nil {
		t.Fatal(err)
	}
	st, _ := g.svc.Story(anaCtx, &month)
	var under *Dare
	for i, o := range st.Offers {
		if o.Kind == DareUnderTotal {
			under = &st.Offers[i]
		}
	}
	// 95% of $900 = $855, rounded down to whole tens.
	if under == nil || *under.TargetCents != d(850) {
		t.Fatalf("offers = %+v", st.Offers)
	}
	for _, o := range st.Offers {
		if o.Kind == DareKeepPct && *o.TargetPct != 60 { // kept 55%, next multiple of 5
			t.Fatalf("keep dare = %d", *o.TargetPct)
		}
	}
	if _, err := g.svc.FinishStory(anaCtx, month, ptrTo("nonsense")); err == nil {
		t.Fatal("unknown dare accepted")
	}
	if _, err := g.svc.FinishStory(anaCtx, month, ptrTo(DareUnderTotal)); err != nil {
		t.Fatal(err)
	}
	_, err := g.svc.FinishStory(anaCtx, month, nil)
	wantCode(t, err, apperr.CodeConflict)

	// March ($800) is under $850: the dare is done, and the badges follow.
	march := "2025-03"
	gl, err := g.svc.Goals(anaCtx, &march)
	if err != nil || len(gl.Dares) != 1 || gl.Dares[0].PersonID != ana || gl.Dares[0].Status != DareDone || *gl.Dares[0].ActualCents != d(800) {
		t.Fatalf("dares = %+v, %v", gl.Dares, err)
	}
	b := badgeMap(gl)
	if !b[BadgeDareDone].Earned || !b[BadgeDareDone].IsNew || !b[BadgeGoodGuess].Earned || b[BadgeStoryteller].Earned {
		t.Fatalf("badges = %+v", b)
	}
	// In February the dare is not yet decided.
	gl, _ = g.svc.Goals(anaCtx, &month)
	if len(gl.Dares) != 0 {
		t.Fatalf("dares in the story's own month = %+v", gl.Dares)
	}
	// Someone without a person cannot play.
	if _, err := g.svc.Story(g.ctx, nil); err == nil {
		t.Fatal("story for a login without a person")
	}
}

func TestStoryRejectsAbsurdGuess(t *testing.T) {
	g := buildStory(t)
	_, ana := g.player("Ana")
	_, err := g.svc.GuessStory(ana, "2025-03", 9223372036854775807)
	wantCode(t, err, apperr.CodeInvalidValue)
}

func TestStoryEstimatedSpendingIsUncertain(t *testing.T) {
	g := buildStory(t)
	_, ana := g.player("Ana")
	id := g.txn(g.acct, "2025-03-15", -d(300), "spend", "Costco", &g.food, nil)
	g.split(id, -d(300), &g.food)
	g.exec(`UPDATE txn_split SET source = 'estimate' WHERE txn_id = $1`, id)
	month := "2025-03"
	st, err := g.svc.Story(ana, &month)
	if err != nil || !st.Approximate || st.InFocusPct != 72 {
		t.Fatalf("story = %+v, %v", st, err)
	}
}
