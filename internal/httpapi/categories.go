package httpapi

import (
	"context"

	"github.com/a-jay98/ledgerlens/internal/ledger"
)

func categoryOut(c ledger.Category) Category {
	out := Category{
		Id: c.ID, ParentId: c.ParentID, Name: c.Name, Kind: CategoryKind(c.Kind), ColorSlot: c.ColorSlot,
		Icon: c.Icon, Sort: c.Sort, Archived: c.Archived,
	}
	if c.Key != "" {
		k := c.Key
		out.Key = &k
	}
	return out
}

func categoryIn(w CategoryWrite) ledger.CategoryInput {
	return ledger.CategoryInput{
		ParentID: w.ParentId, Name: w.Name, Kind: string(w.Kind), ColorSlot: w.ColorSlot, Icon: w.Icon, Sort: w.Sort,
	}
}

// ListCategories lists the category tree, flat.
func (s *Server) ListCategories(ctx context.Context, _ ListCategoriesRequestObject) (ListCategoriesResponseObject, error) {
	cs, err := s.ledger.ListCategories(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Category, len(cs))
	for i, c := range cs {
		out[i] = categoryOut(c)
	}
	return ListCategories200JSONResponse{Categories: out}, nil
}

// CreateCategory adds a category.
func (s *Server) CreateCategory(ctx context.Context, r CreateCategoryRequestObject) (CreateCategoryResponseObject, error) {
	c, err := s.ledger.CreateCategory(ctx, categoryIn(*r.Body))
	if err != nil {
		return nil, err
	}
	return CreateCategory201JSONResponse(categoryOut(c)), nil
}

// UpdateCategory renames, moves or restyles a category.
func (s *Server) UpdateCategory(ctx context.Context, r UpdateCategoryRequestObject) (UpdateCategoryResponseObject, error) {
	c, err := s.ledger.UpdateCategory(ctx, r.Id, categoryIn(*r.Body))
	if err != nil {
		return nil, err
	}
	return UpdateCategory200JSONResponse(categoryOut(c)), nil
}

// ArchiveCategory archives a category.
func (s *Server) ArchiveCategory(ctx context.Context, r ArchiveCategoryRequestObject) (ArchiveCategoryResponseObject, error) {
	if err := s.ledger.ArchiveCategory(ctx, r.Id); err != nil {
		return nil, err
	}
	return ArchiveCategory204Response{}, nil
}

// SuggestCategoriesAgain reopens merchants the model found no category for and queues a run.
func (s *Server) SuggestCategoriesAgain(ctx context.Context, _ SuggestCategoriesAgainRequestObject) (SuggestCategoriesAgainResponseObject, error) {
	n, err := s.llm.AskAgain(ctx)
	if err != nil {
		return nil, err
	}
	return SuggestCategoriesAgain202JSONResponse{Merchants: n}, nil
}
