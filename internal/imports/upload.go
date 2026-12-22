package imports

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
)

// UploadInput is one uploaded file.
type UploadInput struct {
	// Filename is as the client named it; it is cleaned before it is stored.
	Filename string
	// AccountID is the account the file belongs to; nil to detect it.
	AccountID *uuid.UUID
	// Via is "web" or "shortcut".
	Via    string
	UserID uuid.UUID
	// TokenID is the device token that made a "shortcut" upload; uuid.Nil otherwise.
	TokenID uuid.UUID
	Body    io.Reader
}

// Upload stores the file and queues its import. The same file again returns
// its live import; a file whose import was discarded gets a new one.
func (s *Service) Upload(ctx context.Context, hh uuid.UUID, in UploadInput) (Import, error) {
	if in.Via != "web" && in.Via != "shortcut" {
		return Import{}, fmt.Errorf("imports: unknown upload channel %q", in.Via)
	}
	if in.AccountID != nil {
		if err := s.checkAccount(ctx, s.q, hh, *in.AccountID); err != nil {
			return Import{}, err
		}
	}

	br := bufio.NewReaderSize(in.Body, 4096)
	head, _ := br.Peek(512)
	name := cleanFilename(in.Filename)
	media := sniffMediaType(head, name)

	// The blob is written first: an orphan (the transaction below fails) is
	// harmless, whereas a row pointing at a missing blob is not.
	ref, size, err := s.blobs.Put(ctx, io.LimitReader(br, MaxUploadBytes+1))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return Import{}, tooLarge()
		}
		return Import{}, fmt.Errorf("store upload: %w", err)
	}
	switch {
	case size > MaxUploadBytes:
		_ = s.blobs.Delete(ctx, ref) // over the limit, so no other file can share this content
		return Import{}, tooLarge()
	case size == 0:
		_ = s.blobs.Delete(ctx, ref)
		return Import{}, apperr.Invalid("The file is empty.")
	}

	var importID uuid.UUID
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		fileID, err := q.InsertStatementFile(ctx, dbq.InsertStatementFileParams{
			ID: newID(), HouseholdID: hh, Sha256: string(ref), Filename: name, MediaType: media,
			SizeBytes: size, Via: in.Via, UploadedBy: nonNil(in.UserID),
		})
		switch {
		case err == nil:
		case errors.Is(err, pgx.ErrNoRows):
			// The household has this file already (possibly uploaded a moment
			// ago by a concurrent request: the insert waited for it to commit).
			f, err := q.GetStatementFileBySha(ctx, dbq.GetStatementFileByShaParams{HouseholdID: hh, Sha256: string(ref)})
			if err != nil {
				return err
			}
			fileID = f.ID
		default:
			return err
		}
		id, err := q.InsertImport(ctx, dbq.InsertImportParams{ID: newID(), HouseholdID: hh, FileID: fileID, AccountID: in.AccountID})
		switch {
		case err == nil:
			if err := s.enqueueParse(ctx, tx, hh, id); err != nil {
				return err
			}
			importID = id
			after := map[string]any{"file_id": fileID, "via": in.Via, "size_bytes": size, "account_given": in.AccountID != nil}
			if in.TokenID != uuid.Nil {
				after["device_token_id"] = in.TokenID
			}
			return audit.Record(ctx, tx, "import.upload", audit.Target{Type: "import", ID: id.String()}, nil, after)
		case errors.Is(err, pgx.ErrNoRows):
			importID, err = q.GetLiveImportIDByFile(ctx, dbq.GetLiveImportIDByFileParams{HouseholdID: hh, FileID: fileID})
			return err
		default:
			return err
		}
	})
	if err != nil {
		return Import{}, err
	}
	return s.view(ctx, hh, importID)
}

func tooLarge() error {
	return apperr.New(http.StatusRequestEntityTooLarge, "payload_too_large", "A statement file can be at most 20 MB.")
}

// cleanFilename keeps the base name, drops control characters and bounds the length.
func cleanFilename(s string) string {
	s = strings.ReplaceAll(s, `\`, "/")
	s = path.Base(s)
	if s == "." || s == "/" {
		return ""
	}
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200])
	}
	return strings.TrimSpace(s)
}

// sniffMediaType is a coarse label stored with the file; the extractor decides
// what the content really is.
func sniffMediaType(head []byte, name string) string {
	switch {
	case bytes.HasPrefix(head, []byte("%PDF-")):
		return "application/pdf"
	case bytes.Contains(head, []byte("OFXHEADER")) || bytes.Contains(bytes.ToUpper(head), []byte("<OFX")):
		return "application/x-ofx"
	case strings.HasSuffix(strings.ToLower(name), ".csv"):
		return "text/csv"
	}
	return "application/octet-stream"
}

// checkAccount reports invalid_value unless the account is the household's and not archived.
func (s *Service) checkAccount(ctx context.Context, q *dbq.Queries, hh, id uuid.UUID) error {
	a, err := q.GetAccountForImport(ctx, dbq.GetAccountForImportParams{HouseholdID: hh, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.Invalid("Unknown account.")
	}
	if err != nil {
		return err
	}
	if a.ArchivedAt != nil {
		return apperr.Invalid("The account is archived.")
	}
	return nil
}

func (s *Service) inTx(ctx context.Context, f func(tx pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func newID() uuid.UUID { return uuid.Must(uuid.NewV7()) }

func nonNil(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}
