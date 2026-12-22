package httpapi

// Handlers for the imports area. Every operation answers 501 until its task
// replaces the stub; the logic belongs in the feature package.

import (
	"context"

	"github.com/a-jay98/ledgerlens/internal/apperr"
)

// ListImports is not implemented yet.
func (s *Server) ListImports(_ context.Context, _ ListImportsRequestObject) (ListImportsResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// DiscardImport is not implemented yet.
func (s *Server) DiscardImport(_ context.Context, _ DiscardImportRequestObject) (DiscardImportResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// GetImport is not implemented yet.
func (s *Server) GetImport(_ context.Context, _ GetImportRequestObject) (GetImportResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// DownloadImportFile is not implemented yet.
func (s *Server) DownloadImportFile(_ context.Context, _ DownloadImportFileRequestObject) (DownloadImportFileResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// ForceImport is not implemented yet.
func (s *Server) ForceImport(_ context.Context, _ ForceImportRequestObject) (ForceImportResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// DownloadRedactedLayout is not implemented yet.
func (s *Server) DownloadRedactedLayout(_ context.Context, _ DownloadRedactedLayoutRequestObject) (DownloadRedactedLayoutResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// ResolveImport is not implemented yet.
func (s *Server) ResolveImport(_ context.Context, _ ResolveImportRequestObject) (ResolveImportResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// RetryImport is not implemented yet.
func (s *Server) RetryImport(_ context.Context, _ RetryImportRequestObject) (RetryImportResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// ListStatementStatus is not implemented yet.
func (s *Server) ListStatementStatus(_ context.Context, _ ListStatementStatusRequestObject) (ListStatementStatusResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}
