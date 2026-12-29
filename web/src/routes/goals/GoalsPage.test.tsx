import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { ids } from '../../test/fixtures'
import { mockApi, renderWithProviders } from '../../test/mockApi'
import { GOALS_FIRST, GOALS_FULL, GOALS_SUGGESTED } from './fixtures'
import { GoalsPage } from './GoalsPage'

afterEach(() => vi.unstubAllGlobals())

it('shows the kept ring, cap rings, streaks, moves and badges', async () => {
  mockApi({ 'GET /api/goals': GOALS_FULL })
  renderWithProviders(<GoalsPage />, { path: '/goals' })
  expect(await screen.findByText('Keep 25% of what comes in')).toBeInTheDocument()
  expect(
    screen.getByRole('img', { name: /Kept 31% of income in November 2026, goal 25%/ }),
  ).toBeInTheDocument()
  expect(screen.getByText('4 of 6 hit')).toBeInTheDocument()
  // Shopping is over its cap: said in words, not only colour.
  await screen.findByRole('button', { name: /^Shopping: \$615 of \$500, over the cap/ })
  expect(screen.getByText('$115 over')).toBeInTheDocument()
  expect(screen.getByText('$560 left')).toBeInTheDocument()
  expect(screen.getByRole('img', { name: '4 of 6 months' })).toBeInTheDocument()
  expect(screen.getByText('$95 more')).toBeInTheDocument()
  expect(screen.getByText('$40 less')).toBeInTheDocument()
  expect(screen.getByText('5 of 11')).toBeInTheDocument()
  expect(screen.getByRole('progressbar', { name: 'Six under progress' })).toHaveAttribute(
    'aria-valuenow',
    '67',
  )
})

it('first run: friendly, every badge unearned, no made-up history or moves', async () => {
  mockApi({ 'GET /api/goals': GOALS_FIRST })
  renderWithProviders(<GoalsPage />, { path: '/goals' })
  expect(
    await screen.findByText('Your first complete month starts the scoreboard'),
  ).toBeInTheDocument()
  expect(screen.getByText('0 of 11')).toBeInTheDocument()
  expect(screen.getByText(/once both months are complete/)).toBeInTheDocument()
  expect(screen.queryByText(/complete months$/)).toBeNull()
  expect(screen.getByText('Set a cap to start this one.')).toBeInTheDocument()
})

it('accepts a suggestion in one tap and never offers a parent with its child', async () => {
  const user = userEvent.setup()
  const calls = mockApi({
    'GET /api/goals': GOALS_SUGGESTED,
    'PUT /api/goals': (r: { body?: unknown }) => ({ id: 'new', ...(r.body as object) }),
  })
  renderWithProviders(<GoalsPage />, { path: '/goals' })
  await user.click(await screen.findByRole('button', { name: 'Keep 25%' }))
  await waitFor(() =>
    expect(calls.find((c) => c.method === 'PUT')?.body).toEqual({
      kind: 'kept_pct',
      targetPct: 25,
    }),
  )
  const caps = screen.getByRole('region', { name: 'Category caps' })
  await within(caps).findByRole('button', { name: /Food \$1,120/ })
  // Food is offered; Groceries and Dining out sit under Food, so they are held back.
  expect(within(caps).getByRole('button', { name: /Food \$1,120/ })).toBeInTheDocument()
  expect(within(caps).queryByRole('button', { name: /Groceries/ })).toBeNull()
  expect(within(caps).queryByRole('button', { name: /Dining out/ })).toBeNull()
})

it('edits and removes a cap from its ring', async () => {
  const user = userEvent.setup()
  const calls = mockApi({
    'GET /api/goals': GOALS_FULL,
    'PUT /api/goals': { id: 'x', kind: 'category_cap' },
    'DELETE /api/goals/:id': null,
  })
  renderWithProviders(<GoalsPage />, { path: '/goals' })
  await user.click(await screen.findByRole('button', { name: /^Food: \$560 of \$1,120/ }))
  const field = await screen.findByLabelText('Monthly cap ($)')
  expect(field).toHaveValue('1,120.00')
  await user.clear(field)
  await user.type(field, '900')
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(calls.find((c) => c.method === 'PUT')?.body).toEqual({
      kind: 'category_cap',
      categoryId: ids.food,
      targetCents: 90_000,
    }),
  )
  await user.click(await screen.findByRole('button', { name: /^Food › Dining out: / }))
  await user.click(await screen.findByRole('button', { name: 'Remove goal' }))
  await waitFor(() => expect(calls.some((c) => c.method === 'DELETE')).toBe(true))
})

it('adds a new kept goal and refuses a bad number', async () => {
  const user = userEvent.setup()
  const calls = mockApi({
    'GET /api/goals': GOALS_FIRST,
    'PUT /api/goals': { id: 'x', kind: 'kept_pct' },
  })
  renderWithProviders(<GoalsPage />, { path: '/goals' })
  await user.click(await screen.findByRole('button', { name: 'New goal' }))
  const save = screen.getByRole('button', { name: 'Add goal' })
  await user.type(screen.getByLabelText(/Share of income/), '150')
  expect(save).toBeDisabled()
  await user.clear(screen.getByLabelText(/Share of income/))
  await user.type(screen.getByLabelText(/Share of income/), '20')
  await user.click(save)
  await waitFor(() =>
    expect(calls.find((c) => c.method === 'PUT')?.body).toEqual({
      kind: 'kept_pct',
      targetPct: 20,
    }),
  )
})

it('history without a goal is neutral, not a miss', async () => {
  mockApi({
    'GET /api/goals': {
      ...GOALS_SUGGESTED,
      keptHistory: GOALS_SUGGESTED.keptHistory.map(({ hit: _h, ...x }) => x),
    },
  })
  renderWithProviders(<GoalsPage />, { path: '/goals' })
  const ring = await screen.findByRole('img', { name: 'June 2026: kept 18%' })
  expect(ring).toBeInTheDocument()
  expect(screen.queryByText(/goal missed/)).toBeNull()
})

it('warns when a new goal would replace an existing one, and rejects 1e1', async () => {
  const user = userEvent.setup()
  mockApi({ 'GET /api/goals': GOALS_FULL })
  renderWithProviders(<GoalsPage />, { path: '/goals' })
  await user.click(await screen.findByRole('button', { name: 'New goal' }))
  await user.click(screen.getByRole('button', { name: 'Keep a share' }))
  expect(screen.getByRole('status')).toHaveTextContent('already set')
  await user.type(screen.getByLabelText(/Share of income/), '1e1')
  expect(screen.getByRole('button', { name: 'Add goal' })).toBeDisabled()
})
