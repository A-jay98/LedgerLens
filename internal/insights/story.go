package insights

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/identity"
)

// Story rules; docs/insights.md explains each.
const (
	// StoryMinFocusPct: below this share of certain spending the month is
	// "approximate": no winner is crowned and no guess badge is awarded.
	StoryMinFocusPct = 90
	// GoodGuessPct: a guess this close (percent of the actual) earns the badge.
	GoodGuessPct = 5
	// MaxGuessCents bounds a guess so arithmetic on it cannot overflow.
	MaxGuessCents = 1_000_000_000_000
	// StorytellerMonths: stories finished in a row for the storyteller badge.
	StorytellerMonths = 3
	// Dare targets, computed from the finished month.
	DareKeepStep       = 5    // keep % is raised to the next multiple of this
	DareUnderTotalPct  = 95   // spend under this % of the month, rounded down to...
	DareUnderTotalStep = 1000 // ...whole tens of dollars
	DareCategoryPct    = 90   // top category under this % of the month, rounded down to...
	DareCategoryStep   = 500  // ...whole fives of dollars

	BadgeGoodGuess   = "good_guess"
	BadgeDareDone    = "dare_done"
	BadgeStoryteller = "storyteller"
)

// Dare kinds and statuses, as in the API.
const (
	DareKeepPct       = "keep_pct"
	DareUnderTotal    = "under_total"
	DareCategoryUnder = "category_under"
	dareNone          = "none"

	DareRunning = "running"
	DareDone    = "done"
	DareMissed  = "missed"
	DareUnknown = "unknown"
)

// Dare is a target for the month after the story's month.
type Dare struct {
	Kind        string
	TargetPct   *int
	TargetCents *int64
	CategoryID  *uuid.UUID
}

// PersonDare is a picked dare as it stands in the month it applies to.
type PersonDare struct {
	Dare
	PersonID    uuid.UUID
	Month       string
	Status      string
	ActualPct   *int
	ActualCents *int64
}

// StoryPlayer is one household member in a story.
type StoryPlayer struct {
	PersonID    uuid.UUID
	DisplayName string
	Guessed     bool
	Finished    bool
	GuessCents  *int64
	OffCents    *int64
}

// TopDrop is the category that fell most against the month before.
type TopDrop struct {
	CategoryID uuid.UUID
	Cents      int64
}

// Story is a finished month told back to a person.
type Story struct {
	Month             string
	Status            string // not_ready, ready, finished
	MissingAccountIDs []uuid.UUID
	InFocusPct        int
	Approximate       bool
	Me                StoryPlayer
	Others            []StoryPlayer
	ActualCents       *int64
	UsualCents        *int64
	KeptCents         *int64
	KeptPct           *int
	TopDrop           *TopDrop
	Verdict           string // pending, unsure, tie, decided
	WinnerPersonID    *uuid.UUID
	Offers            []Dare
	MyDare            *Dare // the dare the caller picked for the next month
	NewBadges         []string
}

type play struct {
	guess    *int64
	finished bool
	dare     Dare // Kind empty: none picked
}

type storyData struct {
	gd      *goalData
	players []dbq.StoryPlayersRow
	plays   map[ym]map[uuid.UUID]play
	focus   map[ym][2]int64 // total, unsure
}

func (s *Service) loadStory(ctx context.Context, hh uuid.UUID) (*storyData, error) {
	gd, _, err := s.loadGoalData(ctx, hh)
	if err != nil {
		return nil, err
	}
	return s.storyOn(ctx, hh, gd)
}

// storyOn reads the story rows on top of already loaded goal data.
func (s *Service) storyOn(ctx context.Context, hh uuid.UUID, gd *goalData) (*storyData, error) {
	var err error
	q := dbq.New(s.pool)
	sd := &storyData{gd: gd, plays: map[ym]map[uuid.UUID]play{}, focus: map[ym][2]int64{}}
	if sd.players, err = q.StoryPlayers(ctx, hh); err != nil {
		return nil, fmt.Errorf("insights: story players: %w", err)
	}
	rows, err := q.StoryPlays(ctx, hh)
	if err != nil {
		return nil, fmt.Errorf("insights: story plays: %w", err)
	}
	for _, r := range rows {
		m := monthOf(r.Month.Time)
		if sd.plays[m] == nil {
			sd.plays[m] = map[uuid.UUID]play{}
		}
		p := play{guess: r.GuessCents, finished: r.FinishedAt != nil}
		if r.DareKind != nil && *r.DareKind != dareNone {
			p.dare = Dare{Kind: *r.DareKind, TargetCents: r.DareCents, CategoryID: r.DareCategoryID}
			if r.DarePct != nil {
				p.dare.TargetPct = ptr(int(*r.DarePct))
			}
		}
		sd.plays[m][r.PersonID] = p
	}
	fr, err := q.StoryFocusByMonth(ctx, hh)
	if err != nil {
		return nil, fmt.Errorf("insights: story focus: %w", err)
	}
	for _, r := range fr {
		sd.focus[monthOf(r.Month.Time)] = [2]int64{r.TotalCents, r.UnsureCents}
	}
	return sd, nil
}

// focusPct is the share of the month's spending that is certain.
func (sd *storyData) focusPct(m ym) int {
	f := sd.focus[m]
	if f[0] <= 0 {
		return 100
	}
	unsure := min(max(f[1], 0), f[0])
	return int(floorDiv((f[0]-unsure)*100, f[0]))
}

func (sd *storyData) approximate(m ym) bool { return sd.focusPct(m) < StoryMinFocusPct }

func (sd *storyData) person(user uuid.UUID) (dbq.StoryPlayersRow, bool) {
	for _, p := range sd.players {
		if p.UserID != nil && *p.UserID == user {
			return p, true
		}
	}
	return dbq.StoryPlayersRow{}, false
}

// offers are the dares a person can pick after month m. A dare is left out
// when the data it needs is missing.
func (sd *storyData) offers(m ym) []Dare {
	gd := sd.gd
	var out []Dare
	if k, ok := gd.keptPct(m); ok {
		t := (max(k, 0)/DareKeepStep + 1) * DareKeepStep
		if t <= 100 {
			out = append(out, Dare{Kind: DareKeepPct, TargetPct: ptr(t)})
		}
	}
	if spent := gd.sn.outTotal(m); spent > 0 {
		if t := floorDiv(spent*DareUnderTotalPct/100, DareUnderTotalStep) * DareUnderTotalStep; t > 0 {
			out = append(out, Dare{Kind: DareUnderTotal, TargetCents: ptr(t)})
		}
	}
	var top uuid.UUID
	var topCents int64
	for id, c := range gd.sn.out[m] {
		if id == uuid.Nil || gd.kind[id] != "spend" {
			continue
		}
		if c > topCents || (c == topCents && c > 0 && slices.Compare(id[:], top[:]) < 0) {
			top, topCents = id, c
		}
	}
	if topCents > 0 {
		if t := floorDiv(topCents*DareCategoryPct/100, DareCategoryStep) * DareCategoryStep; t > 0 {
			out = append(out, Dare{Kind: DareCategoryUnder, TargetCents: ptr(t), CategoryID: ptr(top)})
		}
	}
	return out
}

// evalDare says how a dare stands in month t (the month after its story).
func (sd *storyData) evalDare(d Dare, t ym) (status string, pct *int, cents *int64) {
	gd := sd.gd
	complete := gd.sn.complete(t)
	verdict := func(met bool) string {
		switch {
		case !complete:
			return DareRunning
		case met:
			return DareDone
		}
		return DareMissed
	}
	switch d.Kind {
	case DareKeepPct:
		k, ok := gd.keptPct(t)
		if !ok {
			return DareUnknown, nil, nil
		}
		return verdict(k >= *d.TargetPct), &k, nil
	case DareUnderTotal:
		c := gd.sn.outTotal(t)
		return verdict(c <= *d.TargetCents), nil, &c
	case DareCategoryUnder:
		if d.CategoryID == nil {
			return DareUnknown, nil, nil
		}
		c := gd.subtree[t][*d.CategoryID]
		return verdict(c <= *d.TargetCents), nil, &c
	}
	return DareUnknown, nil, nil
}

// daresIn lists the dares that apply to month t, picked in the story of t-1.
func (sd *storyData) daresIn(t ym) []PersonDare {
	out := []PersonDare{}
	for _, pl := range sd.players {
		p, ok := sd.plays[t-1][pl.ID]
		if !ok || p.dare.Kind == "" {
			continue
		}
		st, pct, cents := sd.evalDare(p.dare, t)
		out = append(out, PersonDare{Dare: p.dare, PersonID: pl.ID, Month: t.String(), Status: st, ActualPct: pct, ActualCents: cents})
	}
	return out
}

// storyProgress is what a person's story badges rest on, as of a complete month.
type storyProgress struct{ guess, dare, run int }

func (sd *storyData) progress(person uuid.UUID, asOf ym) storyProgress {
	var sp storyProgress
	sn := sd.gd.sn
	for m, byPerson := range sd.plays {
		p, ok := byPerson[person]
		if !ok || m > asOf || !sn.complete(m) {
			continue
		}
		if actual := sn.outTotal(m); p.guess != nil && actual > 0 && !sd.approximate(m) &&
			abs(*p.guess-actual) <= actual*GoodGuessPct/100 {
			sp.guess = 1
		}
		if p.dare.Kind != "" && m+1 <= asOf {
			if st, _, _ := sd.evalDare(p.dare, m+1); st == DareDone {
				sp.dare = 1
			}
		}
	}
	sp.run = sd.gd.run(asOf, func(m ym) bool { return sd.plays[m][person].finished })
	return sp
}

// storyBadges evaluates the story badges for a person; prev is the progress a
// complete month earlier (nil when there is none), used for isNew.
func storyBadges(cur storyProgress, prev *storyProgress) []Badge {
	rule := func(key string, have, need int, was int) Badge {
		b := Badge{Key: key, Earned: have >= need, ProgressPct: pctOf(have, need)}
		b.IsNew = b.Earned && prev != nil && was < need
		return b
	}
	var p storyProgress
	if prev != nil {
		p = *prev
	}
	return []Badge{
		rule(BadgeGoodGuess, cur.guess, 1, p.guess),
		rule(BadgeDareDone, cur.dare, 1, p.dare),
		rule(BadgeStoryteller, cur.run, StorytellerMonths, p.run),
	}
}

func emptyStoryBadges() []Badge {
	return []Badge{{Key: BadgeGoodGuess}, {Key: BadgeDareDone}, {Key: BadgeStoryteller}}
}

// currentPerson is the caller's person among those who can play.
func (sd *storyData) currentPerson(ctx context.Context) (dbq.StoryPlayersRow, error) {
	p := identity.PrincipalFrom(ctx)
	if p == nil {
		return dbq.StoryPlayersRow{}, identity.ErrUnauthenticated
	}
	pl, ok := sd.person(p.UserID)
	if !ok {
		return dbq.StoryPlayersRow{}, apperr.Invalid("your login is not linked to a person in the household")
	}
	return pl, nil
}

// Story tells a month back to the caller; month nil means the latest complete one.
func (s *Service) Story(ctx context.Context, month *string) (Story, error) {
	hh, err := s.householdAndPerson(ctx, nil)
	if err != nil {
		return Story{}, err
	}
	return s.story(ctx, hh, month)
}

func (s *Service) story(ctx context.Context, hh uuid.UUID, month *string) (Story, error) {
	sd, err := s.loadStory(ctx, hh)
	if err != nil {
		return Story{}, err
	}
	me, err := sd.currentPerson(ctx)
	if err != nil {
		return Story{}, err
	}
	sn := sd.gd.sn
	var m ym
	if month != nil {
		if m, err = parseMonth(*month); err != nil {
			return Story{}, err
		}
	} else if cm := sn.completeUpTo(monthOf(s.now().UTC()) + 1); len(cm) > 0 {
		m = cm[len(cm)-1]
	} else {
		m = monthOf(s.now().In(time.Local))
	}
	st := Story{Month: m.String(), Status: "not_ready", MissingAccountIDs: []uuid.UUID{}, Others: []StoryPlayer{}, Offers: []Dare{}, NewBadges: []string{}, Verdict: "pending"}
	complete, missing, _, _ := sn.status(m)
	st.MissingAccountIDs = missing
	hasData := slices.ContainsFunc(sn.months, func(d monthData) bool { return d.m == m })
	st.InFocusPct = sd.focusPct(m)
	st.Approximate = sd.approximate(m)
	mine := sd.plays[m][me.ID]
	st.Me = StoryPlayer{PersonID: me.ID, DisplayName: me.DisplayName, Guessed: mine.guess != nil, Finished: mine.finished}
	if !complete || !hasData {
		return st, nil // no numbers, no guesses: nothing here is shown as fact
	}
	st.Status = "ready"
	if mine.dare.Kind != "" {
		st.MyDare = &mine.dare
	}
	if mine.finished {
		st.Status = "finished"
	}
	// Guesses and the actual stay hidden until the caller has guessed or finished.
	reveal := mine.guess != nil || mine.finished
	actual := sn.outTotal(m)
	type standing struct {
		id  uuid.UUID
		off int64
	}
	var board []standing
	for _, pl := range sd.players {
		if pl.ID == me.ID {
			continue
		}
		o := sd.plays[m][pl.ID]
		sp := StoryPlayer{PersonID: pl.ID, DisplayName: pl.DisplayName, Guessed: o.guess != nil, Finished: o.finished}
		if reveal && o.guess != nil {
			sp.GuessCents, sp.OffCents = o.guess, ptr(abs(*o.guess-actual))
			board = append(board, standing{pl.ID, *sp.OffCents})
		}
		st.Others = append(st.Others, sp)
	}
	if reveal {
		st.ActualCents = ptr(actual)
		if mine.guess != nil {
			st.Me.GuessCents, st.Me.OffCents = mine.guess, ptr(abs(*mine.guess-actual))
			board = append(board, standing{me.ID, *st.Me.OffCents})
		}
		if usual, ok := sn.usualOf(m, sn.outTotal); ok {
			st.UsualCents = &usual
		}
		st.KeptCents = ptr(sn.kept(m))
		if k, ok := sd.gd.keptPct(m); ok {
			st.KeptPct = &k
		}
		if sn.complete(m - 1) {
			var drop *TopDrop
			for id := range sd.gd.direct[m] {
				if c := sd.gd.direct[m][id] - sd.gd.direct[m-1][id]; id != uuid.Nil && c < 0 && (drop == nil || c < drop.Cents || (c == drop.Cents && slices.Compare(id[:], drop.CategoryID[:]) < 0)) {
					drop = &TopDrop{CategoryID: id, Cents: c}
				}
			}
			st.TopDrop = drop
		}
		if !mine.finished {
			st.Offers = sd.offers(m)
		}
	}
	if len(board) >= 2 {
		slices.SortStableFunc(board, func(a, b standing) int { return int(sign(a.off - b.off)) })
		switch {
		case st.Approximate:
			st.Verdict = "unsure"
		case board[0].off == board[1].off:
			st.Verdict = "tie"
		default:
			st.Verdict, st.WinnerPersonID = "decided", ptr(board[0].id)
		}
	}
	// Badges earned with this month, only for the latest complete month.
	if cm := sn.completeUpTo(m); len(cm) > 0 && cm[len(cm)-1] == m && mine.finished {
		g, err := s.goals(ctx, hh, &st.Month)
		if err != nil {
			return Story{}, err
		}
		for _, b := range g.Badges {
			if b.Earned && b.IsNew {
				st.NewBadges = append(st.NewBadges, b.Key)
			}
		}
	}
	return st, nil
}

// readyMonth parses the month and checks the story can be played for it.
func (sd *storyData) readyMonth(month string) (ym, error) {
	m, err := parseMonth(month)
	if err != nil {
		return 0, err
	}
	if !sd.gd.sn.complete(m) || !slices.ContainsFunc(sd.gd.sn.months, func(d monthData) bool { return d.m == m }) {
		return 0, apperr.Conflict("that month is not complete yet")
	}
	return m, nil
}

// GuessStory records the caller's guess of the month's spending, once.
func (s *Service) GuessStory(ctx context.Context, month string, guessCents int64) (Story, error) {
	hh, err := s.householdAndPerson(ctx, nil)
	if err != nil {
		return Story{}, err
	}
	sd, err := s.loadStory(ctx, hh)
	if err != nil {
		return Story{}, err
	}
	me, err := sd.currentPerson(ctx)
	if err != nil {
		return Story{}, err
	}
	m, err := sd.readyMonth(month)
	if err != nil {
		return Story{}, err
	}
	if guessCents < 0 || guessCents > MaxGuessCents {
		return Story{}, apperr.Invalid("guessCents must be between 0 and 10 billion dollars")
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := dbq.New(tx).StoryGuess(ctx, dbq.StoryGuessParams{HouseholdID: hh, Month: pgDate(m.first()), PersonID: me.ID, GuessCents: &guessCents})
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.Conflict("you have already guessed, or finished this month's story")
		}
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, "story.guess", audit.Target{Type: "story", ID: month + "/" + me.ID.String()}, nil, map[string]any{"month": month})
	})
	if err != nil {
		return Story{}, err
	}
	return s.story(ctx, hh, &month)
}

// FinishStory ends the caller's story, with one of the offered dares or none.
func (s *Service) FinishStory(ctx context.Context, month string, dare *string) (Story, error) {
	hh, err := s.householdAndPerson(ctx, nil)
	if err != nil {
		return Story{}, err
	}
	sd, err := s.loadStory(ctx, hh)
	if err != nil {
		return Story{}, err
	}
	me, err := sd.currentPerson(ctx)
	if err != nil {
		return Story{}, err
	}
	m, err := sd.readyMonth(month)
	if err != nil {
		return Story{}, err
	}
	prm := dbq.StoryFinishParams{HouseholdID: hh, Month: pgDate(m.first()), PersonID: me.ID, DareKind: ptr(dareNone)}
	if dare != nil {
		if sd.plays[m][me.ID].guess == nil {
			return Story{}, apperr.Invalid("guess first: a dare is sized from the month's numbers")
		}
		i := slices.IndexFunc(sd.offers(m), func(o Dare) bool { return o.Kind == *dare })
		if i < 0 {
			return Story{}, apperr.Invalid("that dare is not on offer for this month")
		}
		o := sd.offers(m)[i]
		prm.DareKind, prm.DareCents, prm.DareCategoryID = &o.Kind, o.TargetCents, o.CategoryID
		if o.TargetPct != nil {
			prm.DarePct = ptr(int32(*o.TargetPct)) //nolint:gosec // 1..100 by construction
		}
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := dbq.New(tx).StoryFinish(ctx, prm)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.Conflict("this month's story is already finished")
		}
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, "story.finish", audit.Target{Type: "story", ID: month + "/" + me.ID.String()}, nil, map[string]any{"month": month, "dare": *prm.DareKind})
	})
	if err != nil {
		return Story{}, err
	}
	return s.story(ctx, hh, &month)
}
