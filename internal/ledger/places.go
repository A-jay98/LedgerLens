package ledger

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/pipeline"
)

// maxPlaceName is the longest name a person may give a place.
const maxPlaceName = 80

// Place is a merchant as the places list shows it.
type Place struct {
	ID         uuid.UUID
	Name       string
	Named      bool
	Sample     string
	TxnCount   int
	SpentCents int64
	LastOn     *time.Time
	CategoryID *uuid.UUID
	AliasCount int
}

func placeFrom(r dbq.PlacesListRow) Place {
	p := Place{
		ID: r.ID, Name: r.DisplayName, Named: r.UserNamed, Sample: r.Sample, TxnCount: int(r.TxnCount),
		SpentCents: r.SpentCents, AliasCount: int(r.AliasCount),
	}
	if r.CategoryID != nil {
		c := *r.CategoryID
		p.CategoryID = &c
	}
	if r.LastOn.Valid {
		t := r.LastOn.Time
		p.LastOn = &t
	}
	return p
}

// ListPlaces lists merchants that have transactions: filter is "unnamed"
// (default), "named" or "all". Biggest spending first.
func (s *Service) ListPlaces(ctx context.Context, filter, q string, limit int) ([]Place, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return nil, err
	}
	switch filter {
	case "":
		filter = "unnamed"
	case "unnamed", "named", "all":
	default:
		return nil, apperr.Invalid("filter must be unnamed, named or all")
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.setupQueries().PlacesList(ctx, dbq.PlacesListParams{
		HouseholdID: sc.household, Filter: filter, Q: q, MaxRows: int32(limit),
	})
	if err != nil {
		return nil, err
	}
	out := make([]Place, len(rows))
	for i, r := range rows {
		out[i] = placeFrom(r)
	}
	return out, nil
}

// NamePlace gives a merchant a name a person typed. A name already used by
// another merchant (case ignored) merges the two into that one: transactions,
// rules, and later imports of either descriptor follow it. A category makes
// the merchant's user rule, as "Always use this" does. The returned place is
// the one that was kept. Nothing here reaches a language model: a named
// merchant counts as already asked.
func (s *Service) NamePlace(ctx context.Context, id uuid.UUID, name string, category *uuid.UUID) (Place, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return Place{}, err
	}
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || utf8.RuneCountInString(name) > maxPlaceName || strings.ContainsFunc(name, unicode.IsControl) {
		return Place{}, apperr.Invalid("the name must be 1 to 80 characters, without control characters")
	}
	kept := id
	err = s.inSetupTx(ctx, sc.household, "place", func(q *dbq.Queries, tx pgx.Tx) error {
		m, err := q.PlaceLock(ctx, dbq.PlaceLockParams{ID: id, HouseholdID: sc.household})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound()
			}
			return err
		}
		key := m.Key
		if category != nil {
			cats, err := loadCategories(ctx, q, sc.household)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(cats, func(c Category) bool { return c.ID == *category && !c.Archived }) {
				return apperr.Invalid("category not found")
			}
		}
		other, err := q.PlaceFindByName(ctx, dbq.PlaceFindByNameParams{HouseholdID: sc.household, ID: id, Lower: name})
		merged := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if merged {
			if err := mergeMerchants(ctx, q, sc.household, id, m.Key, other.ID, other.Key); err != nil {
				return err
			}
			kept, key = other.ID, other.Key
			if other.UserNamed {
				name = other.DisplayName // the spelling the person chose first
			}
		}
		if err := q.PlaceRename(ctx, dbq.PlaceRenameParams{ID: kept, HouseholdID: sc.household, DisplayName: name}); err != nil {
			return err
		}
		if category != nil {
			if err := s.rememberMerchant(ctx, q, tx, sc.household, key, category, nil, false, ""); err != nil {
				return err
			}
		}
		// Ids only: the name is user text and stays out of the audit trail.
		if err := audit.Record(ctx, tx, "place.name", auditTarget("merchant", kept), nil,
			map[string]any{"merged": merged, "category": category}); err != nil {
			return err
		}
		return pipeline.EnqueueTx(ctx, s.jobs, tx, sc.household)
	})
	if err != nil {
		return Place{}, err
	}
	rows, err := s.setupQueries().PlacesList(ctx, dbq.PlacesListParams{
		HouseholdID: sc.household, MerchantID: &kept, Filter: "all", MaxRows: 1,
	})
	if err != nil {
		return Place{}, err
	}
	if len(rows) == 0 {
		m, err := s.setupQueries().PlaceGet(ctx, dbq.PlaceGetParams{ID: kept, HouseholdID: sc.household})
		if err != nil {
			return Place{}, apperr.NotFound()
		}
		return Place{ID: m.ID, Name: m.DisplayName, Named: m.UserNamed}, nil
	}
	return placeFrom(rows[0]), nil
}

// mergeMerchants folds one merchant into another. The folded merchant's key
// stays as an alias so imports of that descriptor land on the kept one;
// its recurring series go with it and the pipeline rebuilds them on the
// combined history.
func mergeMerchants(ctx context.Context, q *dbq.Queries, hh, from uuid.UUID, fromKey string, to uuid.UUID, toKey string) error {
	if err := q.PlaceMoveTxns(ctx, dbq.PlaceMoveTxnsParams{HouseholdID: hh, FromID: from, ToID: to}); err != nil {
		return err
	}
	if err := q.PlaceCarrySeriesState(ctx, dbq.PlaceCarrySeriesStateParams{HouseholdID: hh, FromID: from, ToID: to}); err != nil {
		return err
	}
	if err := q.PlaceMoveUserSeries(ctx, dbq.PlaceMoveUserSeriesParams{HouseholdID: hh, FromID: from, ToID: to}); err != nil {
		return err
	}
	if err := q.PlaceMoveAliases(ctx, dbq.PlaceMoveAliasesParams{HouseholdID: hh, FromID: from, ToID: to}); err != nil {
		return err
	}
	if err := q.PlaceAddAlias(ctx, dbq.PlaceAddAliasParams{HouseholdID: hh, Key: fromKey, MerchantID: to}); err != nil {
		return err
	}
	if err := q.PlaceMoveRules(ctx, dbq.PlaceMoveRulesParams{HouseholdID: hh, FromKey: fromKey, ToKey: toKey}); err != nil {
		return err
	}
	if err := q.PlaceDeleteRules(ctx, dbq.PlaceDeleteRulesParams{HouseholdID: hh, Key: fromKey}); err != nil {
		return err
	}
	return q.PlaceDeleteMerchant(ctx, dbq.PlaceDeleteMerchantParams{ID: from, HouseholdID: hh})
}
