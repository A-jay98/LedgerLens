import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import type { Txn } from '../../api/hooks/transactions'
import { ids, TRANSACTIONS } from '../../test/fixtures'
import { mockApi, renderWithProviders } from '../../test/mockApi'
import { Orders } from '../Orders'

afterEach(() => vi.unstubAllGlobals())

const charge = TRANSACTIONS[0] as Txn // Corner Grocer, 84.12
const none = { charges: [] }
// The charge opened from a transaction is fetched on its own, with no orders yet.
const alone = (r: { query: URLSearchParams }) =>
  r.query.get('txn') ? { charges: [{ txn: charge, matches: [] }] } : none

const typeIn = () => {
  fireEvent.change(screen.getByLabelText('Item 1 name'), { target: { value: 'Rice' } })
  fireEvent.change(screen.getByLabelText('Item 1 amount'), { target: { value: '50' } })
  fireEvent.change(screen.getByLabelText('Item 1 category'), { target: { value: ids.groceries } })
  fireEvent.change(screen.getByLabelText('Item 2 name'), { target: { value: 'Soap' } })
  fireEvent.change(screen.getByLabelText('Item 2 amount'), { target: { value: '30' } })
}

it('splits a charge from any shop: writes the order, then confirms it for the charge', async () => {
  const calls = mockApi({
    'GET /api/orders/charges': alone,
    'POST /api/orders': (r: { body?: unknown }) => ({ id: ids.card, ...(r.body as object) }),
    'POST /api/order-matches': { txn: charge, matches: [] },
  })
  renderWithProviders(<Orders />, { path: `/orders?txn=${charge.id}` })
  await screen.findByText('What was in it')
  await screen.findAllByRole('option', { name: 'Food › Groceries' })
  typeIn()
  expect(screen.getByRole('status')).toHaveTextContent('$4.12 of shipping, tax or fees')
  expect(screen.getByText('Parts without a category stay in Review.')).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: 'Split charge' }))
  await waitFor(() => expect(calls.some((c) => c.path === '/api/order-matches')).toBe(true))
  const order = calls.find((c) => c.path === '/api/orders' && c.method === 'POST')?.body as {
    merchant: string
    totalCents: number
    orderRef: string
    items: { totalCents: number; categoryId?: string }[]
  }
  expect(order.merchant).toBe('Corner Grocer')
  expect(order.totalCents).toBe(8412)
  expect(order.orderRef).toBe(`manual-${charge.id}`)
  expect(order.items.map((i) => i.totalCents)).toEqual([5000, 3000])
  expect(order.items[0]?.categoryId).toBe(ids.groceries)
  const pick = calls.find((c) => c.path === '/api/order-matches')?.body as {
    txnId: string
    apply: { mode: string }
  }
  expect(pick.txnId).toBe(charge.id)
  expect(pick.apply.mode).toBe('split')
})

it('removes the order again when confirming it fails, so nothing is left behind', async () => {
  const calls = mockApi({
    'GET /api/orders/charges': alone,
    'POST /api/orders': { id: ids.card, matches: [] },
    'POST /api/order-matches': () =>
      new Response(
        JSON.stringify({ code: 'conflict', title: 'Conflict', detail: 'Already matched' }),
        {
          status: 409,
          headers: { 'Content-Type': 'application/problem+json' },
        },
      ),
    'DELETE /api/orders/:id': new Response(null, { status: 204 }),
  })
  renderWithProviders(<Orders />, { path: `/orders?txn=${charge.id}` })
  await screen.findByText('What was in it')
  typeIn()
  fireEvent.click(screen.getByRole('button', { name: 'Split charge' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('Already matched')
  expect(calls.some((c) => c.method === 'DELETE' && c.path === `/api/orders/${ids.card}`)).toBe(
    true,
  )
})

it('will not save an item without a name or a plain amount', async () => {
  mockApi({ 'GET /api/orders/charges': alone })
  renderWithProviders(<Orders />, { path: `/orders?txn=${charge.id}` })
  await screen.findByText('What was in it')
  fireEvent.change(screen.getByLabelText('Item 1 amount'), { target: { value: 'abc' } })
  expect(screen.getByRole('button', { name: 'Split charge' })).toBeDisabled()
  expect(screen.getByRole('status')).toHaveTextContent('Give each item a name')
})

it('lists charges and offers a found order with its categories', async () => {
  const order = {
    id: ids.card,
    source: 'amazon_export',
    merchant: 'Amazon.ca',
    orderRef: '111-1',
    orderedOn: '2026-11-25',
    totalCents: 8000,
    paymentHint: '',
    items: [
      { id: ids.dining, position: 0, name: 'Kettle', quantity: 1, totalCents: 8000, shipment: '' },
    ],
    matches: [],
  }
  const calls = mockApi({
    'GET /api/orders/charges': {
      charges: [
        {
          txn: charge,
          matches: [
            {
              id: ids.food,
              orderId: order.id,
              shipment: '',
              source: 'auto',
              status: 'suggested',
              scopeCents: 8000,
              order,
            },
          ],
        },
      ],
    },
    'PUT /api/order-matches/:id': { txn: charge, matches: [] },
  })
  renderWithProviders(<Orders />)
  fireEvent.click(await screen.findByRole('button', { name: /Corner Grocer/ }))
  expect(await screen.findByText(/the charge is \$4.12 more/)).toBeInTheDocument()
  await screen.findAllByRole('option', { name: 'Shopping' })
  fireEvent.change(screen.getByLabelText('Category for Kettle'), {
    target: { value: ids.shopping },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Split by this order' }))
  await waitFor(() => expect(calls.some((c) => c.method === 'PUT')).toBe(true))
  const put = calls.find((c) => c.method === 'PUT')?.body as {
    status: string
    apply: { itemCategories: { categoryId: string }[] }
  }
  expect(put.status).toBe('confirmed')
  expect(put.apply.itemCategories[0]?.categoryId).toBe(ids.shopping)
})

it('opened from a transaction that is already split, shows the order with Remove order', async () => {
  const order = {
    id: ids.card,
    source: 'manual',
    merchant: 'Corner Grocer',
    orderRef: `manual-${charge.id}`,
    orderedOn: '2026-11-28',
    totalCents: 8412,
    paymentHint: '',
    items: [
      { id: ids.dining, position: 0, name: 'Rice', quantity: 1, totalCents: 8412, shipment: '' },
    ],
    matches: [],
  }
  const done = {
    txn: charge,
    matches: [
      {
        id: ids.food,
        orderId: order.id,
        shipment: '',
        source: 'user',
        status: 'confirmed',
        scopeCents: 8412,
        order,
      },
    ],
  }
  const calls = mockApi({
    // Found by its id even though it is not in the first page of either list.
    'GET /api/orders/charges': (r: { query: URLSearchParams }) =>
      r.query.get('txn') ? { charges: [done] } : none,
    'DELETE /api/orders/:id': new Response(null, { status: 204 }),
  })
  renderWithProviders(<Orders />, { path: `/orders?txn=${charge.id}` })
  fireEvent.click(await screen.findByRole('button', { name: 'Remove order' }))
  await waitFor(() =>
    expect(calls.some((c) => c.method === 'DELETE' && c.path === `/api/orders/${order.id}`)).toBe(
      true,
    ),
  )
})
