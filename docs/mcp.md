# Claude Desktop and Claude Code (MCP)

LedgerLens can be used from Claude Desktop or Claude Code on a computer that can reach it, to review spending and to match online orders (including ones found in Gmail) to card charges. Claude on the web and on a phone cannot: they connect from Anthropic's servers, which cannot reach a server on a home network.

## How it works

- `POST /api/mcp` speaks MCP over streamable HTTP (stateless, JSON responses). It is not part of `api/openapi.yaml`.
- Claude Desktop and Claude Code start `ledgerlens mcp --url https://<host>/api/mcp --token-file <file>`, which relays stdio to that URL and adds the token. The URL must be https (http only for localhost). The token is read from a file or `$LEDGERLENS_TOKEN`, never from an argument.
- Off by default. An admin turns on **Admin → Settings → `flag.mcp`**; until then the endpoint answers 404 to everyone.

## Setup (all in the web app)

1. An admin turns on `flag.mcp`.
2. **Profile → Connect Claude → Connect a computer**: name the computer, choose read only or read and propose, copy the token (shown once).
3. The sheet then shows the steps for the computer: install the `ledgerlens` release binary, save the token to a file, and add the server to Claude Desktop (`Settings → Developer → Edit Config`) or with `claude mcp add`.

Tokens are listed on the same card and revoked there; revoking takes effect on the next request.

## What a token can do

A token acts as the user who made it, in that user's household, with the scopes it was given. It is never an administrator, and it does not work on any other API route or as a browser session.

| Scope | Tools |
|---|---|
| `mcp:read` | `household_overview`, `category_tree`, `month_summary`, `search_transactions`, `list_uncategorised`, `list_recurring`, `list_unmatched_order_charges` |
| `mcp:write` | `set_category`, `create_rule`, `add_orders`, `propose_order_match`, `link_refund` |

- Order matches made through MCP (`add_orders`, `propose_order_match`) are only proposals. Nothing is split until a person confirms the match on the Orders screen.
- Each write tool call is audited as `mcp.tool_call` with the token's id (target `device_token`), and the change itself is audited by the feature as for the web app, under the same request id.
- Everything that came from statements or emails (descriptors, merchants, item names, notes) is untrusted text; tool descriptions and the server's instructions say so.
- Money is integer cents in the household's sign (out is negative). Reads are capped at 100 rows per call.

## Guard rails

- `create_rule` makes rules for future imports only (no re-categorising of existing transactions) and refuses catch-all patterns.
- `add_orders` refreshes orders it read from email, but refuses to overwrite an order a person entered or one already confirmed against a charge.
- Per token: 120 requests and 20 write calls a minute.
- The bridge refuses a token file that other users can read.

## Limits

- Anything the model reads is sent to Anthropic by Claude Desktop / Claude Code as part of the conversation. Read-only tokens are the safer default for people who only want summaries.
- Tokens do not expire and reads are not audited (only `last used`); revoke a token to stop it at once.
