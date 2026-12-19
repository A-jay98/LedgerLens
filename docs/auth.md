# Authentication and identity

Sign-in is OpenID Connect against Pocket ID (authorization code flow with PKCE, `state` and `nonce`). The app stores no passwords or passkeys.

## Pocket ID setup

- OIDC client with callback `https://<host>/api/auth/callback` and post-logout redirect `https://<host>/login`.
- Groups `ledgerlens_users` (may sign in) and `ledgerlens_admins` (also admin). Names are the settings `auth.users_group` and `auth.admins_group`. Groups come from the `groups` claim (scope `groups`), falling back to userinfo.
- Server env: `LEDGERLENS_OIDC_ISSUER`, `LEDGERLENS_OIDC_CLIENT_ID`, `LEDGERLENS_OIDC_CLIENT_SECRET_FILE`. Without them the server runs and sign-in answers `auth_not_configured`. Discovery is lazy and retried, so an unreachable Pocket ID never blocks start-up.

## Model

`app_user` (+ `identity_link` on `oidc:<issuer>` and `sub`), `household` / `membership` (owner or member) / `person`, `session`, `auth_ceremony`, `device_token`. A person is who spending is attributed to; accounts (M1) will reference one or several persons, so a joint account is just two. One household exists for now.

First run: the first admin signs in, sees "Set up your household" and creates it (`POST /api/household`, 409 once one exists). Everyone else who signs in is pending (listed by `GET /api/admin/users`) until an admin adds them (`POST /api/admin/users/{id}/household`).

## Sessions

- Cookie `__Host-ledgerlens_session` (plain `ledgerlens_session` when `PUBLIC_URL` is http, development only): HttpOnly, Secure, SameSite=Lax. Only its SHA-256 is stored. Sliding expiry, `auth.session_days` (30), with an absolute cap `auth.session_max_days` (90) so group changes at the identity provider always take effect. Session cookies are only read and renewed under `/api/`.
- Every sign-in refreshes email, picture and the admin flag from the groups claim. A user who has left both groups is refused and all their sessions and device tokens are revoked.
- Admin routes need the admins group re-confirmed within `auth.admin_recheck_hours` (12): otherwise 401 `reauth_required`, and the web app sends the browser through `/api/auth/login?next=...`, which is silent while the Pocket ID session lives.
- Logout revokes the session and returns the provider's end-session URL (with `id_token_hint`; the ID token is stored sealed with secretbox).

## Login ceremony and `next`

`/api/auth/login?next=` stores `state`, `nonce`, the PKCE verifier and `next` server-side (hash of `state` is the key, 10 minute TTL, single use) and sets a short-lived login cookie holding `state`; the callback must present both, which defeats login CSRF. `next` is validated by `identity.SafeNext` when stored and again when used: a same-origin path starting with a single `/`, no backslash, whitespace or control characters, not `/login` or `/api/*`; anything else becomes `/`. The callback only ever answers with a redirect: to `next`, or to `/login?error=<code>`.

## Authorization

Every OpenAPI operation declares `x-roles`; server start-up fails if one is missing or unknown. Roles: `public`, `signed_in`, `user` (has a household), `admin`. Handlers take the household from the principal, never from the request.

## Device tokens

`POST /api/me/device-tokens` mints `llt_...` bearer tokens with scopes (`capture`); only the hash is stored and the secret is shown once. `identity.Service.AuthenticateDeviceToken` resolves one to a principal carrying its scopes; no HTTP route accepts them yet (the iOS Shortcut endpoint arrives in M2).
