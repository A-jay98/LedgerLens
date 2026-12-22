package httpapi

// Handlers for the imports area (except /statements, which belongs to the
// reminders task). The logic lives in internal/imports; this file maps types.

import (
	"context"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/identity"
	"github.com/a-jay98/ledgerlens/internal/imports"
	"github.com/a-jay98/ledgerlens/internal/statement/csvfile"
)

// ListImports lists the household's imports, newest first.
func (s *Server) ListImports(ctx context.Context, req ListImportsRequestObject) (ListImportsResponseObject, error) {
	hh, err := identity.HouseholdID(ctx)
	if err != nil {
		return nil, err
	}
	limit := 50
	if req.Params.Limit != nil {
		limit = *req.Params.Limit
	}
	list, err := s.imports.List(ctx, hh, req.Params.AccountId, limit)
	if err != nil {
		return nil, err
	}
	out := make([]Import, len(list))
	for i, im := range list {
		out[i] = importDTO(im)
	}
	return ListImports200JSONResponse{Imports: out}, nil
}

// GetImport returns one import with its staged lines.
func (s *Server) GetImport(ctx context.Context, req GetImportRequestObject) (GetImportResponseObject, error) {
	hh, err := identity.HouseholdID(ctx)
	if err != nil {
		return nil, err
	}
	d, err := s.imports.Get(ctx, hh, req.Id)
	if err != nil {
		return nil, err
	}
	lines := make([]ImportLine, len(d.Lines))
	for i, l := range d.Lines {
		lines[i] = ImportLine{
			LineNo: l.LineNo, PostedOn: openapi_types.Date{Time: l.PostedOn}, AmountCents: l.AmountCents,
			Description: l.Description, Duplicate: l.Duplicate,
		}
		if l.TxnOn != nil {
			lines[i].TxnOn = &openapi_types.Date{Time: *l.TxnOn}
		}
		if l.Cardholder != "" {
			c := l.Cardholder
			lines[i].Cardholder = &c
		}
	}
	suspects := d.Suspects
	if suspects == nil {
		suspects = []int{}
	}
	out := ImportDetail{Import: importDTO(d.Import), Lines: lines, Suspects: suspects}
	out.SuggestedAccountId = d.SuggestedAccount
	if d.CSV != nil {
		pv := &CsvPreview{
			Delimiter: d.CSV.Delimiter, Rows: d.CSV.Rows, Columns: d.CSV.Columns,
			Guess: CsvProfile(d.CSV.Guess), DateFormats: d.CSV.DateFormats,
		}
		if pv.Rows == nil {
			pv.Rows = [][]string{}
		}
		if pv.DateFormats == nil {
			pv.DateFormats = []string{}
		}
		if d.CSV.Preset != "" {
			pv.Preset = &d.CSV.Preset
		}
		out.Csv = pv
	}
	return GetImport200JSONResponse(out), nil
}

// DiscardImport drops an import and its transactions.
func (s *Server) DiscardImport(ctx context.Context, req DiscardImportRequestObject) (DiscardImportResponseObject, error) {
	hh, err := identity.HouseholdID(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.imports.Discard(ctx, hh, req.Id); err != nil {
		return nil, err
	}
	return DiscardImport204Response{}, nil
}

// ResolveImport answers what a held import needs and queues it again.
func (s *Server) ResolveImport(ctx context.Context, req ResolveImportRequestObject) (ResolveImportResponseObject, error) {
	hh, err := identity.HouseholdID(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	if b == nil {
		return nil, apperr.Invalid("A body is required.")
	}
	a := imports.Answers{AccountID: b.AccountId, OpeningCents: b.OpeningCents, ClosingCents: b.ClosingCents}
	if b.CsvProfile != nil {
		p := csvfile.Profile(*b.CsvProfile)
		a.CSV = &p
	}
	if b.AllowOverlap != nil {
		a.AllowOverlap = *b.AllowOverlap
	}
	if b.FlipLines != nil {
		a.FlipLines = *b.FlipLines
	}
	im, err := s.imports.Resolve(ctx, hh, req.Id, a)
	if err != nil {
		return nil, err
	}
	return ResolveImport202JSONResponse(importDTO(im)), nil
}

// RetryImport parses the stored file again.
func (s *Server) RetryImport(ctx context.Context, req RetryImportRequestObject) (RetryImportResponseObject, error) {
	hh, err := identity.HouseholdID(ctx)
	if err != nil {
		return nil, err
	}
	im, err := s.imports.Retry(ctx, hh, req.Id)
	if err != nil {
		return nil, err
	}
	return RetryImport202JSONResponse(importDTO(im)), nil
}

// ForceImport commits an unbalanced import on an admin's say-so.
func (s *Server) ForceImport(ctx context.Context, req ForceImportRequestObject) (ForceImportResponseObject, error) {
	hh, err := identity.HouseholdID(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, apperr.Invalid("A reason is required.")
	}
	im, err := s.imports.Force(ctx, hh, req.Id, identity.PrincipalFrom(ctx).UserID, req.Body.Reason)
	if err != nil {
		return nil, err
	}
	return ForceImport200JSONResponse(importDTO(im)), nil
}

// DownloadImportFile returns the original upload.
func (s *Server) DownloadImportFile(ctx context.Context, req DownloadImportFileRequestObject) (DownloadImportFileResponseObject, error) {
	hh, err := identity.HouseholdID(ctx)
	if err != nil {
		return nil, err
	}
	f, err := s.imports.OpenFile(ctx, hh, req.Id)
	if err != nil {
		return nil, err
	}
	return DownloadImportFile200ApplicationoctetStreamResponse{Body: f.Body, ContentLength: f.Size}, nil
}

// DownloadRedactedLayout returns the statement's text with names and digits masked.
func (s *Server) DownloadRedactedLayout(ctx context.Context, req DownloadRedactedLayoutRequestObject) (DownloadRedactedLayoutResponseObject, error) {
	hh, err := identity.HouseholdID(ctx)
	if err != nil {
		return nil, err
	}
	text, err := s.imports.Redacted(ctx, hh, req.Id)
	if err != nil {
		return nil, err
	}
	return DownloadRedactedLayout200TextResponse(text), nil
}

// ListStatementStatus reports per account whether this cycle's statement is in.
func (s *Server) ListStatementStatus(ctx context.Context, _ ListStatementStatusRequestObject) (ListStatementStatusResponseObject, error) {
	hh, err := identity.HouseholdID(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.imports.StatementStatus(ctx, hh)
	if err != nil {
		return nil, err
	}
	out := make([]StatementStatus, 0, len(list))
	for _, a := range list {
		d := StatementStatus{
			AccountId: a.AccountID, State: StatementState(a.State), HeldImportId: a.HeldImportID,
			ExpectedOn: dateOnly(a.ExpectedOn), LastPeriodEnd: dateOnly(a.LastPeriodEnd),
		}
		if len(a.MissingMonths) > 0 {
			d.MissingMonths = &a.MissingMonths
		}
		out = append(out, d)
	}
	return ListStatementStatus200JSONResponse{Accounts: out}, nil
}

func dateOnly(t *time.Time) *openapi_types.Date {
	if t == nil {
		return nil
	}
	return &openapi_types.Date{Time: *t}
}

func importDTO(im imports.Import) Import {
	out := Import{
		Id: im.ID, FileName: im.FileName, Sha256: im.SHA256, Via: ImportVia(im.Via), Status: ImportStatus(im.Status),
		Detail: im.Detail, AccountId: im.AccountID, ParserId: im.ParserID, OcrUsed: im.OCRUsed,
		OpeningCents: im.Opening, ClosingCents: im.Closing, LinesCents: im.LinesCents, DiffCents: im.Diff,
		Gap: im.Gap, LineCount: im.LineCount, NewCount: im.NewCount, ReviewCount: im.ReviewCount,
		CreatedAt: im.CreatedAt, CommittedAt: im.CommittedAt,
	}
	if im.Problem != "" {
		p := ImportProblem(im.Problem)
		out.Problem = &p
	}
	if im.BalanceSource != "" {
		b := ImportBalanceSource(im.BalanceSource)
		out.BalanceSource = &b
	}
	if im.PeriodStart != nil {
		out.PeriodStart = &openapi_types.Date{Time: *im.PeriodStart}
	}
	if im.PeriodEnd != nil {
		out.PeriodEnd = &openapi_types.Date{Time: *im.PeriodEnd}
	}
	return out
}
