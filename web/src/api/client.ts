import createClient from 'openapi-fetch'
import type { paths } from './schema'

/** Where an unauthenticated visitor is sent. */
export const LOGIN_PATH = '/login'

export const isLoginPath = (path: string) =>
  path === LOGIN_PATH || path.startsWith(`${LOGIN_PATH}/`) || path.startsWith(`${LOGIN_PATH}?`)

export function redirectToLogin(here: Location = window.location) {
  if (isLoginPath(here.pathname)) return
  const next = encodeURIComponent(here.pathname + here.search)
  window.location.assign(`${LOGIN_PATH}?next=${next}`)
}

/**
 * An admin whose group check is stale re-confirms with the identity provider,
 * which is silent while their provider session lives. Returns to `here`.
 */
export function reconfirmSignIn(here: Location = window.location) {
  const next = encodeURIComponent(here.pathname + here.search)
  window.location.assign(`/api/auth/login?next=${next}`)
}

/**
 * fetch that sends the visitor to /login on a 401, or to re-confirm sign-in on
 * a `reauth_required` 401. Resolved per call so tests can stub it.
 */
export async function apiFetch(req: Request): Promise<Response> {
  const res = await globalThis.fetch(req)
  if (res.status === 401) {
    const problem = await res
      .clone()
      .json()
      .catch(() => null)
    if (problem?.code === 'reauth_required') reconfirmSignIn()
    else redirectToLogin()
  }
  return res
}

export const api = createClient<paths>({
  baseUrl: `${window.location.origin}/api`,
  fetch: apiFetch,
})
