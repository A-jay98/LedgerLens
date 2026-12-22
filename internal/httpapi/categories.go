package httpapi

// Handlers for the categories area. Every operation answers 501 until its task
// replaces the stub; the logic belongs in the feature package.

import (
	"context"

	"github.com/a-jay98/ledgerlens/internal/apperr"
)

// ListCategories is not implemented yet.
func (s *Server) ListCategories(_ context.Context, _ ListCategoriesRequestObject) (ListCategoriesResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// CreateCategory is not implemented yet.
func (s *Server) CreateCategory(_ context.Context, _ CreateCategoryRequestObject) (CreateCategoryResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// ArchiveCategory is not implemented yet.
func (s *Server) ArchiveCategory(_ context.Context, _ ArchiveCategoryRequestObject) (ArchiveCategoryResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// UpdateCategory is not implemented yet.
func (s *Server) UpdateCategory(_ context.Context, _ UpdateCategoryRequestObject) (UpdateCategoryResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}
