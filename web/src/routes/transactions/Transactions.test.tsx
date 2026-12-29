import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import type { Txn } from '../../api/hooks/transactions'
import { ids, TRANSACTIONS } from '../../test/fixtures'
import { mockApi, renderWithProviders } from '../../test/mockApi'
import { Review } from '../Review'
import { Transactions } from '../Transactions'

afterEach(() => vi.unstubAllGlobals())

const at = (i: number) => TRANSACTIONS[i] as Txn
const [grocer, fuel, payroll, mystery] = [at(0), at(2), at(3), at(4)] as [Txn, Txn, Txn, Txn]
const page = (rows: typeof TRANSACTIONS) => ({
  transactions: rows,
  count: rows.length,
  sumCents: rows.reduce((s, t) => s + t.amountCents, 0),
})
const patched = (r: { body?: unknown; params: Record<string, string> }) => ({
  ...(TRANSACTIONS.find((t) => t.id === r.params.id) ?? TRANSACTIONS[0]),
  ...(r.body as object),
})

it('reads its filters from the URL and sends them to the server', async () => {
  const calls = mockApi({ 'GET /api/transactions': page(TRANSACTIONS) })
  renderWithProviders(<Transactions />, {
    path: `/transactions?month=2026-10&category=${ids.food}&who=${ids.personB}&q=cafe&uncategorised=1`,
  })
  expect(await screen.findByText('Corner Grocer')).toBeInTheDocument()
  const q = calls.find((c) => c.path === '/api/transactions')?.query
  expect(q?.get('month')).toBe('2026-10')
  expect(q?.get('categoryId')).toBe(ids.food)
  expect(q?.get('personId')).toBe(ids.personB)
  expect(q?.get('q')).toBe('cafe')
  expect(q?.get('uncategorised')).toBe('true')
  fireEvent.click(screen.getByRole('button', { name: /^Filter/ }))
  expect(screen.getByRole('link', { name: /Export CSV/ })).toHaveAttribute(
    'href',
    expect.stringContaining('/api/transactions/export?month=2026-10'),
  )
})

it('uses the default month, groups by day and loads more', async () => {
  const calls = mockApi({
    'GET /api/transactions': (r: { query: URLSearchParams }) =>
      r.query.get('cursor')
        ? page([mystery])
        : { ...page(TRANSACTIONS.slice(0, 4)), count: 5, nextCursor: 'c1' },
  })
  renderWithProviders(<Transactions />)
  expect(await screen.findByText('Acme Payroll')).toBeInTheDocument()
  expect(calls.find((c) => c.path === '/api/transactions')?.query.get('month')).toBe('2026-11')
  expect(screen.getAllByRole('heading', { level: 2 }).length).toBeGreaterThan(2)
  expect(screen.getByRole('status')).toHaveTextContent('5 transactions')
  fireEvent.click(screen.getByRole('button', { name: 'Load more' }))
  expect(await screen.findByText('Mystery Shop 4417')).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Load more' })).not.toBeInTheDocument()
})

it('says so when nothing matches', async () => {
  mockApi({ 'GET /api/transactions': page([]) })
  renderWithProviders(<Transactions />, { path: '/transactions?q=zzz' })
  expect(await screen.findByText('Nothing matches')).toBeInTheDocument()
})

it('edits a category, remembers the merchant and sends only what changed', async () => {
  const calls = mockApi({
    'GET /api/transactions': page([fuel]),
    'PATCH /api/transactions/:id': patched,
  })
  renderWithProviders(<Transactions />)
  fireEvent.click(await screen.findByRole('button', { name: /Northside Fuel/ }))
  const sheet = await screen.findByRole('dialog')
  // A new merchant defaults to "always use this".
  const rule = within(sheet).getByRole('checkbox', { name: /Always use this for/ })
  expect(rule).toBeChecked()
  fireEvent.click(within(sheet).getByRole('button', { name: 'Shopping' }))
  fireEvent.change(within(sheet).getByLabelText('Note'), { target: { value: ' for the trip ' } })
  fireEvent.click(within(sheet).getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(calls.some((c) => c.method === 'PATCH')).toBe(true))
  expect(calls.find((c) => c.method === 'PATCH')?.body).toEqual({
    categoryId: ids.shopping,
    note: 'for the trip',
    rule: { category: true, person: false, kind: false },
  })
  await waitFor(() => expect(screen.queryByRole('dialog', { hidden: false })).toBeNull())
})

it('does not make a rule when the box is unticked', async () => {
  const calls = mockApi({
    'GET /api/transactions': page([grocer as never]),
    'PATCH /api/transactions/:id': patched,
  })
  renderWithProviders(<Transactions />)
  fireEvent.click(await screen.findByRole('button', { name: /Corner Grocer/ }))
  const sheet = await screen.findByRole('dialog')
  const rule = within(sheet).getByRole('checkbox', { name: /Always use this for/ })
  expect(rule).not.toBeChecked()
  fireEvent.click(within(sheet).getByRole('button', { name: 'Shopping' }))
  fireEvent.click(within(sheet).getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(calls.some((c) => c.method === 'PATCH')).toBe(true))
  expect(calls.find((c) => c.method === 'PATCH')?.body).toEqual({ categoryId: ids.shopping })
})

it('names the place first, then saves the rest', async () => {
  const calls = mockApi({
    'GET /api/transactions': page([grocer]),
    'GET /api/transactions/:id': grocer,
    'PATCH /api/places/:id': {
      id: grocer.merchantId,
      name: 'Corner Store',
      named: true,
      sample: '',
      txnCount: 1,
      spentCents: 0,
      aliasCount: 0,
    },
    'PATCH /api/transactions/:id': patched,
  })
  renderWithProviders(<Transactions />)
  fireEvent.click(await screen.findByRole('button', { name: /Corner Grocer/ }))
  const sheet = await screen.findByRole('dialog')
  fireEvent.change(within(sheet).getByLabelText('Place name'), {
    target: { value: ' Corner Store ' },
  })
  fireEvent.click(within(sheet).getByRole('button', { name: 'Shopping' }))
  fireEvent.click(within(sheet).getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(calls.some((c) => c.method === 'PATCH' && c.path.startsWith('/api/transactions'))).toBe(
      true,
    ),
  )
  const patches = calls.filter((c) => c.method === 'PATCH')
  expect(patches[0]?.path).toBe(`/api/places/${grocer.merchantId}`)
  expect(patches[0]?.body).toEqual({ name: 'Corner Store' })
  expect(patches[1]?.body).toEqual({ categoryId: ids.shopping })
})

it('asks "What is this?" for money in and offers a transfer', async () => {
  const calls = mockApi({
    'GET /api/transactions': page([payroll]),
    'PATCH /api/transactions/:id': patched,
  })
  renderWithProviders(<Transactions />)
  fireEvent.click(await screen.findByRole('button', { name: /Acme Payroll/ }))
  const sheet = await screen.findByRole('dialog')
  expect(within(sheet).getByText('What is this?')).toBeInTheDocument()
  fireEvent.click(within(sheet).getByRole('button', { name: 'Transfer between our accounts' }))
  // A transfer carries no category.
  expect(within(sheet).queryByRole('group', { name: 'Category' })).toBeNull()
  fireEvent.click(within(sheet).getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(calls.some((c) => c.method === 'PATCH')).toBe(true))
  expect(calls.find((c) => c.method === 'PATCH')?.body).toEqual({ kind: 'transfer' })
})

it('shows what is left to place while splitting and saves only when it adds up', async () => {
  const calls = mockApi({
    'GET /api/transactions': page([grocer]),
    'PUT /api/transactions/:id/splits': patched,
  })
  renderWithProviders(<Transactions />)
  fireEvent.click(await screen.findByRole('button', { name: /Corner Grocer/ }))
  fireEvent.click(await screen.findByRole('button', { name: 'Split…' }))
  const save = screen.getByRole('button', { name: 'Save split' })
  fireEvent.change(screen.getByLabelText('Part 1 amount'), { target: { value: '60' } })
  expect(screen.getByText('$24.12 left to place')).toBeInTheDocument()
  expect(save).toBeDisabled()
  fireEvent.change(screen.getByLabelText('Part 2 amount'), { target: { value: '30' } })
  expect(screen.getByText('$5.88 too much')).toBeInTheDocument()
  fireEvent.change(screen.getByLabelText('Part 2 amount'), { target: { value: '24.12' } })
  fireEvent.change(screen.getByLabelText('Part 2 category'), { target: { value: ids.shopping } })
  expect(screen.getByText('The parts add up.')).toBeInTheDocument()
  fireEvent.click(save)
  await waitFor(() => expect(calls.some((c) => c.method === 'PUT')).toBe(true))
  expect(calls.find((c) => c.method === 'PUT')?.body).toEqual({
    splits: [
      { amountCents: -6000, categoryId: ids.groceries },
      { amountCents: -2412, categoryId: ids.shopping },
    ],
  })
})

const reviewRows = () => [
  { ...fuel, categoryId: ids.gas, categorySource: 'llm' as const },
  { ...mystery },
  {
    ...(TRANSACTIONS[1] as object),
    id: '00000000-0000-7000-8000-0000000009ff',
    review: 'person' as const,
  },
]

it('accepts every ready suggestion in one go', async () => {
  let rows = reviewRows() as typeof TRANSACTIONS
  const calls = mockApi({
    'GET /api/transactions': () => page(rows),
    'POST /api/review/accept': (r: { body?: unknown }) => {
      rows = rows.slice(1)
      return { accepted: (r.body as { ids: string[] }).ids.length }
    },
  })
  renderWithProviders(<Review />)
  const accept = await screen.findByRole('button', { name: 'Accept 1 suggestion' })
  expect(screen.getByText('3 transactions need a look.')).toBeInTheDocument()
  expect(calls.find((c) => c.path === '/api/transactions')?.query.get('review')).toBe('true')
  fireEvent.click(accept)
  await waitFor(() =>
    expect(calls.find((c) => c.path === '/api/review/accept')?.body).toEqual({ ids: [fuel.id] }),
  )
  await waitFor(() =>
    expect(screen.queryByRole('button', { name: /Accept \d+ suggestion/ })).toBeNull(),
  )
})

it('filters by reason and moves on to the next row after saving', async () => {
  const rows = [{ ...mystery }, { ...fuel }] as typeof TRANSACTIONS
  const calls = mockApi({
    'GET /api/transactions': () => page(rows),
    'PATCH /api/transactions/:id': patched,
  })
  renderWithProviders(<Review />)
  fireEvent.click(await screen.findByRole('button', { name: 'Unsure 1' }))
  expect(screen.queryByText('Northside Fuel')).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: 'All 2' }))
  fireEvent.click(screen.getByRole('button', { name: /Mystery Shop/ }))
  let sheet = await screen.findByRole('dialog')
  fireEvent.click(within(sheet).getByRole('button', { name: 'Shopping' }))
  fireEvent.click(within(sheet).getByRole('button', { name: 'Save and next' }))
  await waitFor(() => expect(calls.some((c) => c.method === 'PATCH')).toBe(true))
  // The sheet now shows the next transaction.
  await waitFor(() =>
    expect(within(screen.getByRole('dialog')).getByText(/Northside Fuel ·/)).toBeInTheDocument(),
  )
  sheet = screen.getByRole('dialog')
  expect(within(sheet).getByText(/Suggested by the LLM/)).toBeInTheDocument()
})

it('confirming a row that already has a category still answers Review', async () => {
  const calls = mockApi({
    'GET /api/transactions': page([{ ...fuel, categoryId: ids.gas, categorySource: 'llm' }]),
    'PATCH /api/transactions/:id': patched,
  })
  renderWithProviders(<Review />)
  fireEvent.click(await screen.findByRole('button', { name: /Northside Fuel/ }))
  fireEvent.click(
    within(await screen.findByRole('dialog')).getByRole('button', { name: 'Save and next' }),
  )
  await waitFor(() => expect(calls.some((c) => c.method === 'PATCH')).toBe(true))
  expect(calls.find((c) => c.method === 'PATCH')?.body).toMatchObject({ categoryId: ids.gas })
})

it('shows the empty state when nothing waits', async () => {
  mockApi({ 'GET /api/transactions': page([]) })
  renderWithProviders(<Review />)
  expect(await screen.findByText('Nothing to review')).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: /Accept/ })).toBeNull()
})

it('a person-only change does not remember the unconfirmed category', async () => {
  const calls = mockApi({
    'GET /api/transactions': page([{ ...fuel, categoryId: ids.gas, categorySource: 'llm' }]),
    'PATCH /api/transactions/:id': patched,
  })
  renderWithProviders(<Review />)
  fireEvent.click(await screen.findByRole('button', { name: /Northside Fuel/ }))
  const sheet = await screen.findByRole('dialog')
  fireEvent.click(within(sheet).getByRole('button', { name: /Sam Rivera/ }))
  fireEvent.click(within(sheet).getByRole('button', { name: 'Save and next' }))
  await waitFor(() => expect(calls.some((c) => c.method === 'PATCH')).toBe(true))
  expect(calls.find((c) => c.method === 'PATCH')?.body).toEqual({
    personId: ids.personA,
    rule: { category: false, person: true, kind: false },
  })
})

it('cannot confirm a Review row that has no category yet, and a note alone does not answer it', async () => {
  const calls = mockApi({
    'GET /api/transactions': page([mystery]),
    'PATCH /api/transactions/:id': patched,
  })
  renderWithProviders(<Review />)
  fireEvent.click(await screen.findByRole('button', { name: /Mystery Shop/ }))
  const sheet = await screen.findByRole('dialog')
  const save = within(sheet).getByRole('button', { name: 'Save and next' })
  expect(save).toBeDisabled()
  fireEvent.change(within(sheet).getByLabelText('Note'), { target: { value: 'ask Jo' } })
  fireEvent.click(save)
  await waitFor(() => expect(calls.some((c) => c.method === 'PATCH')).toBe(true))
  expect(calls.find((c) => c.method === 'PATCH')?.body).toEqual({ note: 'ask Jo' })
})

it('shows each link on the sheet with a way to confirm a suggestion', async () => {
  const withLink = {
    ...at(0),
    links: [
      {
        id: ids.food,
        kind: 'refund' as const,
        status: 'suggested' as const,
        txnId: ids.card,
        amountCents: 8412,
        postedOn: '2026-11-29',
        accountId: ids.card,
        description: 'CORNER GROCER REFUND',
      },
    ],
  }
  mockApi({ 'GET /api/transactions': page([withLink]) })
  renderWithProviders(<Transactions />)
  fireEvent.click(await screen.findByRole('button', { name: /Corner Grocer/ }))
  const sheet = await screen.findByRole('dialog')
  expect(within(sheet).getByText('Refunded by')).toBeInTheDocument()
  expect(within(sheet).getByRole('button', { name: /Confirm|Yes/ })).toBeInTheDocument()
})

it('marks a charge as shared by both people and remembers it for the merchant', async () => {
  const calls = mockApi({
    'GET /api/transactions': page([grocer]),
    'PATCH /api/transactions/:id': patched,
  })
  renderWithProviders(<Transactions />)
  fireEvent.click(await screen.findByRole('button', { name: /Corner Grocer/ }))
  const sheet = await screen.findByRole('dialog')
  fireEvent.click(within(sheet).getByRole('button', { name: /Both/ }))
  expect(within(sheet).getByText(/split equally/)).toBeInTheDocument()
  fireEvent.click(within(sheet).getByRole('checkbox', { name: /Always use this for/ }))
  fireEvent.click(within(sheet).getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(calls.some((c) => c.method === 'PATCH')).toBe(true))
  expect(calls.find((c) => c.method === 'PATCH')?.body).toEqual({
    shared: true,
    rule: { category: false, person: true, kind: false },
  })
})

it("shows a person's share of shared spending when filtered to them", async () => {
  const shared = { ...grocer, shared: true, personId: undefined, personShareCents: -4_206 }
  mockApi({ 'GET /api/transactions': page([shared]) })
  renderWithProviders(<Transactions />, { path: `/transactions?who=${ids.personB}` })
  expect(await screen.findByText(/their share of/)).toBeInTheDocument()
  expect(screen.getByText('Shared')).toBeInTheDocument()
})
