# Uploading statements from a phone

An iPhone Shortcut posts a statement file to `POST /api/uploads` with a per-phone **device token**. This is the only route a device token can call.

## Authentication

- Token format `llt_…`, minted in **Statements → Upload from your phone**. The secret is shown once; only its hash is stored. Scope: `capture` (upload statements), nothing else.
- Request header `Authorization: Bearer llt_…`.
- **A request with an `Authorization` header is judged by that header alone.** The session cookie is never consulted, so a bad or revoked token can't fall back to a browser session. Anything but one valid `Bearer` header is `401 unauthenticated`.
- Routes opt in through `x-roles: [token_capture]` in `api/openapi.yaml`. Every other route answers a device token with `403`; a browser session never satisfies `token_capture`.
- Revoked tokens, disabled users and users who left the household the token was minted in are `401`.
- Failed attempts are counted per client IP in memory (10 per minute). Past that, every bearer request from that IP answers `429 rate_limited` with `Retry-After` until the window ends. The counter resets on restart. Behind nginx, set `LEDGERLENS_TRUSTED_PROXIES` so the client IP is the real one.
- Uploads made this way are stored with `via = shortcut`, and the `import.upload` audit event carries `device_token_id`. Tokens are never logged or audited.

## Shortcut steps (untested on a phone)

1. Shortcuts → **+**. Settings: **Show in Share Sheet**, accept **PDFs** and **Files** (this is *Receive Files from Share Sheet*).
2. **Get Contents of URL**: URL `https://<your host>/api/uploads`, Method **POST**.
3. Headers: `Authorization` = `Bearer <token>`, `Content-Type` = `application/octet-stream`.
4. Request Body: **File**, value **Shortcut Input**.
5. **Get Dictionary Value** `status` from *Contents of URL*, then **Show Notification**.

The server answers `202` with the import; `status` says how it went (`queued`, `committed`, `unbalanced`, …). Sending the same file twice returns the existing import.

Test it without a phone:

```
curl -X POST --data-binary @statement.pdf \
  -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/octet-stream" \
  "https://<your host>/api/uploads?filename=statement.pdf"
```
