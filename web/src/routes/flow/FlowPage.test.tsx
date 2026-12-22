import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { ids, TXN_PAGE } from '../../test/fixtures'
import { mockApi, renderWithProviders } from '../../test/mockApi'
import { FlowPage } from './FlowPage'
import { FLOW } from './fixtures'

afterEach(() => vi.unstubAllGlobals())

it('shows the month’s totals, a partial-month notice, and lists what could not be drawn', async () => {
  mockApi({ 'GET /api/insights/flow': FLOW })
  renderWithProviders(<FlowPage />, { path: '/flow' })
  expect(await screen.findByText(/In \$5,215/)).toBeInTheDocument()
  expect(screen.getByText(/Out \$3,324/)).toBeInTheDocument()
  expect(screen.getByText(/Kept \$1,891/)).toBeInTheDocument()
  expect(screen.getByText(/November 2026 is not complete yet/)).toBeInTheDocument()
  // Shopping nets below zero after a refund: not drawn, but not silently gone either.
  expect(screen.getByText(/Not drawn.*Shopping/)).toBeInTheDocument()
})

it('drills from a category to its transactions and back', async () => {
  const user = userEvent.setup()
  const calls = mockApi({
    'GET /api/insights/flow': FLOW,
    'GET /api/transactions': TXN_PAGE,
  })
  renderWithProviders(<FlowPage />, { path: '/flow' })
  await screen.findByText(/In \$5,215/)

  await user.click(screen.getByRole('button', { name: 'List' }))
  await user.click(await screen.findByRole('button', { name: /^Food: \$950/ }))

  // Its transactions load for that category and month, and the list now shows its parts.
  await waitFor(() =>
    expect(
      calls.some((c) => c.path === '/api/transactions' && c.query.get('categoryId') === ids.food),
    ).toBe(true),
  )
  const tx = calls.find((c) => c.path === '/api/transactions')
  expect(tx?.query.get('month')).toBe('2026-11')
  expect(await screen.findByRole('region', { name: 'Food transactions' })).toBeInTheDocument()
  expect(screen.getByRole('button', { name: /^Groceries: \$600/ })).toBeInTheDocument()
  const crumb = screen.getByRole('navigation', { name: 'Category' })
  expect(within(crumb).getByText('Food')).toBeInTheDocument()

  await user.click(within(crumb).getByRole('button', { name: /All of November 2026/ }))
  await waitFor(() =>
    expect(screen.queryByRole('region', { name: 'Food transactions' })).toBeNull(),
  )
  expect(screen.getByRole('button', { name: /^Home: \$2,000/ })).toBeInTheDocument()
})

it('opens uncategorised spending as a plain transaction list', async () => {
  const user = userEvent.setup()
  const calls = mockApi({ 'GET /api/insights/flow': FLOW, 'GET /api/transactions': TXN_PAGE })
  renderWithProviders(<FlowPage />, { path: '/flow' })
  await screen.findByText(/In \$5,215/)
  await user.click(screen.getByRole('button', { name: 'List' }))
  await user.click(await screen.findByRole('button', { name: /^Uncategorised: \$104/ }))
  await waitFor(() =>
    expect(
      calls.some((c) => c.path === '/api/transactions' && c.query.get('uncategorised') === 'true'),
    ).toBe(true),
  )
})

it('says so when the month has nothing in it', async () => {
  mockApi({
    'GET /api/insights/flow': {
      ...FLOW,
      income: [],
      categories: [],
      accounts: [],
      incomeCents: 0,
      spentCents: 0,
    },
  })
  renderWithProviders(<FlowPage />, { path: '/flow' })
  expect(await screen.findByText('Nothing to follow this month')).toBeInTheDocument()
})

it('opens straight into a category from a `focus` link (as Home links to it)', async () => {
  const calls = mockApi({ 'GET /api/insights/flow': FLOW, 'GET /api/transactions': TXN_PAGE })
  renderWithProviders(<FlowPage />, { path: `/flow?month=2026-11&focus=${ids.food}` })
  expect(await screen.findByRole('region', { name: 'Food transactions' })).toBeInTheDocument()
  expect(
    calls.some((c) => c.path === '/api/transactions' && c.query.get('categoryId') === ids.food),
  ).toBe(true)
})
