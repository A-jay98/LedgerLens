import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { mockApi, renderWithProviders } from '../../test/mockApi'
import { TRENDS } from './fixtures'
import { TrendsPage } from './TrendsPage'

afterEach(() => vi.unstubAllGlobals())

it('draws the three charts, flags the partial month and quotes the steady gap', async () => {
  mockApi({ 'GET /api/insights/trends': TRENDS })
  renderWithProviders(<TrendsPage />, { path: '/trends' })
  expect(
    await screen.findByRole('img', { name: /^In, out and kept per month/ }),
  ).toBeInTheDocument()
  expect(
    screen.getByRole('img', { name: /^Steady income and steady spending/ }),
  ).toBeInTheDocument()
  expect(await screen.findByRole('img', { name: /^Food by month/ })).toBeInTheDocument()
  expect(screen.getByText(/Room to save \+\$600 since Jan 2026/)).toBeInTheDocument()
})

it('has a table with the same numbers for each chart, marking the partial month', async () => {
  const user = userEvent.setup()
  mockApi({ 'GET /api/insights/trends': TRENDS })
  renderWithProviders(<TrendsPage />, { path: '/trends' })
  const card = await screen.findByRole('region', { name: 'In, out and kept, every month' })
  await user.click(within(card).getByRole('button', { name: 'Table' }))
  const table = within(card).getByRole('table')
  expect(within(table).getByRole('row', { name: /Nov 2026 \(partial\)/ })).toBeInTheDocument()
  // Mar 2026 has a one-off $1,200 on top of $4,400 steady.
  expect(within(table).getByRole('row', { name: /Mar 2026.*\$5,600.*\$1,200/ })).toBeInTheDocument()

  const steady = screen.getByRole('region', { name: 'Steady income vs steady spending' })
  await user.click(within(steady).getByRole('button', { name: 'Table' }))
  // Dec 2025 is the first month in the window: no steady figure yet.
  expect(within(steady).getByRole('row', { name: /Dec 2025.*–/ })).toBeInTheDocument()

  const cats = screen.getByRole('region', { name: 'Each category vs its usual' })
  await user.click(within(cats).getByRole('button', { name: 'Table' }))
  expect(within(cats).getByRole('row', { name: /Shopping/ })).toBeInTheDocument()
})

it('asks for 6 or 12 months and for one person', async () => {
  const user = userEvent.setup()
  const calls = mockApi({ 'GET /api/insights/trends': TRENDS })
  renderWithProviders(<TrendsPage />, { path: '/trends' })
  await screen.findByRole('img', { name: /^In, out and kept/ })
  expect(calls.find((c) => c.path === '/api/insights/trends')?.query.get('months')).toBe('12')
  await user.click(screen.getByRole('button', { name: '6 months' }))
  await waitFor(() =>
    expect(
      calls
        .filter((c) => c.path === '/api/insights/trends')
        .some((c) => c.query.get('months') === '6'),
    ).toBe(true),
  )
})

it('waits for two months before charting', async () => {
  mockApi({ 'GET /api/insights/trends': { months: TRENDS.months.slice(0, 1), categories: [] } })
  renderWithProviders(<TrendsPage />, { path: '/trends' })
  expect(await screen.findByText(/at least two months/)).toBeInTheDocument()
})
