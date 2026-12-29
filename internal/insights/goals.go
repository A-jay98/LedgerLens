package insights

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
)

// Goal kinds.
const (
	GoalKeptPct     = "kept_pct"
	GoalCategoryCap = "category_cap"
)

// Streak and badge keys, as in the API.
const (
	StreakUnderUsual = "months_under_usual"
	StreakCapsKept   = "caps_kept"
	StreakOnTime     = "statements_on_time"

	BadgeUnderUsual    = "under_usual"
	BadgeCapKeeper     = "cap_keeper"
	BadgeKeeper        = "keeper"
	BadgeCleanInbox    = "clean_inbox"
	BadgeOnTime        = "on_time"
	BadgeSubSleuth     = "sub_sleuth"
	BadgeSixUnder      = "six_under"
	BadgeYearOfKeeping = "year_of_keeping"
)

// Goal rule constants; docs/insights.md explains each rule.
const (
	// GoalHistoryMonths is how many complete months keptHistory and the
	// suggestions look at.
	GoalHistoryMonths = 6
	// SuggestMinMonths is how many of those months a suggestion needs data in.
	SuggestMinMonths = 3
	// SuggestCapDiscountPct is taken off a category's median for its suggested cap.
	SuggestCapDiscountPct = 5
	// SuggestPctStep rounds the suggested kept % down to a multiple of it.
	SuggestPctStep = 5
	// SuggestMaxCaps limits the cap suggestions.
	SuggestMaxCaps = 8
	// ChangesMax is how many month-on-month moves are listed.
	ChangesMax = 5
	// Streak targets shown as "n of target".
	StreakTargetUnder  = 6
	StreakTargetCaps   = 6
	StreakTargetOnTime = 12
	// Badge thresholds.
	BadgeUnderMonths    = 4
	BadgeCapMonths      = 3
	BadgeKeeperPct      = 25
	BadgeKeeperMonths   = 3
	BadgeKeeperLookback = 12
	BadgeOnTimeMonths   = 3
	BadgeSixMonths      = 6
	BadgeYearMonths     = 12
	// OnTimeGraceDays: a statement is on time when it reaches the app within
	// this many days of its period end.
	OnTimeGraceDays = 5
	// ReviewGraceDays: the Review queue counts as clean while nothing has
	// waited longer than this.
	ReviewGraceDays = 7
)

// Goal is a target and, where it can be computed, how the month stands.
type Goal struct {
	ID          uuid.UUID
	Kind        string
	CategoryID  *uuid.UUID
	TargetPct   *int
	TargetCents *int64
	ActualPct   *int
	ActualCents *int64
}

// GoalWrite is the input of SetGoal and one suggestion.
type GoalWrite struct {
	Kind        string
	CategoryID  *uuid.UUID
	TargetPct   *int
	TargetCents *int64
}

// KeptPoint is one month of the kept % history.
type KeptPoint struct {
	Month string
	Pct   int
	Hit   *bool // set when a kept % goal exists
}

// Streak is consecutive months meeting a fixed rule, towards a target.
type Streak struct {
	Key             string
	Current, Target int
}

// Badge is a fixed rule over the household's data.
type Badge struct {
	Key         string
	Earned      bool
	IsNew       bool
	ProgressPct int
}

// Change is how a category's spending moved against the previous month
// (positive = spent more).
type Change struct {
	CategoryID uuid.UUID
	Cents      int64
}

// Goals is everything the Goals screen shows for a month.
type Goals struct {
	Month       string
	Goals       []Goal
	Suggestions []GoalWrite
	KeptHistory []KeptPoint
	Streaks     []Streak
	Badges      []Badge
	Changes     []Change
	Dares       []PersonDare
}

// catSpend is positive spending (refunds net) per month and category.
type catSpend map[ym]map[uuid.UUID]int64

// goalData is what the goal rules read, loaded once per request.
type goalData struct {
	sn      *snapshot
	parent  map[uuid.UUID]*uuid.UUID
	kind    map[uuid.UUID]string
	direct  catSpend // booked to the category itself
	subtree catSpend // the category and everything below it
	caps    []Goal   // category caps, with targets
	pct     *Goal    // the kept % goal
	onTime  map[ym][2]int
	ended   int
	review  dbq.GoalsReviewStateRow
}

func (s *Service) loadGoalData(ctx context.Context, hh uuid.UUID) (*goalData, []dbq.GoalsListRow, error) {
	sn, err := s.load(ctx, hh, nil)
	if err != nil {
		return nil, nil, err
	}
	q := dbq.New(s.pool)
	gd := &goalData{sn: sn, parent: map[uuid.UUID]*uuid.UUID{}, kind: map[uuid.UUID]string{}, direct: catSpend{}, subtree: catSpend{}, onTime: map[ym][2]int{}}
	cats, err := q.GoalsCategories(ctx, hh)
	if err != nil {
		return nil, nil, fmt.Errorf("insights: goal categories: %w", err)
	}
	for _, c := range cats {
		gd.parent[c.ID], gd.kind[c.ID] = c.ParentID, c.Kind
	}
	rows, err := q.GoalsMonthlyOutByCategory(ctx, hh)
	if err != nil {
		return nil, nil, fmt.Errorf("insights: goal spending: %w", err)
	}
	for _, r := range rows {
		m := monthOf(r.Month.Time)
		if gd.direct[m] == nil {
			gd.direct[m], gd.subtree[m] = map[uuid.UUID]int64{}, map[uuid.UUID]int64{}
		}
		gd.direct[m][r.CategoryID] -= r.Cents
		// Add to the category and each ancestor; the depth bound guards a bad tree.
		id := r.CategoryID
		for depth := 0; depth < 32; depth++ {
			gd.subtree[m][id] -= r.Cents
			p := gd.parent[id]
			if p == nil {
				break
			}
			id = *p
		}
	}
	tl, err := q.GoalsStatementTimeliness(ctx, dbq.GoalsStatementTimelinessParams{HouseholdID: hh, GraceDays: OnTimeGraceDays})
	if err != nil {
		return nil, nil, fmt.Errorf("insights: statement timeliness: %w", err)
	}
	for _, r := range tl {
		gd.onTime[monthOf(r.Month.Time)] = [2]int{int(r.Statements), int(r.OnTime)}
	}
	n, err := q.GoalsEndedSubscriptions(ctx, hh)
	if err != nil {
		return nil, nil, fmt.Errorf("insights: ended subscriptions: %w", err)
	}
	gd.ended = int(n)
	cutoff := s.now().UTC().AddDate(0, 0, -ReviewGraceDays)
	if gd.review, err = q.GoalsReviewState(ctx, dbq.GoalsReviewStateParams{HouseholdID: hh, Cutoff: cutoff}); err != nil {
		return nil, nil, fmt.Errorf("insights: review state: %w", err)
	}
	list, err := q.GoalsList(ctx, hh)
	if err != nil {
		return nil, nil, fmt.Errorf("insights: goals: %w", err)
	}
	for _, g := range list {
		x := goalOf(g.ID, g.Kind, g.CategoryID, g.TargetPct, g.TargetCents)
		switch g.Kind {
		case GoalKeptPct:
			gd.pct = &x
		case GoalCategoryCap:
			gd.caps = append(gd.caps, x)
		}
	}
	return gd, list, nil
}

func goalOf(id uuid.UUID, kind string, cat *uuid.UUID, pct *int32, cents *int64) Goal {
	g := Goal{ID: id, Kind: kind, CategoryID: cat, TargetCents: cents}
	if pct != nil {
		g.TargetPct = ptr(int(*pct))
	}
	return g
}

// keptPct is the share of the month's income that was kept, rounded down;
// absent without income.
func (gd *goalData) keptPct(m ym) (int, bool) {
	in := gd.sn.in[m]
	if in <= 0 {
		return 0, false
	}
	return int(floorDiv(gd.sn.kept(m)*100, in)), true
}

func (gd *goalData) capsMet(m ym) bool {
	if len(gd.caps) == 0 {
		return false
	}
	for _, c := range gd.caps {
		if gd.subtree[m][*c.CategoryID] > *c.TargetCents {
			return false
		}
	}
	return true
}

func (gd *goalData) onTimeMonth(m ym) bool {
	t := gd.onTime[m]
	return t[0] > 0 && t[0] == t[1]
}

// run counts the complete months in a row, ending at asOf, that satisfy ok.
func (gd *goalData) run(asOf ym, ok func(ym) bool) int {
	cm := gd.sn.completeUpTo(asOf)
	n := 0
	for i := len(cm) - 1; i >= 0 && ok(cm[i]); i-- {
		n++
	}
	return n
}

// progress is how many months of a streak are done, as a percentage of what
// the badge needs.
type progress struct {
	under, caps, onTime, year, keeper int
}

func (gd *goalData) measure(asOf ym) progress {
	p := progress{
		under:  streakUnder(gd.sn, asOf, gd.sn.outTotal),
		caps:   gd.run(asOf, gd.capsMet),
		onTime: gd.run(asOf, gd.onTimeMonth),
		year:   gd.run(asOf, func(m ym) bool { return gd.sn.kept(m) > 0 }),
	}
	cm := gd.sn.completeUpTo(asOf)
	if len(cm) > BadgeKeeperLookback {
		cm = cm[len(cm)-BadgeKeeperLookback:]
	}
	for _, m := range cm {
		if pct, ok := gd.keptPct(m); ok && pct >= BadgeKeeperPct {
			p.keeper++
		}
	}
	return p
}

func pctOf(have, need int) int {
	if have >= need {
		return 100
	}
	return max(0, have*100/need)
}

// badges evaluates the eight rules as of a complete month; prev is the same
// one month earlier (nil when there is none), used for isNew.
func (gd *goalData) badges(cur progress, prev *progress) []Badge {
	type rule struct {
		key        string
		have, need int
		timed      bool // evaluated from monthly data, so isNew can be known
	}
	rules := []rule{
		{BadgeUnderUsual, cur.under, BadgeUnderMonths, true},
		{BadgeCapKeeper, cur.caps, BadgeCapMonths, true},
		{BadgeKeeper, cur.keeper, BadgeKeeperMonths, true},
		{BadgeOnTime, cur.onTime, BadgeOnTimeMonths, true},
		{BadgeSixUnder, cur.under, BadgeSixMonths, true},
		{BadgeYearOfKeeping, cur.year, BadgeYearMonths, true},
	}
	prevHave := map[string]int{}
	if prev != nil {
		prevHave = map[string]int{
			BadgeUnderUsual: prev.under, BadgeCapKeeper: prev.caps, BadgeKeeper: prev.keeper,
			BadgeOnTime: prev.onTime, BadgeSixUnder: prev.under, BadgeYearOfKeeping: prev.year,
		}
	}
	out := make([]Badge, 0, 8)
	for _, r := range rules {
		b := Badge{Key: r.key, Earned: r.have >= r.need, ProgressPct: pctOf(r.have, r.need)}
		b.IsNew = b.Earned && prev != nil && prevHave[r.key] < r.need
		out = append(out, b)
	}
	// Current-state rules: no history to say when they were earned, so never new.
	inbox := Badge{Key: BadgeCleanInbox}
	if rv := gd.review; rv.Total > 0 {
		inbox.Earned = rv.Overdue == 0
		switch {
		case inbox.Earned:
			inbox.ProgressPct = 100
		default:
			inbox.ProgressPct = int(rv.Waiting-rv.Overdue) * 100 / int(rv.Waiting)
		}
	}
	sleuth := Badge{Key: BadgeSubSleuth, Earned: gd.ended > 0}
	if sleuth.Earned {
		sleuth.ProgressPct = 100
	}
	out = append(out, inbox, sleuth)
	order := []string{BadgeUnderUsual, BadgeCapKeeper, BadgeKeeper, BadgeCleanInbox, BadgeOnTime, BadgeSubSleuth, BadgeSixUnder, BadgeYearOfKeeping}
	slices.SortFunc(out, func(a, b Badge) int { return slices.Index(order, a.Key) - slices.Index(order, b.Key) })
	return out
}

func emptyBadges() []Badge {
	keys := []string{BadgeUnderUsual, BadgeCapKeeper, BadgeKeeper, BadgeCleanInbox, BadgeOnTime, BadgeSubSleuth, BadgeSixUnder, BadgeYearOfKeeping}
	out := make([]Badge, len(keys))
	for i, k := range keys {
		out[i] = Badge{Key: k}
	}
	return out
}

// Goals computes the Goals screen for a month (default: see Months).
func (s *Service) Goals(ctx context.Context, month *string) (Goals, error) {
	hh, err := s.householdAndPerson(ctx, nil)
	if err != nil {
		return Goals{}, err
	}
	return s.goals(ctx, hh, month)
}

func (s *Service) goals(ctx context.Context, hh uuid.UUID, month *string) (Goals, error) {
	gd, list, err := s.loadGoalData(ctx, hh)
	if err != nil {
		return Goals{}, err
	}
	sn := gd.sn
	m, err := s.pickMonth(sn, month)
	if err != nil {
		return Goals{}, err
	}
	res := Goals{Month: m.String(), Goals: make([]Goal, 0, len(list)), Suggestions: []GoalWrite{}, KeptHistory: []KeptPoint{}, Changes: []Change{}}

	for _, g := range list {
		x := goalOf(g.ID, g.Kind, g.CategoryID, g.TargetPct, g.TargetCents)
		switch g.Kind {
		case GoalKeptPct:
			if p, ok := gd.keptPct(m); ok {
				x.ActualPct = &p
			}
		case GoalCategoryCap:
			x.ActualCents = ptr(gd.subtree[m][*g.CategoryID])
		}
		res.Goals = append(res.Goals, x)
	}

	cm := sn.completeUpTo(m)
	window := cm
	if len(window) > GoalHistoryMonths {
		window = window[len(window)-GoalHistoryMonths:]
	}

	// Kept % history and its suggestion.
	var pcts []int64
	for _, x := range window {
		p, ok := gd.keptPct(x)
		if !ok {
			continue
		}
		pt := KeptPoint{Month: x.String(), Pct: p}
		if gd.pct != nil {
			pt.Hit = ptr(p >= *gd.pct.TargetPct)
		}
		res.KeptHistory = append(res.KeptHistory, pt)
		pcts = append(pcts, int64(p))
	}
	if gd.pct == nil && len(pcts) >= SuggestMinMonths {
		if p := int(median(pcts)); p >= SuggestPctStep {
			res.Suggestions = append(res.Suggestions, GoalWrite{Kind: GoalKeptPct, TargetPct: ptr(p - p%SuggestPctStep)})
		}
	}

	// Cap suggestions: each spending category's median month minus 5 %.
	if len(window) >= SuggestMinMonths {
		have := map[uuid.UUID]bool{}
		for _, c := range gd.caps {
			have[*c.CategoryID] = true
		}
		type cand struct {
			id         uuid.UUID
			med, limit int64
		}
		var cands []cand
		for id, kind := range gd.kind {
			if kind != "spend" || have[id] {
				continue
			}
			vals, active := make([]int64, len(window)), 0
			for i, x := range window {
				vals[i] = gd.subtree[x][id]
				if vals[i] > 0 {
					active++
				}
			}
			if active < SuggestMinMonths {
				continue
			}
			med := median(vals)
			if limit := floorDiv(med*(100-SuggestCapDiscountPct), 100); limit > 0 {
				cands = append(cands, cand{id, med, limit})
			}
		}
		slices.SortFunc(cands, func(a, b cand) int {
			if a.med != b.med {
				return int(sign(b.med - a.med))
			}
			return slices.Compare(a.id[:], b.id[:])
		})
		for i := 0; i < len(cands) && i < SuggestMaxCaps; i++ {
			id := cands[i].id
			res.Suggestions = append(res.Suggestions, GoalWrite{Kind: GoalCategoryCap, CategoryID: &id, TargetCents: ptr(cands[i].limit)})
		}
	}

	// Streaks, badges: complete months only.
	res.Streaks = []Streak{
		{Key: StreakUnderUsual, Target: StreakTargetUnder},
		{Key: StreakCapsKept, Target: StreakTargetCaps},
		{Key: StreakOnTime, Target: StreakTargetOnTime},
	}
	res.Badges = emptyBadges()
	if len(cm) > 0 {
		latest := cm[len(cm)-1]
		cur := gd.measure(latest)
		res.Streaks[0].Current, res.Streaks[1].Current, res.Streaks[2].Current = cur.under, cur.caps, cur.onTime
		var prev *progress
		if len(cm) > 1 {
			p := gd.measure(cm[len(cm)-2])
			prev = &p
		}
		res.Badges = gd.badges(cur, prev)
	}

	// The caller's story badges, and the dares that apply to this month.
	sd, err := s.storyOn(ctx, hh, gd)
	if err != nil {
		return Goals{}, err
	}
	res.Dares = sd.daresIn(m)
	res.Badges = append(res.Badges, emptyStoryBadges()...)
	if me, err := sd.currentPerson(ctx); err == nil && len(cm) > 0 {
		cur := sd.progress(me.ID, cm[len(cm)-1])
		var prev *storyProgress
		if len(cm) > 1 {
			p := sd.progress(me.ID, cm[len(cm)-2])
			prev = &p
		}
		res.Badges = append(res.Badges[:len(res.Badges)-3], storyBadges(cur, prev)...)
	}

	// Month on month: needs both months complete.
	if m1 := m - 1; sn.complete(m) && sn.complete(m1) {
		var ch []Change
		ids := map[uuid.UUID]struct{}{}
		for _, x := range []ym{m, m1} {
			for id := range gd.direct[x] {
				if id != uuid.Nil {
					ids[id] = struct{}{}
				}
			}
		}
		for _, id := range sortedRoots(ids) {
			if c := gd.direct[m][id] - gd.direct[m1][id]; c != 0 {
				ch = append(ch, Change{CategoryID: id, Cents: c})
			}
		}
		slices.SortStableFunc(ch, func(a, b Change) int { return int(sign(abs(b.Cents) - abs(a.Cents))) })
		if len(ch) > ChangesMax {
			ch = ch[:ChangesMax]
		}
		if ch != nil {
			res.Changes = ch
		}
	}
	return res, nil
}

// validate checks the shape of a write and that its category is the household's spending category.
func (gd *goalData) validate(in GoalWrite) error {
	switch in.Kind {
	case GoalKeptPct:
		if in.TargetPct == nil || *in.TargetPct < 1 || *in.TargetPct > 100 {
			return apperr.Invalid("targetPct must be 1 to 100")
		}
		if in.CategoryID != nil || in.TargetCents != nil {
			return apperr.Invalid("a kept % goal takes only targetPct")
		}
	case GoalCategoryCap:
		if in.CategoryID == nil || in.TargetCents == nil || *in.TargetCents < 1 {
			return apperr.Invalid("a category cap needs categoryId and targetCents of at least 1")
		}
		if in.TargetPct != nil {
			return apperr.Invalid("a category cap takes only categoryId and targetCents")
		}
		if gd.kind[*in.CategoryID] != "spend" {
			return apperr.Invalid("categoryId must be one of your spending categories")
		}
	default:
		return apperr.Invalid("kind must be kept_pct or category_cap")
	}
	return nil
}

func goalAudit(kind string, cat *uuid.UUID, pct *int32, cents *int64) map[string]any {
	m := map[string]any{"kind": kind}
	if cat != nil {
		m["categoryId"] = cat.String()
	}
	if pct != nil {
		m["targetPct"] = *pct
	}
	if cents != nil {
		m["targetCents"] = *cents
	}
	return m
}

// SetGoal creates the goal or changes its target (one goal per kind and
// category) and returns it with the default month's progress.
func (s *Service) SetGoal(ctx context.Context, in GoalWrite) (Goal, error) {
	hh, err := s.householdAndPerson(ctx, nil)
	if err != nil {
		return Goal{}, err
	}
	cats, err := dbq.New(s.pool).GoalsCategories(ctx, hh)
	if err != nil {
		return Goal{}, fmt.Errorf("insights: goal categories: %w", err)
	}
	gd := &goalData{kind: map[uuid.UUID]string{}}
	for _, c := range cats {
		gd.kind[c.ID] = c.Kind
	}
	if err := gd.validate(in); err != nil {
		return Goal{}, err
	}
	var pct *int32
	if in.TargetPct != nil {
		pct = ptr(int32(*in.TargetPct)) //nolint:gosec // validated to 1..100
	}
	var id uuid.UUID
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		row, err := dbq.New(tx).GoalsUpsert(ctx, dbq.GoalsUpsertParams{
			ID: uuid.Must(uuid.NewV7()), HouseholdID: hh, Kind: in.Kind, CategoryID: in.CategoryID, TargetPct: pct, TargetCents: in.TargetCents,
		})
		if err != nil {
			return err
		}
		id = row.ID
		action := "goal.update"
		if row.Inserted {
			action = "goal.create"
		}
		return audit.Record(ctx, tx, action, audit.Target{Type: "goal", ID: id.String()}, nil, goalAudit(row.Kind, row.CategoryID, row.TargetPct, row.TargetCents))
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" { // the category went away meanwhile
		return Goal{}, apperr.Invalid("categoryId must be one of your spending categories")
	}
	if err != nil {
		return Goal{}, fmt.Errorf("insights: set goal: %w", err)
	}
	g, err := s.goals(ctx, hh, nil)
	if err != nil {
		return Goal{}, err
	}
	for _, x := range g.Goals {
		if x.ID == id {
			return x, nil
		}
	}
	return Goal{}, apperr.NotFound() // deleted again before it could be read back
}

// DeleteGoal removes a goal of the caller's household.
func (s *Service) DeleteGoal(ctx context.Context, id uuid.UUID) error {
	hh, err := s.householdAndPerson(ctx, nil)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		row, err := dbq.New(tx).GoalsDelete(ctx, dbq.GoalsDeleteParams{ID: id, HouseholdID: hh})
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound()
		}
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, "goal.delete", audit.Target{Type: "goal", ID: id.String()}, goalAudit(row.Kind, row.CategoryID, row.TargetPct, row.TargetCents), nil)
	})
}
