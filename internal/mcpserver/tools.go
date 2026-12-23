package mcpserver

import (
	"context"
	"errors"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/audit"
)

// toolError is a message safe to show the model: a stable code and a detail
// written for clients, never internals, descriptors or amounts.
type toolError string

func (e toolError) Error() string { return string(e) }

func invalid(detail string) error { return toolError("invalid_value: " + detail) }

// safeErr maps a service error to one the model may see.
func safeErr(ctx context.Context, tool string, err error) error {
	var te toolError
	if errors.As(err, &te) {
		return te
	}
	if ae, ok := apperr.As(err); ok {
		if ae.Detail == "" {
			return toolError(ae.Code)
		}
		return toolError(ae.Code + ": " + ae.Detail)
	}
	slog.ErrorContext(ctx, "mcp tool failed", "tool", tool, "err", err)
	return toolError("internal_error")
}

func readOnly() *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(bool)}
}

// writes marks a tool that changes data but never deletes it.
func writes(idempotent bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{DestructiveHint: new(bool), IdempotentHint: idempotent, OpenWorldHint: new(bool)}
}

// register adds a tool whose handler runs as the request's caller. Read tools
// pass write false; a write tool is audited whether it succeeds or not.
func register[In, Out any](s *Service, srv *mcp.Server, c caller, name, desc string, ann *mcp.ToolAnnotations, write bool, h func(ctx context.Context, in In) (Out, error)) {
	mcp.AddTool(srv, &mcp.Tool{Name: name, Description: desc, Annotations: ann},
		func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
			ctx = c.ctx(ctx)
			if write && !s.lim.allow(c.p.TokenID, true) {
				var zero Out
				return nil, zero, toolError("rate_limited: too many changes in a minute; wait and continue")
			}
			out, err := h(ctx, in)
			if write {
				s.auditCall(ctx, c, name, err == nil)
			}
			if err != nil {
				var zero Out
				return nil, zero, safeErr(ctx, name, err)
			}
			return nil, out, nil
		})
}

// auditCall records that a token called a write tool. The change itself is
// audited by the feature service in its own transaction, under the same
// request id; this row adds which token made the call.
func (s *Service) auditCall(ctx context.Context, c caller, tool string, ok bool) {
	err := pgx.BeginFunc(ctx, s.cfg.Pool, func(tx pgx.Tx) error {
		return audit.Record(ctx, tx, "mcp.tool_call",
			audit.Target{Type: "device_token", ID: c.p.TokenID.String()}, nil,
			map[string]any{"tool": tool, "ok": ok, "tokenId": c.p.TokenID})
	})
	if err != nil {
		slog.ErrorContext(ctx, "mcp audit failed", "tool", tool, "err", err)
	}
}
