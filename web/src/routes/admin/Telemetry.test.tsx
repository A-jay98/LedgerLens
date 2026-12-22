import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, expect, it, vi } from 'vitest'
import { AppRoutes } from '../../App'
import { DATA, ME } from './telemetry.fixture'

function mount(data: unknown) {
  const urls: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (req: Request) => {
      const url = new URL(req.url)
      urls.push(url.pathname + url.search)
      if (url.pathname === '/api/me') return Response.json(ME)
      if (url.pathname === '/api/admin/telemetry') return Response.json(data)
      return new Response(null, { status: 404 })
    }),
  )
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={['/admin/telemetry']}>
        <AppRoutes />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return urls
}

afterEach(() => vi.unstubAllGlobals())

it('shows totals, coverage and parsers, and refetches for another period', async () => {
  const urls = mount(DATA)
  expect(await screen.findByRole('region', { name: 'Requests' })).toHaveTextContent('412')
  expect(screen.getByRole('region', { name: 'Server errors' })).toHaveTextContent('3')
  expect(screen.getByRole('img', { name: /Requests per day, 412 in total/ })).toBeInTheDocument()
  expect(screen.getByRole('img', { name: '75% of transactions have a category' })).toBeVisible()
  expect(screen.getByText('By a rule')).toBeVisible()
  const parsers = screen.getByRole('table')
  expect(within(parsers).getByText('amex_ca')).toBeVisible()
  await userEvent.click(screen.getByRole('button', { name: '30 days' }))
  await screen.findByRole('button', { name: '30 days', pressed: true })
  expect(urls.some((u) => u.endsWith('days=30'))).toBe(true)
})

it('offers the chart as a table', async () => {
  mount(DATA)
  await userEvent.click(await screen.findByRole('button', { name: 'Show as a table' }))
  expect(screen.getByRole('columnheader', { name: 'p95 ms' })).toBeVisible()
})

it('says so when there is nothing yet', async () => {
  mount({
    days: DATA.days.map((d) => ({ ...d, requests: 0, serverErrors: 0, llmCalls: 0 })),
    parsers: [],
    coverage: { transactions: 0, byRule: 0, byStatement: 0, byLlm: 0, byUser: 0, uncategorised: 0 },
  })
  expect(await screen.findByText('No transactions yet.')).toBeVisible()
  expect(screen.getByText('No imports yet.')).toBeVisible()
})
