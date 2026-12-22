package ledger

import (
	"context"
	"net/http"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
)

// Category kinds.
const (
	CategorySpend  = "spend"
	CategoryIncome = "income"
)

// MaxCategoryDepth is the deepest a category may sit; top level is 1.
const MaxCategoryDepth = 4

// CodeCategoryInUse is the 409 code for archiving a category that rules or
// live children still point at.
const CodeCategoryInUse = "category_in_use"

// Category is one node of the category tree. ColorSlot (1 to 8, 0 = other) and
// Kind belong to the top-level ancestor; children carry copies of them.
type Category struct {
	ID        uuid.UUID
	ParentID  *uuid.UUID
	Key       string // set on built-in categories
	Name      string
	Kind      string
	ColorSlot int
	Icon      string
	Sort      int
	Archived  bool
}

// CategoryInput is what creating or replacing a category takes. ColorSlot is
// nil to keep the current one (new top-level categories get the first unused
// slot). Children ignore Kind and ColorSlot and inherit their parent's.
type CategoryInput struct {
	ParentID  *uuid.UUID
	Name      string
	Kind      string
	ColorSlot *int
	Icon      *string
	Sort      *int
}

// ListCategories returns the whole tree as a flat list, archived included.
func (s *Service) ListCategories(ctx context.Context) ([]Category, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return nil, err
	}
	return loadCategories(ctx, s.setupQueries(), sc.household)
}

func loadCategories(ctx context.Context, q *dbq.Queries, household uuid.UUID) ([]Category, error) {
	rows, err := q.ListHouseholdCategories(ctx, household)
	if err != nil {
		return nil, err
	}
	out := make([]Category, len(rows))
	for i, r := range rows {
		out[i] = Category{
			ID: r.ID, ParentID: r.ParentID, Key: deref(r.Key), Name: r.Name, Kind: r.Kind,
			ColorSlot: int(r.ColorSlot), Icon: r.Icon, Sort: int(r.Sort), Archived: r.ArchivedAt != nil,
		}
	}
	return out, nil
}

// tree indexes a flat category list.
type tree struct {
	byID     map[uuid.UUID]Category
	children map[uuid.UUID][]uuid.UUID
}

func newTree(cats []Category) tree {
	t := tree{byID: make(map[uuid.UUID]Category, len(cats)), children: map[uuid.UUID][]uuid.UUID{}}
	for _, c := range cats {
		t.byID[c.ID] = c
		if c.ParentID != nil {
			t.children[*c.ParentID] = append(t.children[*c.ParentID], c.ID)
		}
	}
	return t
}

// depth is 1 for a top-level category.
func (t tree) depth(id uuid.UUID) int {
	d := 0
	for cur := &id; cur != nil && d <= len(t.byID); d++ {
		c, ok := t.byID[*cur]
		if !ok {
			break
		}
		cur = c.ParentID
	}
	return d
}

// height is the number of levels in the subtree under id, id included.
func (t tree) height(id uuid.UUID) int {
	h := 0
	for _, c := range t.children[id] {
		h = max(h, t.height(c))
	}
	return h + 1
}

// subtree is id and everything below it.
func (t tree) subtree(id uuid.UUID) []uuid.UUID {
	out := []uuid.UUID{id}
	for _, c := range t.children[id] {
		out = append(out, t.subtree(c)...)
	}
	return out
}

func (t tree) isUnder(id, ancestor uuid.UUID) bool {
	return slices.Contains(t.subtree(ancestor), id)
}

// CreateCategory adds a category.
func (s *Service) CreateCategory(ctx context.Context, in CategoryInput) (Category, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return Category{}, err
	}
	in, err = validateCategory(in)
	if err != nil {
		return Category{}, err
	}
	id := uuid.Must(uuid.NewV7())
	var out Category
	err = s.inSetupTx(ctx, sc.household, "category", func(q *dbq.Queries, tx pgx.Tx) error {
		cats, err := loadCategories(ctx, q, sc.household)
		if err != nil {
			return err
		}
		t := newTree(cats)
		kind, slot, err := resolveStyle(t, cats, in, uuid.Nil, nil)
		if err != nil {
			return err
		}
		if in.ParentID != nil && t.depth(*in.ParentID) >= MaxCategoryDepth {
			return apperr.Invalid("categories can be at most 4 levels deep")
		}
		sort := 0
		if in.Sort != nil {
			sort = *in.Sort
		} else {
			sort = nextSort(cats, in.ParentID)
		}
		icon := "dots"
		if in.Icon != nil && *in.Icon != "" {
			icon = *in.Icon
		} else if in.ParentID != nil {
			icon = t.byID[*in.ParentID].Icon
		}
		if err := q.InsertHouseholdCategory(ctx, dbq.InsertHouseholdCategoryParams{
			ID: id, HouseholdID: sc.household, ParentID: in.ParentID, Name: in.Name, Kind: kind,
			ColorSlot: int16(slot), Icon: icon, Sort: int32(sort), //nolint:gosec // validated ranges
		}); err != nil {
			if isUniqueViolation(err) {
				return apperr.Conflict("a category with that name already exists here")
			}
			return err
		}
		if err := audit.Record(ctx, tx, "category.create", auditTarget("category", id), nil, map[string]any{"kind": kind}); err != nil {
			return err
		}
		return loadOne(ctx, q, sc.household, id, &out)
	})
	return out, err
}

// UpdateCategory renames, moves or restyles a category. Its subtree follows a
// move or a recolour.
func (s *Service) UpdateCategory(ctx context.Context, id uuid.UUID, in CategoryInput) (Category, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return Category{}, err
	}
	in, err = validateCategory(in)
	if err != nil {
		return Category{}, err
	}
	var out Category
	err = s.inSetupTx(ctx, sc.household, "category", func(q *dbq.Queries, tx pgx.Tx) error {
		cats, err := loadCategories(ctx, q, sc.household)
		if err != nil {
			return err
		}
		t := newTree(cats)
		cur, ok := t.byID[id]
		if !ok {
			return apperr.NotFound()
		}
		if in.ParentID != nil {
			if *in.ParentID == id || t.isUnder(*in.ParentID, id) {
				return apperr.Invalid("a category cannot move under itself")
			}
			if t.depth(*in.ParentID)+t.height(id) > MaxCategoryDepth {
				return apperr.Invalid("categories can be at most 4 levels deep")
			}
		}
		if in.ParentID == nil && in.ColorSlot == nil {
			// Top level without a colour asked for: keep the one it shows.
			c := cur.ColorSlot
			in.ColorSlot = &c
		}
		kind, slot, err := resolveStyle(t, cats, in, id, cur.ParentID)
		if err != nil {
			return err
		}
		icon, sort := cur.Icon, cur.Sort
		if in.Icon != nil && *in.Icon != "" {
			icon = *in.Icon
		}
		if in.Sort != nil {
			sort = *in.Sort
		}
		if err := q.UpdateHouseholdCategory(ctx, dbq.UpdateHouseholdCategoryParams{
			ID: id, HouseholdID: sc.household, ParentID: in.ParentID, Name: in.Name, Kind: kind,
			ColorSlot: int16(slot), Icon: icon, Sort: int32(sort), //nolint:gosec // validated ranges
		}); err != nil {
			if isUniqueViolation(err) {
				return apperr.Conflict("a category with that name already exists here")
			}
			return err
		}
		// Everything below takes the same kind and colour.
		below := t.subtree(id)[1:]
		if len(below) > 0 {
			if err := q.SetCategoryStyle(ctx, dbq.SetCategoryStyleParams{Household: sc.household, Ids: below, Kind: kind, ColorSlot: int16(slot)}); err != nil { //nolint:gosec // validated
				return err
			}
		}
		if err := audit.Record(ctx, tx, "category.update", auditTarget("category", id),
			map[string]any{"kind": cur.Kind}, map[string]any{"kind": kind}); err != nil {
			return err
		}
		return loadOne(ctx, q, sc.household, id, &out)
	})
	return out, err
}

// ArchiveCategory retires a category. It answers 409 category_in_use while a
// rule sets it or a live child sits under it. Transactions keep it.
func (s *Service) ArchiveCategory(ctx context.Context, id uuid.UUID) error {
	sc, err := s.scope(ctx)
	if err != nil {
		return err
	}
	return s.inSetupTx(ctx, sc.household, "category", func(q *dbq.Queries, tx pgx.Tx) error {
		cats, err := loadCategories(ctx, q, sc.household)
		if err != nil {
			return err
		}
		t := newTree(cats)
		cur, ok := t.byID[id]
		if !ok {
			return apperr.NotFound()
		}
		if cur.Archived {
			return nil
		}
		for _, c := range t.children[id] {
			if !t.byID[c].Archived {
				return apperr.New(http.StatusConflict, CodeCategoryInUse, "the category has subcategories")
			}
		}
		n, err := q.CountRulesForCategory(ctx, dbq.CountRulesForCategoryParams{HouseholdID: sc.household, SetCategoryID: &id})
		if err != nil {
			return err
		}
		if n > 0 {
			return apperr.New(http.StatusConflict, CodeCategoryInUse, "rules use the category")
		}
		if err := q.ArchiveHouseholdCategory(ctx, dbq.ArchiveHouseholdCategoryParams{ID: id, HouseholdID: sc.household}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, "category.archive", auditTarget("category", id), nil, nil)
	})
}

func loadOne(ctx context.Context, q *dbq.Queries, household, id uuid.UUID, out *Category) error {
	cats, err := loadCategories(ctx, q, household)
	if err != nil {
		return err
	}
	for _, c := range cats {
		if c.ID == id {
			*out = c
			return nil
		}
	}
	return apperr.NotFound()
}

func validateCategory(in CategoryInput) (CategoryInput, error) {
	name, err := cleanName("name", in.Name, 60)
	if err != nil {
		return in, err
	}
	in.Name = name
	if in.Kind != CategorySpend && in.Kind != CategoryIncome {
		return in, apperr.Invalid("kind must be spend or income")
	}
	if in.ColorSlot != nil && (*in.ColorSlot < 0 || *in.ColorSlot > 8) {
		return in, apperr.Invalid("colorSlot must be 0 to 8")
	}
	if in.Icon != nil && len(*in.Icon) > 30 {
		return in, apperr.Invalid("icon must be at most 30 characters")
	}
	if in.Sort != nil && (*in.Sort < -1_000_000 || *in.Sort > 1_000_000) {
		return in, apperr.Invalid("sort is out of range")
	}
	return in, nil
}

// resolveStyle decides kind and colour: a child takes its parent's; a top-level
// category takes what was asked, else the first slot no live top-level
// category uses. self is the category being edited (uuid.Nil for a new one).
func resolveStyle(t tree, cats []Category, in CategoryInput, self uuid.UUID, keepParent *uuid.UUID) (kind string, slot int, err error) {
	if in.ParentID != nil {
		p, ok := t.byID[*in.ParentID]
		if !ok {
			return "", 0, apperr.Invalid("parentId is not a category in this household")
		}
		if p.Archived && (keepParent == nil || *keepParent != p.ID) {
			return "", 0, apperr.Invalid("parentId is archived")
		}
		return p.Kind, p.ColorSlot, nil
	}
	if in.ColorSlot != nil {
		return in.Kind, *in.ColorSlot, nil
	}
	used := map[int]bool{}
	for _, c := range cats {
		if c.ParentID == nil && !c.Archived && c.ID != self {
			used[c.ColorSlot] = true
		}
	}
	for s := 1; s <= 8; s++ {
		if !used[s] {
			return in.Kind, s, nil
		}
	}
	return in.Kind, 0, nil
}

func nextSort(cats []Category, parent *uuid.UUID) int {
	n := 0
	for _, c := range cats {
		if (c.ParentID == nil) == (parent == nil) && (parent == nil || *c.ParentID == *parent) {
			n = max(n, c.Sort+1)
		}
	}
	return n
}
