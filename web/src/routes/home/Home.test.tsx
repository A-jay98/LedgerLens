import { screen, waitFor, within } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { mockApi, renderWithProviders } from '../../test/mockApi'
import { Home } from './HomePage'
import {
  HOME_FULL,
  HOME_ONE,
  HOME_PARTIAL,
  MONTHS_FULL,
  MONTHS_ONE,
  MONTHS_PARTIAL,
} from './home.fixtures'
import { historyPoints } from './series'

afterEach(() => {
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

it('first run: ticks off the account step and points at the statement', async () => {
  mockApi({ 'GET /api/months': { months: [] }, 'GET /api/accounts': { accounts: [] } })
  const { unmount } = renderWithProviders(<Home />)
  expect(await screen.findByText('Two steps to your first month')).toBeInTheDocument()
  expect(screen.getByRole('link', { name: 'Add account' })).toHaveAttribute('href', '/household')
  expect(screen.queryByRole('link', { name: 'Upload' })).toBeNull()
  unmount()

  mockApi({ 'GET /api/months': { months: [] } }) // default fixtures have accounts
  renderWithProviders(<Home />)
  expect(await screen.findByRole('link', { name: 'Upload' })).toHaveAttribute('href', '/statements')
  expect(screen.getByText(/Done:/)).toBeInTheDocument()
  expect(screen.queryByRole('link', { name: 'Add account' })).toBeNull()
})

it('one month only: shows figures, no comparison, streak, projection or made-up zeros', async () => {
  mockApi({ 'GET /api/months': MONTHS_ONE, 'GET /api/insights/home': HOME_ONE })
  renderWithProviders(<Home />)
  expect(
    await screen.findByText('Your usual month appears after two full months of statements.'),
  ).toBeInTheDocument()
  expect(screen.queryByText(/(above|below|under|over) usual/)).toBeNull()
  expect(screen.queryByText(/streak/)).toBeNull()
  expect(screen.queryByText(/on track/)).toBeNull()
  // Six of the seven history points are filled-in zeros, so no sparkline is drawn at all.
  expect(screen.queryByRole('img', { name: /last 7 months/ })).toBeNull()
  expect(screen.queryByText('Wins')).toBeNull()
  expect(screen.queryByText('Needs you')).toBeNull()
})

it('incomplete month: names the missing account and shows pace and projection', async () => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date(2026, 10, 18, 12))
  const calls = mockApi({
    'GET /api/months': MONTHS_PARTIAL,
    'GET /api/insights/home': HOME_PARTIAL,
  })
  renderWithProviders(<Home />)
  expect(await screen.findByText(/Waiting for statements from Second card/)).toBeInTheDocument()
  expect(screen.getByText(/Covered through Nov 18/)).toBeInTheDocument()
  expect(screen.getByText(/day 18 of 30/)).toBeInTheDocument()
  expect(
    screen.getByRole('img', { name: /usual by today \$2,400.*on track for \$4,410/ }),
  ).toBeInTheDocument()
  expect(screen.getByText('Money out so far')).toBeInTheDocument()
  // The month still filling in is not drawn as a drop.
  expect(screen.getByRole('img', { name: 'Money out, last 7 months' })).toBeInTheDocument()
  // No month in the URL: the server picks the default.
  expect(calls.find((c) => c.path === '/api/insights/home')?.query.get('month')).toBeNull()
  // Comparisons need a complete month; wins never show on an incomplete one.
  expect(screen.queryByText(/above usual|below usual/)).toBeNull()
  expect(screen.queryByText('Wins')).toBeNull()
  expect(screen.getByRole('link', { name: /Food/ })).toHaveAttribute(
    'href',
    '/flow?month=2026-11&focus=00000000-0000-7000-8000-000000000040',
  )
  expect(screen.getByText('Next 2 weeks')).toBeInTheDocument()
  expect(screen.getByRole('link', { name: '1 import is on hold' })).toBeInTheDocument()
})

it('full data: compares with usual, shows wins, streak and what needs you', async () => {
  const calls = mockApi({ 'GET /api/months': MONTHS_FULL, 'GET /api/insights/home': HOME_FULL })
  renderWithProviders(<Home />, {
    path: '/?month=2026-09&who=00000000-0000-7000-8000-000000000020',
  })
  expect(await screen.findByText('Wins')).toBeInTheDocument()
  const q = calls.find((c) => c.path === '/api/insights/home')?.query
  expect(q?.get('month')).toBe('2026-09')
  expect(q?.get('personId')).toBe('00000000-0000-7000-8000-000000000020')
  expect(screen.getByText('3-month streak')).toBeInTheDocument()
  expect(screen.getByText('$380 under usual')).toBeInTheDocument()
  expect(screen.getByText('$410 above usual')).toBeInTheDocument()
  expect(screen.queryByText(/on track|usual by today/)).toBeNull()
  expect(screen.getByRole('img', { name: 'Money in, last 7 months' })).toBeInTheDocument()
  expect(screen.getByText('Lowest in 6 months')).toBeInTheDocument()
  expect(screen.getByText('3 months under usual')).toBeInTheDocument()
  // A refund can make a category negative: it reads as a credit, the bar stays empty.
  const shopping = screen.getByRole('link', { name: /Shopping/ })
  expect(within(shopping).getByText('+$60')).toBeInTheDocument()
  expect(within(shopping).getByRole('meter')).toHaveAttribute('aria-valuenow', '0')
  expect(screen.getByRole('link', { name: '6 to review' })).toHaveAttribute('href', '/review')
  await waitFor(() =>
    expect(screen.getByRole('link', { name: '1 missed charge' })).toBeInTheDocument(),
  )
})

it('history: unknown and incomplete months are gaps, not zeros', () => {
  const pts = historyPoints([0, 0, 500, 0, 700, 90], '2026-11', [
    { month: '2026-08', complete: true },
    { month: '2026-09', complete: true },
    { month: '2026-10', complete: true },
    { month: '2026-11', complete: false },
  ])
  // Jun, Jul unknown; Aug-Oct real (the Sep zero stays); Nov is still filling in.
  expect(pts).toEqual([null, null, 500, 0, 700, null])
})

it('quick questions follow the month and person Home shows', async () => {
  const calls = mockApi({
    'GET /api/months': MONTHS_FULL,
    'GET /api/insights/home': HOME_FULL,
    'GET /api/transactions': { transactions: [], count: 0, sumCents: 0 },
  })
  renderWithProviders(<Home />, { path: '/?who=p-1' })
  await waitFor(() => {
    const q = calls.find((c) => c.path === '/api/transactions')?.query
    expect(q?.get('month')).toBe(HOME_FULL.month)
    expect(q?.get('personId')).toBe('p-1')
    expect(q?.get('review')).toBe('true')
  })
})
