import createClient from 'openapi-fetch'
import type { paths } from './schema'

/** Where an unauthenticated visitor is sent (m0-3 serves the real sign-in). */
export const LOGIN_PATH = '/login'

export const isLoginPath = (path: string) =>
  path === LOGIN_PATH || path.startsWith(`${LOGIN_PATH}/`) || path.startsWith(`${LOGIN_PATH}?`)

export function redirectToLogin(here: Location = window.location) {
  if (isLoginPath(here.pathname)) return
  const next = encodeURIComponent(here.pathname + here.search)
  window.location.assign(`${LOGIN_PATH}?next=${next}`)
}

/** fetch that sends the visitor to /login on any 401. Resolved per call so tests can stub it. */
export async function apiFetch(req: Request): Promise<Response> {
  const res = await globalThis.fetch(req)
  if (res.status === 401) redirectToLogin()
  return res
}

export const api = createClient<paths>({
  baseUrl: `${window.location.origin}/api`,
  fetch: apiFetch,
})
