package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/mcpserver"
)

type mcpEnv struct {
	*orderEnv
}

func newMCPEnv(t *testing.T) *mcpEnv {
	t.Helper()
	return &mcpEnv{newOrderEnv(t)}
}

func (e *mcpEnv) flag(t *testing.T, on bool) {
	t.Helper()
	if err := e.a.st.Set(t.Context(), mcpserver.Flag.Key(), json.RawMessage(fmt.Sprint(on)), nil); err != nil {
		t.Fatal(err)
	}
}

// token mints a device token with the scopes through the API, as the UI does.
func (e *mcpEnv) token(t *testing.T, scopes ...string) (secret, id string) {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"name": "laptop", "scopes": scopes})
	var out struct {
		Token struct {
			ID string `json:"id"`
		}
		Secret string
	}
	e.do(t, "POST", "/api/me/device-tokens", string(b), 201, &out)
	return out.Secret, out.Token.ID
}

// rpc sends one JSON-RPC message to /api/mcp with the headers a client sends.
func (e *mcpEnv) rpc(t *testing.T, token, body string, hdr ...string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), "POST", "/api/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	e.a.h.ServeHTTP(rec, req)
	return rec
}

type rpcReply struct {
	Result struct {
		Tools []struct{ Name string } `json:"tools"`
		// tools/call
		IsError           bool                    `json:"isError"`
		Content           []struct{ Text string } `json:"content"`
		StructuredContent json.RawMessage         `json:"structuredContent"`
	} `json:"result"`
	Error *struct {
		Code    int
		Message string
	} `json:"error"`
}

func (e *mcpEnv) call(t *testing.T, token, tool string, args any) rpcReply {
	t.Helper()
	a, _ := json.Marshal(args)
	body := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, tool, a)
	rec := e.rpc(t, token, body)
	if rec.Code != 200 {
		t.Fatalf("%s: %d %s", tool, rec.Code, rec.Body)
	}
	var r rpcReply
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatalf("%s: %v: %s", tool, err, rec.Body)
	}
	return r
}

func (e *mcpEnv) tools(t *testing.T, token string) []string {
	t.Helper()
	rec := e.rpc(t, token, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if rec.Code != 200 {
		t.Fatalf("tools/list: %d %s", rec.Code, rec.Body)
	}
	var r rpcReply
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, x := range r.Result.Tools {
		names = append(names, x.Name)
	}
	return names
}

func has(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestMCPIsOffUntilTheFlagIsOn(t *testing.T) {
	e := newMCPEnv(t)
	secret, _ := e.token(t, "mcp:read")
	if rec := e.rpc(t, secret, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); rec.Code != 404 {
		t.Fatalf("flag off: %d %s", rec.Code, rec.Body)
	}
	var st struct{ Enabled bool }
	e.do(t, "GET", "/api/mcp/status", "", 200, &st)
	if st.Enabled {
		t.Fatal("status says on")
	}
	e.flag(t, true)
	e.do(t, "GET", "/api/mcp/status", "", 200, &st)
	if !st.Enabled {
		t.Fatal("status says off")
	}
	if rec := e.rpc(t, secret, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); rec.Code != 200 {
		t.Fatalf("flag on: %d %s", rec.Code, rec.Body)
	}
}

func TestMCPRefusesEveryoneButTokensWithAnMCPScope(t *testing.T) {
	e := newMCPEnv(t)
	e.flag(t, true)
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	// A signed-in browser: the cookie is not accepted, only a bearer token.
	req := httptest.NewRequestWithContext(t.Context(), "POST", "/api/mcp", strings.NewReader(list))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range e.a.jar {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	rec := httptest.NewRecorder()
	e.a.h.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatalf("cookie only: %d", rec.Code)
	}
	if rec := e.rpc(t, "", list); rec.Code != 401 {
		t.Fatalf("anonymous: %d", rec.Code)
	}
	if rec := e.rpc(t, "llt_nonsense", list); rec.Code != 401 {
		t.Fatalf("bad token: %d", rec.Code)
	}
	capture, _ := e.token(t, "capture")
	if rec := e.rpc(t, capture, list); rec.Code != 403 {
		t.Fatalf("capture token: %d", rec.Code)
	}
	read, id := e.token(t, "mcp:read")
	if rec := e.rpc(t, read, list, "Origin", "https://evil.example"); rec.Code != 403 {
		t.Fatalf("foreign origin: %d", rec.Code)
	}
	if rec := e.rpc(t, read, list, "Origin", "https://ledgerlens.test"); rec.Code != 200 {
		t.Fatalf("own origin: %d", rec.Code)
	}
	e.do(t, "DELETE", "/api/me/device-tokens/"+id, "", 204, nil)
	if rec := e.rpc(t, read, list); rec.Code != 401 {
		t.Fatalf("revoked: %d", rec.Code)
	}
}

func TestMCPTokenIsNeverAnAdminOrABrowser(t *testing.T) {
	e := newMCPEnv(t)
	e.flag(t, true)
	secret, _ := e.token(t, "mcp:read", "mcp:write")
	for _, path := range []string{"/api/admin/settings", "/api/me", "/api/transactions", "/api/accounts"} {
		req := httptest.NewRequestWithContext(t.Context(), "GET", path, nil)
		req.Header.Set("Authorization", "Bearer "+secret)
		rec := httptest.NewRecorder()
		e.a.h.ServeHTTP(rec, req)
		if rec.Code != 401 && rec.Code != 403 {
			t.Fatalf("GET %s with an MCP token: %d %s", path, rec.Code, rec.Body)
		}
	}
}

func TestMCPToolsFollowTheTokenScopes(t *testing.T) {
	e := newMCPEnv(t)
	e.flag(t, true)
	read, _ := e.token(t, "mcp:read")
	write, _ := e.token(t, "mcp:write")
	both, _ := e.token(t, "mcp:read", "mcp:write")
	if got := e.tools(t, read); len(got) != 7 || has(got, "set_category") {
		t.Fatalf("read: %v", got)
	}
	if got := e.tools(t, write); len(got) != 5 || has(got, "search_transactions") || !has(got, "add_orders") {
		t.Fatalf("write: %v", got)
	}
	if got := e.tools(t, both); len(got) != 12 {
		t.Fatalf("both: %v", got)
	}
	// A write tool the token does not have is not callable.
	rec := e.rpc(t, read, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"set_category","arguments":{}}}`)
	var r rpcReply
	_ = json.Unmarshal(rec.Body.Bytes(), &r)
	if r.Error == nil && !r.Result.IsError {
		t.Fatalf("read token called a write tool: %s", rec.Body)
	}
}

func TestMCPReadsOnlyTheTokensHousehold(t *testing.T) {
	e := newMCPEnv(t)
	e.flag(t, true)
	mine := e.txn(t, e.hh, e.card, "2026-03-03", -1234, "CORNER CAFE")
	theirs := e.txn(t, e.other.hh, e.other.account, "2026-03-03", -9999, "SECRET SHOP")
	e.categorise(t)
	secret, _ := e.token(t, "mcp:read")

	r := e.call(t, secret, "search_transactions", map[string]any{"month": "2026-03"})
	if r.Result.IsError {
		t.Fatalf("%+v", r.Result.Content)
	}
	var out struct {
		Transactions []struct {
			ID          string `json:"id"`
			AmountCents int64  `json:"amount_cents"`
		}
		TotalCount int `json:"total_count"`
	}
	if err := json.Unmarshal(r.Result.StructuredContent, &out); err != nil {
		t.Fatal(err)
	}
	if out.TotalCount != 1 || len(out.Transactions) != 1 || out.Transactions[0].ID != mine.String() || out.Transactions[0].AmountCents != -1234 {
		t.Fatalf("%+v", out)
	}
	if strings.Contains(string(r.Result.StructuredContent), theirs.String()) {
		t.Fatal("another household's transaction leaked")
	}
	// An id from another household is the same as an unknown one.
	if r := e.call(t, secret, "search_transactions", map[string]any{"account_id": e.other.account.String()}); r.Result.IsError {
		var o struct {
			TotalCount int `json:"total_count"`
		}
		_ = json.Unmarshal(r.Result.StructuredContent, &o)
		if o.TotalCount != 0 {
			t.Fatalf("%+v", r)
		}
	}
	for _, tool := range []string{"household_overview", "category_tree", "month_summary", "list_uncategorised", "list_recurring", "list_unmatched_order_charges"} {
		if r := e.call(t, secret, tool, map[string]any{}); r.Result.IsError {
			t.Fatalf("%s: %+v", tool, r.Result.Content)
		}
	}
}

func (e *mcpEnv) auditCount(t *testing.T, action string) int {
	t.Helper()
	var n int
	if err := e.a.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_event WHERE action = $1`, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestMCPWritesAreAuditedAndScopedToTheHousehold(t *testing.T) {
	e := newMCPEnv(t)
	e.flag(t, true)
	mine := e.txn(t, e.hh, e.card, "2026-03-03", -1234, "CORNER CAFE")
	theirs := e.txn(t, e.other.hh, e.other.account, "2026-03-03", -9999, "SECRET SHOP")
	secret, tokenID := e.token(t, "mcp:read", "mcp:write")
	groceries := e.cat("food.groceries")

	r := e.call(t, secret, "set_category", map[string]any{"transaction_id": mine.String(), "category_id": groceries.String()})
	if r.Result.IsError {
		t.Fatalf("%+v", r.Result.Content)
	}
	if x := e.txnOut(t, mine); x.CategoryId == nil || *x.CategoryId != groceries {
		t.Fatalf("%+v", x)
	}
	if e.auditCount(t, "mcp.tool_call") != 1 {
		t.Fatal("the call was not audited")
	}
	var actor, target string
	if err := e.a.pool.QueryRow(t.Context(), `SELECT actor_id::text, target_id FROM audit_event WHERE action = 'mcp.tool_call'`).Scan(&actor, &target); err != nil {
		t.Fatal(err)
	}
	if target != tokenID || actor == "" {
		t.Fatalf("audit row: actor %q target %q, want token %s", actor, target, tokenID)
	}

	// Another household's transaction and category are not reachable, and the failure is audited too.
	for _, args := range []map[string]any{
		{"transaction_id": theirs.String(), "category_id": groceries.String()},
		{"transaction_id": mine.String(), "category_id": e.other.category.String()},
		{"transaction_id": "nope", "category_id": groceries.String()},
	} {
		if r := e.call(t, secret, "set_category", args); !r.Result.IsError {
			t.Fatalf("%v: succeeded", args)
		}
	}
	var untouched *uuid.UUID
	if err := e.a.pool.QueryRow(t.Context(), `SELECT category_id FROM txn WHERE id = $1`, theirs).Scan(&untouched); err != nil || untouched != nil {
		t.Fatalf("another household's transaction changed: %v %v", untouched, err)
	}

	// A rule.
	r = e.call(t, secret, "create_rule", map[string]any{"match_type": "contains", "pattern": "cafe", "category_id": groceries.String()})
	if r.Result.IsError {
		t.Fatalf("%+v", r.Result.Content)
	}
	if e.auditCount(t, "rule.create") != 1 {
		t.Fatal("the rule's own audit event is missing")
	}
}

func TestMCPOrdersAreOnlyProposals(t *testing.T) {
	e := newMCPEnv(t)
	e.flag(t, true)
	big := e.txn(t, e.hh, e.card, "2026-03-03", -6780, "AMAZON.CA*1A2B3C4D")
	e.categorise(t)
	secret, _ := e.token(t, "mcp:read", "mcp:write")

	r := e.call(t, secret, "add_orders", map[string]any{"orders": []map[string]any{{
		"merchant": "Amazon.ca", "order_ref": "701-0000009-0000009", "ordered_on": "2026-03-01", "total_cents": 6780,
		"items": []map[string]any{{"name": "USB cable", "total_cents": 2260}, {"name": "Desk lamp", "total_cents": 4520}},
	}}})
	if r.Result.IsError {
		t.Fatalf("%+v", r.Result.Content)
	}
	var added struct {
		Orders []struct {
			OrderID string `json:"order_id"`
		}
	}
	if err := json.Unmarshal(r.Result.StructuredContent, &added); err != nil || len(added.Orders) != 1 {
		t.Fatalf("%v %s", err, r.Result.StructuredContent)
	}
	e.run(t)
	if x := e.txnOut(t, big); len(x.Splits) != 0 {
		t.Fatalf("an order from MCP split a charge on its own: %+v", x.Splits)
	}
	// An explicit proposal is also only a proposal.
	r = e.call(t, secret, "propose_order_match", map[string]any{"transaction_id": big.String(), "order_id": added.Orders[0].OrderID})
	if r.Result.IsError {
		t.Fatalf("%+v", r.Result.Content)
	}
	c := e.chargeOf(t, "open", big)
	if c == nil || len(c.Matches) != 1 || c.Matches[0].Status != "suggested" {
		t.Fatalf("%+v", c)
	}
	if x := e.txnOut(t, big); len(x.Splits) != 0 {
		t.Fatalf("a proposal split the charge: %+v", x.Splits)
	}
	r = e.call(t, secret, "list_unmatched_order_charges", map[string]any{})
	if r.Result.IsError || !strings.Contains(string(r.Result.StructuredContent), big.String()) {
		t.Fatalf("%+v", r)
	}
	// Bad input is refused before anything is written.
	r = e.call(t, secret, "add_orders", map[string]any{"orders": []map[string]any{{"merchant": "Amazon.ca", "order_ref": "x", "ordered_on": "yesterday", "total_cents": 1}}})
	if !r.Result.IsError {
		t.Fatal("a bad date was accepted")
	}
}

func TestMCPHardening(t *testing.T) {
	e := newMCPEnv(t)
	e.flag(t, true)
	secret, _ := e.token(t, "mcp:read", "mcp:write")
	cat := e.cat("food.groceries").String()
	// Rules made here don't reach back, and can't be catch-alls.
	for _, args := range []map[string]any{
		{"match_type": "regex", "pattern": ".*", "category_id": cat},
		{"match_type": "regex", "pattern": "a*", "category_id": cat},
		{"match_type": "contains", "pattern": "a", "category_id": cat},
	} {
		if r := e.call(t, secret, "create_rule", args); !r.Result.IsError {
			t.Fatalf("%v accepted", args)
		}
	}
	// An order a person typed in, or confirmed, is not overwritten by an email read.
	order := map[string]any{
		"merchant": "Amazon.ca", "order_ref": "701-1", "ordered_on": "2026-03-01", "total_cents": 1000,
		"items": []map[string]any{{"name": "Thing", "total_cents": 1000}},
	}
	if r := e.call(t, secret, "add_orders", map[string]any{"orders": []any{order}}); r.Result.IsError {
		t.Fatalf("%+v", r.Result.Content)
	}
	order["total_cents"] = 1100
	if r := e.call(t, secret, "add_orders", map[string]any{"orders": []any{order}}); r.Result.IsError {
		t.Fatalf("an email order should refresh an email order: %+v", r.Result.Content)
	}
	e.exec(t, `UPDATE online_order SET source = 'manual' WHERE order_ref = '701-1'`)
	order["total_cents"] = 1200
	if r := e.call(t, secret, "add_orders", map[string]any{"orders": []any{order}}); !r.Result.IsError {
		t.Fatal("a manual order was overwritten")
	}
	var total int64
	if err := e.a.pool.QueryRow(t.Context(), `SELECT total_cents FROM online_order WHERE order_ref = '701-1'`).Scan(&total); err != nil || total != 1100 {
		t.Fatalf("%d %v", total, err)
	}
}

// A member removed from the household loses their MCP token at once, and a
// token minted for one household never works in another.
func TestMCPTokenStopsWhenTheMemberIsRemoved(t *testing.T) {
	e := newMCPEnv(t)
	e.flag(t, true)
	adminJar := e.a.jar

	// The partner signs in elsewhere, is added by the admin, and mints an MCP token.
	e.a.jar = map[string]string{}
	e.a.idp.id = partnerID
	e.a.signIn(t, "/")
	var partnerUser string
	e.a.jar = adminJar
	var users struct{ Users []AdminUser }
	e.do(t, "GET", "/api/admin/users", "", 200, &users)
	for _, u := range users.Users {
		if u.DisplayName == "Partner" {
			partnerUser = u.Id.String()
		}
	}
	if partnerUser == "" {
		t.Fatalf("partner not found: %+v", users)
	}
	e.do(t, "POST", "/api/admin/users/"+partnerUser+"/household", `{"role":"member"}`, 200, nil)
	partnerJar := map[string]string{}
	e.a.jar = partnerJar
	e.a.idp.id = partnerID
	e.a.signIn(t, "/")
	secret, _ := e.token(t, "mcp:read", "mcp:write")
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	if rec := e.rpc(t, secret, list); rec.Code != 200 {
		t.Fatalf("member's token before removal: %d %s", rec.Code, rec.Body)
	}

	e.a.jar = adminJar
	e.do(t, "DELETE", "/api/admin/users/"+partnerUser+"/household", "", 200, nil)
	if rec := e.rpc(t, secret, list); rec.Code != 401 {
		t.Fatalf("removed member's token still works: %d %s", rec.Code, rec.Body)
	}
}
