// Package apperr holds the one error type feature code returns to have the
// HTTP layer answer with a specific problem (status, stable code, detail).
// Any area can use it without touching the API's error handler.
package apperr

import (
	"errors"
	"net/http"
)

// Error is an API problem. Detail is shown to the client, so it must never
// carry internals, descriptors, amounts or names.
type Error struct {
	Status int
	Code   string
	Detail string
}

// Error implements error.
func (e *Error) Error() string {
	if e.Detail == "" {
		return e.Code
	}
	return e.Code + ": " + e.Detail
}

// New returns a problem with the given status and code.
func New(status int, code, detail string) *Error {
	return &Error{Status: status, Code: code, Detail: detail}
}

// As returns the *Error in err's chain, if any.
func As(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}

// Stable codes shared across areas.
const (
	CodeNotImplemented = "not_implemented"
	CodeNotFound       = "not_found"
	CodeInvalidValue   = "invalid_value"
	CodeConflict       = "conflict"
)

// ErrNotImplemented marks an operation whose feature is not built yet.
var ErrNotImplemented = New(http.StatusNotImplemented, CodeNotImplemented, "")

// NotFound is a 404 for an id that does not exist in the caller's household.
func NotFound() *Error { return New(http.StatusNotFound, CodeNotFound, "") }

// Invalid is a 400 invalid_value with a client-safe detail.
func Invalid(detail string) *Error { return New(http.StatusBadRequest, CodeInvalidValue, detail) }

// Conflict is a 409 with a client-safe detail.
func Conflict(detail string) *Error { return New(http.StatusConflict, CodeConflict, detail) }
