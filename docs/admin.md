# Admin panel

`/admin` in the web app, for users in the identity provider's admins group (see `auth.md`). It exists so the app can be run without SSH: status, logs, jobs and configuration are all here. Ordinary users' own settings live in Profile and are separate.

| Page | What it does | API |
|---|---|---|
| Overview | Version and commit, uptime, health checks, data-disk space, CPU temperature (when the host exposes thermal zones), job counts, errors and warnings of the last 24 h, users and sessions, backup status (placeholder: backups are the operator's own business) | `GET /api/admin/overview` |
| Logs | Application log with level, text and request-id filters; live tail polls every 3 s | `GET /api/admin/logs` |
| Jobs | River jobs by state; run a job again or cancel it | `GET /api/admin/jobs`, `POST …/{id}/retry`, `POST …/{id}/cancel` |
| General | Settings that belong to no other tab (`flag.*` feature flags, categorisation, reminders, orders, receipts), grouped by prefix; edit, or restore the default. Secrets are write-only. Settings for a feature sit in its own tab: LLM, Logs, Access, Audit, Users | `GET /api/admin/settings`, `PUT`/`DELETE …/{key}` |
| Users | Add pending users to the household, sign a user out everywhere | `GET /api/admin/users`, `POST …/{id}/household`, `DELETE …/{id}/sessions` |
| Audit | Security events and changes | `GET /api/admin/audit` |
| Access | Request log | `GET /api/admin/access` |

## Rules for extending it

- A new setting is `settings.Define(...)` in Go; it shows up in General with the right editor (switch, select, number, text, JSON) and needs no panel code. To show it in another tab, add a line to `PLACEMENTS` in `web/src/routes/admin/Settings.tsx`; each setting appears in one tab only. Feature flags are keys under `flag.`.
- Every change made here is written to the audit trail in the same transaction. The value of a secret setting is never stored in the audit event or returned by the API.
- Admin routes carry `x-roles: [admin]`; the service methods call `identity.RequireAdmin` as a second line.
- Pages that need new data add an operation to `api/openapi.yaml` and a query to `internal/db/queries/admin.sql`; the panel never reads tables directly from the handler.

Not here yet: telemetry charts (M3), the backup page (waiting for the operator's backup solution), per-user device-token management.

## Locked out? Break-glass

Changing `auth.admins_group` is checked against the groups your own sign-in presented (stored on the session), so an admin can't switch it to a group they aren't in. A session that predates this check must sign in again first. `auth.users_group` can't lock an admin out, since admins may sign in whatever it says.

If settings are still wrong and nobody can reach the panel (for example the group was renamed at the identity provider), fix them from the host, no database editing needed:

```
docker compose exec ledgerlens ledgerlens settings list            # settings changed from their defaults
docker compose exec ledgerlens ledgerlens settings reset auth.admins_group
```

`reset` deletes the stored value so the default applies again, takes effect in the running server straight away, and is audited (`setting.reset`, via `cli`).
