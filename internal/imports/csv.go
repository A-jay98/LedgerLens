package imports

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/blob"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/statement"
	"github.com/a-jay98/ledgerlens/internal/statement/csvfile"
)

// Details shown with a CSV that waits for its columns to be mapped.
const (
	csvFirstTime = "Map this file's columns once. The mapping is saved on the account, so the next CSV from it imports by itself."
	csvNoFit     = "None of the saved mappings fits this file. Map its columns; the mapping is saved on the account."
)

// csvParser picks how to read a CSV document: the profile saved on the import's
// account, or, when no account is chosen yet, the only account whose saved
// profile reads the whole file. Nothing is guessed: a file that no saved
// profile reads is held as unknown_layout, where the person maps its columns.
// account is set when this chose the account; held when the import now waits.
func (s *Service) csvParser(ctx context.Context, hh, id uuid.UUID, doc statement.Document) (p statement.Parser, account uuid.UUID, held bool, err error) {
	chosen, err := s.q.GetImportAccountID(ctx, dbq.GetImportAccountIDParams{HouseholdID: hh, ID: id})
	if err != nil {
		return nil, uuid.Nil, false, err
	}
	rows, err := s.q.ListCSVProfiles(ctx, hh)
	if err != nil {
		return nil, uuid.Nil, false, err
	}
	type cand struct {
		id uuid.UUID
		p  csvfile.Profile
	}
	var cands []cand
	for _, r := range rows {
		var prof csvfile.Profile
		if json.Unmarshal(r.CsvProfile, &prof) != nil || prof.Validate() != nil {
			continue // a damaged stored profile is the same as none
		}
		cands = append(cands, cand{r.ID, prof})
	}
	if chosen != nil {
		i := slices.IndexFunc(cands, func(c cand) bool { return c.id == *chosen })
		if i < 0 {
			return nil, uuid.Nil, true, s.holdQueued(ctx, hh, id, StatusNeedsInput, ProblemUnknownLayout, csvFirstTime)
		}
		return csvfile.Parser{Profile: cands[i].p}, uuid.Nil, false, nil
	}
	text := statement.DecodeText(doc.Data)
	var fits []cand
	for _, c := range cands {
		if _, err := csvfile.Read(text, c.p); err == nil {
			fits = append(fits, c)
		}
	}
	switch len(fits) {
	case 1:
		return csvfile.Parser{Profile: fits[0].p}, fits[0].id, false, nil
	case 0:
		detail := csvFirstTime
		if len(cands) > 0 {
			detail = csvNoFit
		}
		return nil, uuid.Nil, true, s.holdQueued(ctx, hh, id, StatusNeedsInput, ProblemUnknownLayout, detail)
	default:
		// Several accounts read it alike (say, two cards of one bank): the person picks.
		return nil, uuid.Nil, true, s.holdQueued(ctx, hh, id, StatusNeedsInput, ProblemAccountUnknown,
			"Choose the account this statement belongs to.")
	}
}

// isCSV reports whether the import's stored file is a CSV.
func (s *Service) isCSV(ctx context.Context, hh, id uuid.UUID) (bool, error) {
	f, err := s.q.GetImportFile(ctx, dbq.GetImportFileParams{HouseholdID: hh, ID: id})
	if err != nil {
		return false, err
	}
	return f.MediaType == statement.MediaCSV, nil
}

// csvPreview builds what the mapping form shows, for a CSV import that waits
// for input or does not balance. It is nil for any other import.
func (s *Service) csvPreview(ctx context.Context, hh uuid.UUID, im Import) (*csvfile.Preview, error) {
	if im.Status != StatusNeedsInput && im.Status != StatusUnbalanced {
		return nil, nil
	}
	if csv, err := s.isCSV(ctx, hh, im.ID); err != nil || !csv {
		return nil, err
	}
	file, err := s.q.GetImportFile(ctx, dbq.GetImportFileParams{HouseholdID: hh, ID: im.ID})
	if err != nil {
		return nil, err
	}
	data, err := s.readBlob(ctx, blob.Ref(file.Sha256))
	if err != nil {
		return nil, nil //nolint:nilerr // a missing file only means no preview
	}
	pv := csvfile.Inspect(statement.DecodeText(data))
	return &pv, nil
}

// applyCSVProfile saves a mapping on the import's account and clears what was
// read with the old one, inside the resolve transaction.
func (s *Service) applyCSVProfile(ctx context.Context, q *dbq.Queries, tx pgx.Tx, hh, id uuid.UUID, account *uuid.UUID, p csvfile.Profile) error {
	if err := p.Validate(); err != nil {
		return apperr.Invalid("The column mapping is not usable: " + err.Error() + ".")
	}
	if account == nil {
		return apperr.Invalid("Choose the account this mapping belongs to.")
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	n, err := q.SetAccountCSVProfile(ctx, dbq.SetAccountCSVProfileParams{ID: *account, HouseholdID: hh, CsvProfile: raw})
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("account vanished") // checkAccount ran in this transaction, so this is a race with a delete
	}
	if err := q.ResetImportLines(ctx, id); err != nil {
		return err
	}
	if err := q.ResetImportForRetry(ctx, id); err != nil {
		return err
	}
	return audit.Record(ctx, tx, "account.csv_profile", audit.Target{Type: "account", ID: account.String()}, nil,
		map[string]any{"via": "import", "import": id})
}
