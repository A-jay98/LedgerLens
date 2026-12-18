import createClient from 'openapi-fetch'
import type { paths } from './schema'

export const api = createClient<paths>({
  baseUrl: `${window.location.origin}/api`,
  // Resolve fetch per call so tests can stub it.
  fetch: (req) => globalThis.fetch(req),
})
