import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render } from '@testing-library/react'
import type { ReactElement } from 'react'
import { MemoryRouter } from 'react-router'
import { vi } from 'vitest'
import { ACCOUNTS, CATEGORIES, ME, MONTHS, PERSONS, STATEMENTS } from './fixtures'

export type MockRequest = {
  method: string
  path: string
  params: Record<string, string>
  query: URLSearchParams
  body?: unknown
}

/** A JSON body, a Response, or a function of the request returning either. */
export type MockHandler = unknown | ((req: MockRequest) => unknown)

/**
 * Reads every screen needs, so tests only list what they care about. Overridden by `routes`.
 */
export const defaultRoutes: Record<string, MockHandler> = {
  'GET /api/me': ME,
  'GET /api/persons': { persons: PERSONS },
  'GET /api/accounts': { accounts: ACCOUNTS },
  'GET /api/categories': { categories: CATEGORIES },
  'GET /api/months': MONTHS,
  'GET /api/statements': { accounts: STATEMENTS },
}

function match(pattern: string, path: string): Record<string, string> | null {
  const a = pattern.split('/')
  const b = path.split('/')
  if (a.length !== b.length) return null
  const params: Record<string, string> = {}
  for (const [i, seg] of a.entries()) {
    const actual = b[i] as string
    if (seg.startsWith(':')) params[seg.slice(1)] = decodeURIComponent(actual)
    else if (seg !== actual) return null
  }
  return params
}

/**
 * Stubs `fetch` for the API client. Keys are `"METHOD /api/path/:param"`; values are the
 * JSON to answer with, a `Response`, or a function of the request. Unmatched calls get a 404
 * problem document. Returns every call made (bodies parsed) so tests can assert on writes.
 * Call `vi.unstubAllGlobals()` in `afterEach`.
 */
export function mockApi(routes: Record<string, MockHandler> = {}) {
  const table = Object.entries({ ...defaultRoutes, ...routes })
  const calls: MockRequest[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (req: Request) => {
      const url = new URL(req.url)
      const body =
        req.method === 'GET' || req.method === 'DELETE'
          ? undefined
          : await req
              .clone()
              .json()
              .catch(() => undefined)
      let hit: { handler: MockHandler; params: Record<string, string> } | undefined
      for (const [key, handler] of table) {
        const [method, pattern] = key.split(' ') as [string, string]
        if (method !== req.method) continue
        const params = match(pattern, url.pathname)
        if (params) hit = { handler, params }
      }
      const call: MockRequest = {
        method: req.method,
        path: url.pathname,
        params: hit?.params ?? {},
        query: url.searchParams,
        body,
      }
      calls.push(call)
      if (!hit)
        return Response.json(
          { code: 'not_found', title: 'Not found', status: 404 },
          { status: 404, headers: { 'Content-Type': 'application/problem+json' } },
        )
      const out = typeof hit.handler === 'function' ? hit.handler(call) : hit.handler
      if (out instanceof Response) return out
      return out === null ? new Response(null, { status: 204 }) : Response.json(out)
    }),
  )
  return calls
}

/** Renders inside a fresh QueryClient and a MemoryRouter at `path`. */
export function renderWithProviders(ui: ReactElement, { path = '/' }: { path?: string } = {}) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return {
    qc,
    ...render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={[path]}>{ui}</MemoryRouter>
      </QueryClientProvider>,
    ),
  }
}
