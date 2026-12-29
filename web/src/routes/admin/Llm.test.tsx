import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, expect, it, vi } from 'vitest'
import { AppRoutes } from '../../App'

const ME = {
  id: '018f0000-0000-7000-8000-000000000001',
  displayName: 'Admin',
  email: 'a@x',
  isAdmin: true,
  theme: 'system',
  onboarding: 'none',
}
const USAGE = { calls: 0, failed: 0, merchants: 0, inputTokens: 0, outputTokens: 0 }
const STATUS = {
  enabled: true,
  providers: [
    { id: 'gemini', configured: true, model: 'gemini-test' },
    { id: 'groq', configured: false, model: 'groq-test' },
    { id: 'custom', configured: false, model: '' },
  ],
  today: { ...USAGE, calls: 3, failed: 1, merchants: 12, inputTokens: 900, outputTokens: 100 },
  month: { ...USAGE, calls: 40 },
  pendingMerchants: 7,
  recentErrors: [{ time: '2026-12-20T10:00:00Z', provider: 'gemini', error: 'http_429' }],
}

const CALLS = {
  capturing: true,
  calls: [
    {
      id: 2,
      time: '2026-12-20T10:01:00Z',
      provider: 'groq',
      model: 'groq-test',
      purpose: 'test',
      status: 400,
      durationMs: 210,
      inputTokens: 0,
      outputTokens: 0,
      error: 'http_400',
    },
  ],
}
const CALL = {
  ...CALLS.calls[0],
  url: 'https://example.test/chat/completions',
  request:
    '{"model":"groq-test","messages":[{"role":"user","content":"BLUE DOOR COFFEE ROASTERS"}]}',
  response: '{"error":{"message":"bad schema"}}',
  requestCut: false,
  responseCut: false,
}

function mount(routes: Record<string, unknown>) {
  const calls: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (req: Request) => {
      const url = new URL(req.url)
      calls.push(`${req.method} ${url.pathname}`)
      const hit = routes[`${req.method} ${url.pathname}`]
      if (hit === 202) return new Response(null, { status: 202 })
      if (hit === 409)
        return Response.json(
          { status: 409, code: 'conflict', detail: 'no language model provider is configured' },
          { status: 409, headers: { 'Content-Type': 'application/problem+json' } },
        )
      return hit === undefined ? new Response(null, { status: 404 }) : Response.json(hit)
    }),
  )
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={['/admin/llm']}>
        <AppRoutes />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return calls
}

afterEach(() => vi.unstubAllGlobals())

it('without a key says nothing is sent and offers no Test or Run', async () => {
  mount({
    'GET /api/me': ME,
    'GET /api/admin/llm': {
      ...STATUS,
      providers: STATUS.providers.map((p) => ({ ...p, configured: false })),
      pendingMerchants: 0,
    },
  })
  expect(await screen.findByText('no key yet')).toBeInTheDocument()
  expect(screen.getByText(/Nothing is sent anywhere until a key is added/)).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Test' })).toBeDisabled()
  expect(screen.getByRole('button', { name: 'Run now' })).toBeDisabled()
})

it('shows use, waiting merchants and recent errors, and can test and run', async () => {
  const calls = mount({
    'GET /api/me': ME,
    'GET /api/admin/llm': STATUS,
    'POST /api/admin/llm/test': {
      results: [
        { provider: 'gemini', ok: true, durationMs: 420 },
        { provider: 'groq', ok: false, error: 'http_401' },
      ],
    },
    'POST /api/admin/llm/run': 202,
  })
  expect(await screen.findByText('on')).toBeInTheDocument()
  expect(screen.getByText('7 merchants waiting')).toBeInTheDocument()
  expect(screen.getByText('http_429')).toBeInTheDocument()
  expect(screen.getByRole('region', { name: 'Today (UTC)' })).toHaveTextContent('3 requests')
  expect(screen.getByRole('region', { name: 'Today (UTC)' })).toHaveTextContent('1 failed')

  await userEvent.click(screen.getByRole('button', { name: 'Test' }))
  expect(await screen.findByText('worked in 420 ms')).toBeInTheDocument()
  expect(screen.getByText('http_401')).toBeInTheDocument()

  await userEvent.click(screen.getByRole('button', { name: 'Run now' }))
  expect(await screen.findByText('Queued.')).toBeInTheDocument()
  expect(calls).toContain('POST /api/admin/llm/run')
})

it('shows a server error from Run now', async () => {
  mount({ 'GET /api/me': ME, 'GET /api/admin/llm': STATUS, 'POST /api/admin/llm/run': 409 })
  await userEvent.click(await screen.findByRole('button', { name: 'Run now' }))
  expect(await screen.findByRole('alert')).toBeInTheDocument()
})

it('lists recent requests and shows the exact request and response of one', async () => {
  mount({
    'GET /api/me': ME,
    'GET /api/admin/llm': STATUS,
    'GET /api/admin/llm/calls': CALLS,
    'GET /api/admin/llm/calls/2': CALL,
  })
  expect(await screen.findByText('http_400', { selector: 'span' })).toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: 'View' }))
  expect(await screen.findByText(/bad schema/)).toBeInTheDocument()
  expect(screen.getByText(/BLUE DOOR COFFEE ROASTERS/)).toBeInTheDocument()
  expect(screen.getByText(/HTTP 400/)).toBeInTheDocument()
})

it('says plainly when suggestions are failing, and not when one worked since', async () => {
  mount({
    'GET /api/me': ME,
    'GET /api/admin/llm': { ...STATUS, lastErrorAt: '2026-12-20T10:00:00Z' },
  })
  expect(await screen.findByText('Suggestions are failing')).toBeInTheDocument()
})

it('shows no failure banner after a request worked later', async () => {
  mount({
    'GET /api/me': ME,
    'GET /api/admin/llm': {
      ...STATUS,
      lastErrorAt: '2026-12-20T10:00:00Z',
      lastOkAt: '2026-12-20T11:00:00Z',
    },
  })
  expect(await screen.findByText('on')).toBeInTheDocument()
  expect(screen.queryByText('Suggestions are failing')).not.toBeInTheDocument()
})
