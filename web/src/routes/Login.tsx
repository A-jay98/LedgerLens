import { isLoginPath } from '../api/client'
import { Logo } from '../components/Logo'

const ERRORS: Record<string, string> = {
  not_authorized: 'Your account is not in a LedgerLens group. Ask the admin to add you.',
  account_disabled: 'This account is disabled.',
  ceremony_expired: 'That sign-in attempt expired. Try again.',
  access_denied: 'Sign-in was cancelled.',
  auth_not_configured: 'Sign-in is not configured on this server yet.',
  identity_provider_error: 'The identity provider did not accept the sign-in. Try again.',
}

/** Landing for 401s. The server re-validates `next`; this only avoids sending it junk. */
export function Login() {
  const next = new URLSearchParams(window.location.search).get('next') ?? '/'
  // Same-origin paths only: not `//host`, `/\host`, control characters, or /login itself.
  const safe = /^\/(?![/\\])/.test(next) && !/\p{Cc}/u.test(next) && !isLoginPath(next) ? next : '/'
  const code = new URLSearchParams(window.location.search).get('error')
  const message = code ? (ERRORS[code] ?? 'Sign-in failed. Try again.') : null
  return (
    <main className="grid min-h-screen place-items-center p-6">
      <div className="w-full max-w-sm rounded-lg border border-border bg-surface p-8 text-center">
        <Logo className="mx-auto size-12" />
        <h1 className="mt-4 font-serif text-[28px] font-semibold leading-[34px]">LedgerLens</h1>
        <p className="mt-1 text-sm text-ink-muted">Sign in with your household account.</p>
        {message && (
          <p role="alert" className="mt-4 rounded-md border border-border bg-surface-2 p-3 text-sm">
            {message}
          </p>
        )}
        <a
          href={`/api/auth/login?next=${encodeURIComponent(safe)}`}
          className="mt-6 flex h-11 items-center justify-center rounded-md bg-brand font-medium text-on-brand no-underline hover:bg-brand-strong"
        >
          Sign in
        </a>
      </div>
    </main>
  )
}
