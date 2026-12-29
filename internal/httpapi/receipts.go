package httpapi

// Handlers for store receipts. The logic lives in internal/orders.

import (
	"bytes"
	"context"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/orders"
)

func (s *Server) receiptOut(ctx context.Context, r orders.Receipt) (Receipt, error) {
	out := Receipt{
		Id: r.ID, Status: ReceiptStatus(r.Status), Problem: ReceiptProblem(r.Problem), Merchant: r.Merchant,
		PurchasedOn: dateOnly(r.PurchasedOn), TaxCents: r.TaxCents, TotalCents: r.TotalCents, Refund: r.Refund,
		HasPage: r.HasPage, CreatedAt: r.CreatedAt, Items: make([]ReceiptItem, len(r.Items)), Candidates: []Txn{},
	}
	for i, it := range r.Items {
		out.Items[i] = ReceiptItem{
			Id: it.ID, Name: it.Name, Quantity: it.Quantity, NetCents: it.NetCents(), TaxCents: it.TaxCents, Unsure: it.Unsure,
			Top: it.Top, Bottom: it.Bottom, CategoryId: it.CategoryID, CategorySource: ReceiptItemCategorySource(it.CategorySource),
		}
	}
	if r.TxnID != nil {
		t, err := s.ledger.GetTxn(ctx, *r.TxnID)
		if err != nil {
			return Receipt{}, err
		}
		x := txnOut(t)
		out.Txn = &x
	}
	for _, id := range r.Candidates {
		t, err := s.ledger.GetTxn(ctx, id)
		if err != nil {
			return Receipt{}, err
		}
		out.Candidates = append(out.Candidates, txnOut(t))
	}
	return out, nil
}

// ListReceipts lists the latest receipts.
func (s *Server) ListReceipts(ctx context.Context, r ListReceiptsRequestObject) (ListReceiptsResponseObject, error) {
	open := r.Params.Open != nil && *r.Params.Open
	limit := 0
	if r.Params.Limit != nil {
		limit = *r.Params.Limit
	}
	list, err := s.orders.ListReceipts(ctx, open, limit)
	if err != nil {
		return nil, err
	}
	out := ListReceipts200JSONResponse{Receipts: make([]Receipt, len(list))}
	for i, x := range list {
		if out.Receipts[i], err = s.receiptOut(ctx, x); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// UploadReceipt stores a receipt and queues its reading.
func (s *Server) UploadReceipt(ctx context.Context, r UploadReceiptRequestObject) (UploadReceiptResponseObject, error) {
	x, err := s.orders.UploadReceipt(ctx, r.Params.Txn, r.Body)
	if err != nil {
		return nil, err
	}
	out, err := s.receiptOut(ctx, x)
	return UploadReceipt202JSONResponse(out), err
}

// GetReceipt returns one receipt.
func (s *Server) GetReceipt(ctx context.Context, r GetReceiptRequestObject) (GetReceiptResponseObject, error) {
	x, err := s.orders.GetReceipt(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	out, err := s.receiptOut(ctx, x)
	return GetReceipt200JSONResponse(out), err
}

// SaveReceipt accepts a receipt as a person left it.
func (s *Server) SaveReceipt(ctx context.Context, r SaveReceiptRequestObject) (SaveReceiptResponseObject, error) {
	if r.Body == nil {
		return nil, apperr.Invalid("a body is required")
	}
	b := r.Body
	in := orders.ReceiptInput{
		Merchant: b.Merchant, PurchasedOn: b.PurchasedOn.Time, TaxCents: b.TaxCents, TotalCents: b.TotalCents, TxnID: b.TxnId,
		Items: make([]orders.ReceiptItemInput, len(b.Items)),
	}
	for i, it := range b.Items {
		in.Items[i] = orders.ReceiptItemInput{ID: it.Id, Name: it.Name, NetCents: it.NetCents, CategoryID: it.CategoryId}
	}
	x, err := s.orders.SaveReceipt(ctx, r.Id, in)
	if err != nil {
		return nil, err
	}
	out, err := s.receiptOut(ctx, x)
	return SaveReceipt200JSONResponse(out), err
}

// DeleteReceipt removes a receipt, its file and the split it made.
func (s *Server) DeleteReceipt(ctx context.Context, r DeleteReceiptRequestObject) (DeleteReceiptResponseObject, error) {
	if err := s.orders.DeleteReceipt(ctx, r.Id); err != nil {
		return nil, err
	}
	return DeleteReceipt204Response{}, nil
}

// GetReceiptPage returns the straightened picture.
func (s *Server) GetReceiptPage(ctx context.Context, r GetReceiptPageRequestObject) (GetReceiptPageResponseObject, error) {
	b, err := s.orders.ReceiptPage(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	return GetReceiptPage200ImagejpegResponse{Body: bytes.NewReader(b), ContentLength: int64(len(b))}, nil
}
