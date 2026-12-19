import { isLoginPath } from '../api/client'
import { Logo } from '../components/Logo'

/** Landing for 401s. The OIDC redirect endpoint is added by m0-3. */
export function Login() {
  const next = new URLSearchParams(window.location.search).get('next') ?? '/'
  // Same-origin paths only: not `//host`, `/\host`, control characters, or /login itself.
  const safe = /^\/(?![/\\])/.test(next) && !/\p{Cc}/u.test(next) && !isLoginPath(next) ? next : '/'
  return (
    <main className="grid min-h-screen place-items-center p-6">
      <div className="w-full max-w-sm rounded-lg border border-border bg-surface p-8 text-center">
        <Logo className="mx-auto size-12" />
        <h1 className="mt-4 font-serif text-[28px] font-semibold leading-[34px]">LedgerLens</h1>
        <p className="mt-1 text-sm text-ink-muted">Sign in with your household account.</p>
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
