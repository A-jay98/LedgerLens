import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import type { Rule } from '../../api/hooks/rules'
import { ids, PERSONS } from '../../test/fixtures'
import { type MockRequest, mockApi, renderWithProviders } from '../../test/mockApi'
import { Household } from '../Household'

afterEach(() => vi.unstubAllGlobals())

const problem = (status: number, code: string, detail: string) =>
  Response.json(
    { status, code, title: detail, detail },
    { status, headers: { 'Content-Type': 'application/problem+json' } },
  )

const open = (tab: string) => renderWithProviders(<Household />, { path: `/household?tab=${tab}` })
const dialog = () => screen.getByRole('dialog')

const RULES: Rule[] = [
  {
    id: '00000000-0000-7000-8000-000000000501',
    source: 'user',
    matchType: 'merchant',
    pattern: 'corner grocer',
    categoryId: ids.groceries,
    hits: 7,
    shared: false,
    createdAt: '2026-11-01T00:00:00Z',
  },
  {
    id: '00000000-0000-7000-8000-000000000502',
    source: 'seed',
    matchType: 'contains',
    pattern: 'PAYMENT THANK YOU',
    direction: 'in',
    kind: 'card_payment',
    shared: false,
    hits: 12,
    createdAt: '2026-11-01T00:00:00Z',
  },
]

it('Accounts: first run asks for the first account', async () => {
  mockApi({ 'GET /api/accounts': { accounts: [] } })
  open('accounts')
  expect(
    await screen.findByText('Add your first account, then upload a statement'),
  ).toBeInTheDocument()
})

it('Accounts: lists holders and balances, owed shown as a positive amount', async () => {
  mockApi()
  open('accounts')
  expect(await screen.findByText('Example Rewards Card')).toBeInTheDocument()
  expect(screen.getByText('$842.12')).toBeInTheDocument()
  expect(screen.getByText(/Authorized user · card •5432/)).toBeInTheDocument()
})

it('Accounts: adds an account with a primary holder', async () => {
  const calls = mockApi({
    'GET /api/accounts': { accounts: [] },
    'POST /api/accounts': (r: MockRequest) => ({
      id: ids.chequing,
      archived: false,
      last4: '',
      institution: '',
      ...(r.body as object),
    }),
  })
  open('accounts')
  await userEvent.click(await screen.findByRole('button', { name: 'Add account' }))
  await userEvent.type(within(dialog()).getByLabelText('Name'), 'Joint chequing')
  await userEvent.type(within(dialog()).getByLabelText('Last 4 digits'), '4242')
  await waitFor(() => expect(within(dialog()).getByLabelText('Person')).toHaveValue(ids.personA))
  await userEvent.click(within(dialog()).getByRole('button', { name: 'Add account' }))
  await waitFor(() => expect(calls.some((c) => c.method === 'POST')).toBe(true))
  expect(calls.find((c) => c.method === 'POST')?.body).toEqual({
    name: 'Joint chequing',
    institution: '',
    kind: 'chequing',
    last4: '4242',
    defaultShared: false,
    holders: [{ personId: ids.personA, role: 'primary' }],
  })
})

it('Accounts: needs exactly one primary and shows a server error', async () => {
  mockApi({
    'PUT /api/accounts/:id': problem(409, 'conflict', 'That account name is taken'),
  })
  open('accounts')
  await userEvent.click(await screen.findByRole('button', { name: 'Edit Example Rewards Card' }))
  const roles = within(dialog()).getAllByLabelText('Role')
  await userEvent.selectOptions(roles[1] as HTMLElement, 'primary')
  expect(within(dialog()).getByText('Choose exactly one primary holder.')).toBeInTheDocument()
  expect(within(dialog()).getByRole('button', { name: 'Save' })).toBeDisabled()
  await userEvent.selectOptions(roles[1] as HTMLElement, 'authorized')
  await userEvent.click(within(dialog()).getByRole('button', { name: 'Save' }))
  expect(await within(dialog()).findByRole('alert')).toHaveTextContent('That account name is taken')
})

it('People: adds a person; a server error stays in the sheet', async () => {
  const calls = mockApi({
    'POST /api/persons': (r: MockRequest) => ({
      id: ids.personB,
      hasLogin: false,
      displayName: (r.body as { displayName: string }).displayName,
    }),
  })
  open('people')
  await userEvent.click(await screen.findByRole('button', { name: 'Add person' }))
  await userEvent.type(within(dialog()).getByLabelText('Name'), 'Alex')
  await userEvent.click(within(dialog()).getByRole('button', { name: 'Save' }))
  await waitFor(() =>
    expect(calls.find((c) => c.method === 'POST')?.body).toEqual({ displayName: 'Alex' }),
  )

  vi.unstubAllGlobals()
  mockApi({ 'POST /api/persons': problem(409, 'duplicate', 'Someone with that name exists') })
  await userEvent.click(await screen.findByRole('button', { name: 'Add person' }))
  await userEvent.type(within(dialog()).getByLabelText('Name'), 'Jo Kim')
  await userEvent.click(within(dialog()).getByRole('button', { name: 'Save' }))
  expect(await within(dialog()).findByRole('alert')).toHaveTextContent(
    'Someone with that name exists',
  )
})

it('People: deleting someone in use asks who takes over', async () => {
  const shiva = {
    id: ids.rent,
    displayName: 'Shiva',
    hasLogin: false,
    accounts: 1,
    transactions: 4,
  }
  const calls = mockApi({
    'GET /api/persons': { persons: [...PERSONS, shiva] },
    [`DELETE /api/persons/${shiva.id}`]: new Response(null, { status: 204 }),
  })
  open('people')
  await userEvent.click(await screen.findByRole('button', { name: 'Delete Shiva' }))
  expect(screen.queryByRole('button', { name: 'Delete Sam Rivera' })).toBeNull() // has a login
  const submit = within(dialog()).getByRole('button', { name: 'Delete Shiva' })
  expect(submit).toBeDisabled()
  await userEvent.selectOptions(within(dialog()).getByLabelText('Move everything to'), ids.personA)
  await userEvent.click(submit)
  await waitFor(() => {
    const del = calls.find((c) => c.method === 'DELETE')
    expect(del?.path).toBe(`/api/persons/${shiva.id}`)
    expect(del?.query.get('reassignTo')).toBe(ids.personA)
  })
})

it('Categories: a sub-category sends no kind of its own or colour', async () => {
  const calls = mockApi({
    'POST /api/categories': {
      id: ids.rent,
      name: 'Coffee',
      kind: 'spend',
      colorSlot: 2,
      icon: 'food',
      sort: 0,
      archived: false,
    },
  })
  open('categories')
  await userEvent.click(await screen.findByRole('button', { name: 'Add under Food' }))
  const d = dialog()
  expect(within(d).queryByText('Colour')).not.toBeInTheDocument()
  expect(within(d).getByText(/Takes the spending type and colour of Food/)).toBeInTheDocument()
  await userEvent.type(within(d).getByLabelText('Name'), 'Coffee')
  await userEvent.click(within(d).getByRole('button', { name: 'Icon food' }))
  await userEvent.click(within(d).getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(calls.some((c) => c.method === 'POST')).toBe(true))
  expect(calls.find((c) => c.method === 'POST')?.body).toEqual({
    name: 'Coffee',
    icon: 'food',
    parentId: ids.food,
    kind: 'spend',
  })
})

it('Categories: a top-level category picks type and colour; archive error is shown', async () => {
  const calls = mockApi({
    'POST /api/categories': {
      id: ids.rent,
      name: 'Pets',
      kind: 'spend',
      colorSlot: 5,
      icon: 'heart',
      sort: 0,
      archived: false,
    },
    'DELETE /api/categories/:id': problem(
      409,
      'category_in_use',
      'A rule still uses this category',
    ),
  })
  open('categories')
  await userEvent.click(await screen.findByRole('button', { name: 'Add category' }))
  await userEvent.type(within(dialog()).getByLabelText('Name'), 'Pets')
  await userEvent.click(within(dialog()).getByRole('button', { name: 'Colour 5' }))
  await userEvent.click(within(dialog()).getByRole('button', { name: 'Icon heart' }))
  await userEvent.click(within(dialog()).getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(calls.some((c) => c.method === 'POST')).toBe(true))
  expect(calls.find((c) => c.method === 'POST')?.body).toEqual({
    name: 'Pets',
    icon: 'heart',
    kind: 'spend',
    colorSlot: 5,
  })

  await userEvent.click(await screen.findByRole('button', { name: 'Edit Gas' }))
  await userEvent.click(within(dialog()).getByRole('button', { name: 'Archive' }))
  await userEvent.click(within(dialog()).getByRole('button', { name: 'Yes, archive' }))
  expect(await within(dialog()).findByRole('alert')).toHaveTextContent(
    'A rule still uses this category',
  )
})

it('Rules: lists rules with who made them', async () => {
  mockApi({ 'GET /api/rules': { rules: RULES } })
  open('rules')
  expect(await screen.findByText('corner grocer')).toBeInTheDocument()
  expect(await screen.findByText('Food › Groceries')).toBeInTheDocument()
  expect(screen.getByText('Built-in')).toBeInTheDocument()
})

it('Rules: previews before a setter is chosen, then saves with one', async () => {
  const calls = mockApi({
    'GET /api/rules': { rules: RULES },
    'POST /api/rules/preview': { matches: 3, sample: [] },
    'POST /api/rules': { ...RULES[0] },
  })
  open('rules')
  await userEvent.click(await screen.findByRole('button', { name: 'Add rule' }))
  const d = dialog()
  await userEvent.type(within(d).getByLabelText('Text'), 'bistro')
  expect(await within(d).findByText('Matches 3 transactions')).toBeInTheDocument()
  expect(within(d).getByRole('button', { name: 'Add rule' })).toBeDisabled()
  await userEvent.click(within(d).getByRole('button', { name: /Food/ }))
  await userEvent.click(within(d).getByRole('button', { name: /Dining out/ }))
  await userEvent.click(within(d).getByRole('button', { name: 'Add rule' }))
  await waitFor(() =>
    expect(calls.some((c) => c.method === 'POST' && c.path === '/api/rules')).toBe(true),
  )
  expect(calls.find((c) => c.path === '/api/rules' && c.method === 'POST')?.body).toEqual({
    matchType: 'merchant',
    pattern: 'bistro',
    applyToPast: true,
    categoryId: ids.dining,
  })
})

it('Rules: editing a built-in rule warns it will apply to all accounts; server error shown', async () => {
  mockApi({
    'GET /api/rules': { rules: RULES },
    'POST /api/rules/preview': { matches: 12, sample: [] },
    'PUT /api/rules/:id': problem(400, 'invalid_value', 'Not a valid regular expression'),
  })
  open('rules')
  await userEvent.click(await screen.findByRole('button', { name: 'Edit rule PAYMENT THANK YOU' }))
  expect(within(dialog()).getByText(/apply to all accounts/)).toBeInTheDocument()
  await userEvent.click(within(dialog()).getByRole('button', { name: 'Save rule' }))
  expect(await within(dialog()).findByRole('alert')).toHaveTextContent(
    'Not a valid regular expression',
  )
})

it('Accounts: editing keeps csvProfile and changing a holder keeps focus on the select', async () => {
  const profile = { dateColumn: 'Date', descriptionColumn: 'Desc', amountColumn: 'Amt' }
  const calls = mockApi({
    'GET /api/accounts': {
      accounts: [{ ...ACCOUNTS_ONE, csvProfile: profile }],
    },
    'PUT /api/accounts/:id': (r: MockRequest) => ({ ...ACCOUNTS_ONE, ...(r.body as object) }),
  })
  open('accounts')
  await userEvent.click(await screen.findByRole('button', { name: 'Edit Everyday chequing' }))
  await userEvent.click(within(dialog()).getByRole('button', { name: 'Add holder' }))
  const person = within(dialog()).getAllByLabelText('Person')[1] as HTMLElement
  person.focus()
  await userEvent.selectOptions(person, ids.personB)
  expect(within(dialog()).getAllByLabelText('Person')[1]).toHaveFocus()
  await userEvent.click(within(dialog()).getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(calls.some((c) => c.method === 'PUT')).toBe(true))
  const body = calls.find((c) => c.method === 'PUT')?.body as {
    csvProfile: unknown
    holders: unknown[]
  }
  expect(body.csvProfile).toEqual(profile)
  expect(body.holders).toHaveLength(2)
})

it('Categories: editing keeps sort', async () => {
  const calls = mockApi({
    'PUT /api/categories/:id': {
      id: ids.gas,
      name: 'Fuel',
      kind: 'spend',
      colorSlot: 3,
      icon: 'car',
      sort: 1,
      archived: false,
    },
  })
  open('categories')
  await userEvent.click(await screen.findByRole('button', { name: 'Edit Gas' }))
  const name = within(dialog()).getByLabelText('Name')
  await userEvent.clear(name)
  await userEvent.type(name, 'Fuel')
  await userEvent.click(within(dialog()).getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(calls.some((c) => c.method === 'PUT')).toBe(true))
  expect(calls.find((c) => c.method === 'PUT')?.body).toMatchObject({
    name: 'Fuel',
    sort: 1,
    parentId: ids.transport,
    kind: 'spend',
  })
})

it('Rules: editing saves, and bad amounts hide the preview', async () => {
  const calls = mockApi({
    'GET /api/rules': { rules: RULES },
    'POST /api/rules/preview': { matches: 7, sample: [] },
    'PUT /api/rules/:id': { ...RULES[0] },
  })
  open('rules')
  await userEvent.click(await screen.findByRole('button', { name: 'Edit rule corner grocer' }))
  const d = dialog()
  expect(await within(d).findByText('Matches 7 transactions')).toBeInTheDocument()
  await userEvent.click(within(d).getByText('Only when… (optional)'))
  await userEvent.type(within(d).getByLabelText('At least ($)'), 'abc')
  expect(within(d).queryByText('Matches 7 transactions')).not.toBeInTheDocument()
  expect(within(d).getByRole('button', { name: 'Save rule' })).toBeDisabled()
  await userEvent.clear(within(d).getByLabelText('At least ($)'))
  await userEvent.click(within(d).getByRole('button', { name: 'Save rule' }))
  await waitFor(() => expect(calls.some((c) => c.method === 'PUT')).toBe(true))
  expect(calls.find((c) => c.method === 'PUT')?.body).toMatchObject({
    pattern: 'corner grocer',
    categoryId: ids.groceries,
  })
})

const ACCOUNTS_ONE = {
  id: ids.chequing,
  archived: false,
  name: 'Everyday chequing',
  institution: 'Example Bank',
  kind: 'chequing',
  last4: '1234',
  holders: [{ personId: ids.personA, role: 'primary' }],
}

it('Places: lists unnamed descriptors and names one with a category', async () => {
  const place = {
    id: '00000000-0000-7000-8000-000000000601',
    name: 'XK77 LTD',
    named: false,
    sample: 'SQ *XK77 LTD TORONTO',
    txnCount: 2,
    spentCents: 2500,
    aliasCount: 0,
  }
  const calls = mockApi({
    'GET /api/places': { places: [place] },
    'PATCH /api/places/:id': { ...place, name: "Joe's Coffee", named: true },
  })
  open('places')
  await userEvent.click(await screen.findByRole('button', { name: /XK77 LTD/ }))
  const d = dialog()
  expect(within(d).getByText('SQ *XK77 LTD TORONTO')).toBeInTheDocument()
  // The guessed name can be confirmed as it is.
  expect(within(d).getByRole('button', { name: 'Save' })).toBeEnabled()
  await userEvent.clear(within(d).getByLabelText('Name'))
  await userEvent.type(within(d).getByLabelText('Name'), "Joe's Coffee")
  await userEvent.click(within(d).getByRole('button', { name: /Food/ }))
  await userEvent.click(within(d).getByRole('button', { name: /Dining out/ }))
  await userEvent.click(within(d).getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(calls.some((c) => c.method === 'PATCH')).toBe(true))
  expect(calls.find((c) => c.method === 'PATCH')?.body).toEqual({
    name: "Joe's Coffee",
    categoryId: ids.dining,
  })
})

it('Categories: each row links to its transactions, and asking again reports what was queued', async () => {
  const calls = mockApi({
    'POST /api/categories/suggest-again': Response.json({ merchants: 3 }, { status: 202 }),
  })
  open('categories')
  const view = await screen.findByRole('link', { name: 'See transactions in Food' })
  expect(view).toHaveAttribute('href', `/transactions?category=${ids.food}&month=all`)
  await userEvent.click(screen.getByRole('button', { name: 'Suggest categories again' }))
  expect(await screen.findByText(/Queued 3 merchants to ask again/)).toBeInTheDocument()
  expect(calls.some((c) => c.method === 'POST' && c.path === '/api/categories/suggest-again')).toBe(
    true,
  )
})
