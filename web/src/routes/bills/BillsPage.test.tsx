import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { mockApi, renderWithProviders } from '../../test/mockApi'
import { BillsPage } from './BillsPage'
import { BILLS_EMPTY, BILLS_FULL, BILLS_TODAY } from './fixtures'

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: new Date(`${BILLS_TODAY}T12:00:00`) })
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

const open = async () => {
  mockApi({ 'GET /api/insights/bills': BILLS_FULL })
  renderWithProviders(<BillsPage />, { path: '/bills' })
  await screen.findByRole('region', { name: 'Locked in each month' })
}

it('shows the locked-in ring, yearly subscriptions and the month split', async () => {
  await open()
  expect(screen.getByRole('img', { name: '40% of steady income is locked in' })).toBeInTheDocument()
  const locked = screen.getByRole('region', { name: 'Locked in each month' })
  expect(within(locked).getByText('$2,123')).toBeInTheDocument()
  const subs = screen.getByRole('region', { name: 'Subscriptions per year' })
  expect(within(subs).getByText('$837')).toBeInTheDocument() // 6972 x 12
  expect(
    screen.getByRole('img', {
      name: 'Fixed $2,053, subscriptions $70, flexible $1,900',
    }),
  ).toBeInTheDocument()
})

it('lists only live bills and subscriptions, with totals from the API', async () => {
  await open()
  const fixed = screen.getByRole('region', { name: /Fixed bills/ })
  expect(within(fixed).getByText('$2,053/mo')).toBeInTheDocument()
  const rows = within(fixed).getAllByRole('button')
  expect(rows).toHaveLength(3)
  expect(rows[0]).toHaveTextContent('Maple Rent Co')
  expect(rows[1]).toHaveTextContent('Northern Hydro')
  expect(rows[2]).toHaveTextContent('Summit Mobile')
  // facts are in the button's own text (not hidden behind a label), so screen readers get them
  expect(rows[2]).toHaveTextContent('+$5.00 since Oct 28')
  expect(rows[1]).toHaveTextContent('range $84 to $153')
  const subs = screen.getByRole('region', { name: /^Subscriptions\$70/ })
  expect(within(subs).getByText('Roadside Club')).toBeInTheDocument()
  expect(within(subs).getByText('$129/yr')).toBeInTheDocument()
  // ended and income series are not shown anywhere; cancelled ones only under the disclosure
  expect(screen.queryByText('Lapsed Mags')).toBeNull()
  expect(screen.queryByText('Example Payroll')).toBeNull()
  expect(screen.getByText('Cancelled or not recurring (2)')).toBeInTheDocument()
})

it('flags a reactivated subscription prominently, not just as a chip', async () => {
  await open()
  const alert = screen.getByRole('status')
  expect(alert).toHaveTextContent('Tunebox charged you again after you cancelled it')
  expect(alert).toHaveTextContent('$11.99 on Dec 3')
  expect(screen.getByText('Back after cancelling')).toBeInTheDocument()
})

it('marks a missed series cancelled in one tap from the heads-up chip', async () => {
  const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime })
  const calls = mockApi({
    'GET /api/insights/bills': BILLS_FULL,
    'PATCH /api/recurring/:id': (r: { body?: unknown }) => ({
      ...BILLS_FULL.series[0],
      ...(r.body as object),
    }),
  })
  renderWithProviders(<BillsPage />, { path: '/bills' })
  await user.click(await screen.findByRole('button', { name: 'Mark cancelled' }))
  await waitFor(() =>
    expect(calls.find((c) => c.method === 'PATCH')?.body).toEqual({ status: 'cancelled' }),
  )
})

it('shows heads-up chips: price, new, missed', async () => {
  await open()
  const heads = screen.getByRole('region', { name: 'Heads up' })
  expect(within(heads).getByText('Summit Mobile +$5.00')).toBeInTheDocument()
  expect(within(heads).getByText('StreamBox +$2.00')).toBeInTheDocument()
  expect(within(heads).getByText('New: CloudNotes $4.99/mo')).toBeInTheDocument()
  expect(within(heads).getByText('Fitwell Gym stopped?')).toBeInTheDocument()
  expect(screen.getByText('expected Dec 5')).toBeInTheDocument()
})

it('puts the next 30 days on a calendar with accessible cells and an agenda for phones', async () => {
  await open()
  const cal = screen.getByRole('table', { name: 'Next 30 days' })
  expect(
    within(cal).getByRole('cell', {
      name: 'Monday, Dec 28: Northern Hydro $118, Summit Mobile $85',
    }),
  ).toBeInTheDocument()
  expect(within(cal).getByRole('cell', { name: /Wednesday, Dec 16, today/ })).toBeInTheDocument()
  const agenda = screen.getByTestId('bills-agenda')
  expect(within(agenda).getByRole('region', { name: 'Friday, Dec 18' })).toBeInTheDocument()
  expect(within(agenda).getAllByRole('listitem')).toHaveLength(7)
  expect(screen.getByText('$2,217 due')).toBeInTheDocument()
})

it('marks cancelled, not recurring, and moves between bills and subscriptions', async () => {
  const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime })
  const calls = mockApi({
    'GET /api/insights/bills': BILLS_FULL,
    'PATCH /api/recurring/:id': (r: { body?: unknown }) => ({
      ...BILLS_FULL.series[0],
      ...(r.body as object),
    }),
  })
  renderWithProviders(<BillsPage />, { path: '/bills' })
  await user.click(await screen.findByRole('button', { name: /^Summit Mobile/ }))
  await user.click(screen.getByRole('button', { name: 'Move to subscriptions' }))
  await waitFor(() => expect(calls.filter((c) => c.method === 'PATCH')).toHaveLength(1))
  expect(calls.find((c) => c.method === 'PATCH')?.body).toEqual({ kind: 'subscription' })

  await user.click(await screen.findByRole('button', { name: /^StreamBox/ }))
  await user.click(
    within(screen.getByRole('dialog')).getByRole('button', { name: 'Mark cancelled' }),
  )
  await waitFor(() => expect(calls.filter((c) => c.method === 'PATCH')).toHaveLength(2))
  expect(calls.filter((c) => c.method === 'PATCH')[1]?.body).toEqual({ status: 'cancelled' })

  await user.click(await screen.findByRole('button', { name: /^Northern Hydro/ }))
  await user.click(screen.getByRole('button', { name: 'Not recurring' }))
  await waitFor(() => expect(calls.filter((c) => c.method === 'PATCH')).toHaveLength(3))
  expect(calls.filter((c) => c.method === 'PATCH')[2]?.body).toEqual({ status: 'dismissed' })
})

it('offers to re-cancel or dismiss a reactivated subscription, and restore a cancelled one', async () => {
  const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime })
  const calls = mockApi({
    'GET /api/insights/bills': BILLS_FULL,
    'PATCH /api/recurring/:id': (r: { body?: unknown }) => ({
      ...BILLS_FULL.series[0],
      ...(r.body as object),
    }),
  })
  renderWithProviders(<BillsPage />, { path: '/bills' })
  await user.click(await screen.findByRole('button', { name: 'Review' }))
  expect(screen.getByRole('button', { name: 'Cancel it again' })).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: /dismiss the alert/ }))
  await waitFor(() =>
    expect(calls.find((c) => c.method === 'PATCH')?.body).toEqual({ status: 'active' }),
  )

  await user.click(screen.getByText('Cancelled or not recurring (2)'))
  await user.click(screen.getByRole('button', { name: 'Restore Old Gazette' }))
  await waitFor(() => expect(calls.filter((c) => c.method === 'PATCH')).toHaveLength(2))
  expect(calls.filter((c) => c.method === 'PATCH')[1]?.path).toMatch(
    /00000000-0000-7000-8000-000000000809$/,
  )
})

it('without steady income the ring is left out instead of showing a made-up share', async () => {
  mockApi({ 'GET /api/insights/bills': { ...BILLS_FULL, steadyIncomeCents: undefined } })
  renderWithProviders(<BillsPage />, { path: '/bills' })
  await screen.findByRole('region', { name: 'Locked in each month' })
  expect(screen.queryByRole('img', { name: /steady income/ })).toBeNull()
})

it('says so when nothing is detected yet', async () => {
  mockApi({ 'GET /api/insights/bills': BILLS_EMPTY })
  renderWithProviders(<BillsPage />, { path: '/bills' })
  expect(await screen.findByText('No bills detected')).toBeInTheDocument()
})
