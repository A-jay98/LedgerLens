import { fireEvent, screen, waitFor } from '@testing-library/react'
import { Route, Routes } from 'react-router'
import { afterEach, expect, it, vi } from 'vitest'
import type { Receipt as R, ReceiptItem, ReceiptWrite } from '../../api/hooks/receipts'
import type { Txn } from '../../api/hooks/transactions'
import { ids, TRANSACTIONS } from '../../test/fixtures'
import { mockApi, renderWithProviders } from '../../test/mockApi'
import { Receipt } from '../Receipt'
import { AddReceipt, ReceiptRow } from './AddReceipt'
import { draftOf, groups, noEdits, REST } from './draft'
import { OpenReceipts } from './OpenReceipts'

afterEach(() => vi.unstubAllGlobals())

const charge = TRANSACTIONS[0] as Txn // Corner Grocer, 84.12
const item = (id: string, name: string, netCents: number, more: Partial<ReceiptItem> = {}) => ({
  id,
  name,
  netCents,
  quantity: 1,
  taxCents: 0,
  unsure: false,
  top: 0,
  bottom: 0,
  categorySource: '' as const,
  ...more,
})
const receipt = (more: Partial<R> = {}): R => ({
  id: 'r1',
  status: 'check',
  problem: '',
  merchant: 'Example Wholesale',
  purchasedOn: '2026-11-28',
  taxCents: 100,
  totalCents: 5100,
  refund: false,
  hasPage: false,
  createdAt: '2026-11-28T20:00:00Z',
  items: [
    item('a', 'ORG BANANAS', 3000, { categoryId: ids.groceries, categorySource: 'learned' }),
    item('b', 'PAPER TWL', 2000, { taxCents: 100 }),
  ],
  candidates: [],
  ...more,
})
const show = () =>
  renderWithProviders(
    <Routes>
      <Route path="receipts/:id" element={<Receipt />} />
      <Route path="*" element={<AddReceipt txnId={charge.id} />} />
    </Routes>,
    { path: '/receipts/r1' },
  )
const pick = async (name: string) =>
  fireEvent.click(await screen.findByRole('button', { name, hidden: true }))

it('asks only about the line it does not know, then saves everything', async () => {
  let now = receipt()
  const calls = mockApi({
    'GET /api/receipts/:id': () => now,
    'PUT /api/receipts/:id': () => {
      now = receipt({ status: 'done', txn: charge })
      return now
    },
  })
  show()
  const check = await screen.findByRole('region', { name: 'To check' })
  expect(check).toHaveTextContent('PAPER TWL')
  expect(check).not.toHaveTextContent('ORG BANANAS')
  const ok = screen.getByRole('button', { name: 'Looks right' })
  expect(ok).toBeDisabled()
  fireEvent.click(screen.getByRole('button', { name: 'What is it?' }))
  await pick('Shopping')
  expect(ok).toBeEnabled()
  fireEvent.click(ok)
  expect(await screen.findByText('All split')).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Looks right' })).toBeNull()
  const body = calls.find((c) => c.method === 'PUT')?.body as ReceiptWrite
  expect(body).toEqual({
    merchant: 'Example Wholesale',
    purchasedOn: '2026-11-28',
    taxCents: 100,
    totalCents: 5100,
    items: [
      { id: 'a', name: 'ORG BANANAS', netCents: 3000, categoryId: ids.groceries },
      { id: 'b', name: 'PAPER TWL', netCents: 2000, categoryId: ids.shopping },
    ],
  })
})

it('shows money no line accounts for, and a price can be corrected instead', async () => {
  mockApi({
    'GET /api/receipts/:id': receipt({
      items: [
        item('a', 'ORG BANANAS', 3000, { categoryId: ids.groceries }),
        item('b', 'PAPER TWL', 1500, { categoryId: ids.shopping, unsure: true }),
      ],
    }),
  })
  show()
  expect(await screen.findByText(/is on the receipt but not on the list/)).toHaveTextContent(
    '$5.00',
  )
  const ok = screen.getByRole('button', { name: 'Looks right' })
  expect(ok).toBeDisabled()
  const price = screen.getByLabelText('Price of PAPER TWL')
  fireEvent.change(price, { target: { value: '2o' } })
  expect(ok).toBeDisabled()
  fireEvent.change(price, { target: { value: '20' } })
  expect(ok).toBeEnabled()
  expect(screen.queryByText(/not on the list/)).toBeNull()
})

it('needs nothing once done, and a category can still be changed', async () => {
  mockApi({
    'GET /api/receipts/:id': receipt({
      status: 'done',
      txn: charge,
      items: [item('a', 'ORG BANANAS', 5000, { categoryId: ids.groceries, unsure: true })],
    }),
  })
  show()
  expect(await screen.findByText('All split')).toBeInTheDocument()
  expect(screen.queryByRole('region', { name: 'To check' })).toBeNull()
  expect(screen.queryByRole('button', { name: 'Save' })).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: /ORG BANANAS/, hidden: true }))
  await pick('Shopping')
  expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled()
})

it('offers the charges when several have the amount', async () => {
  const other = TRANSACTIONS[1] as Txn
  const calls = mockApi({
    'GET /api/receipts/:id': receipt({
      candidates: [charge, other],
      items: [item('a', 'ORG BANANAS', 5000, { categoryId: ids.groceries })],
    }),
    'PUT /api/receipts/:id': receipt({ status: 'done', txn: other }),
  })
  show()
  fireEvent.click(await screen.findByRole('radio', { name: /Example Bistro/ }))
  fireEvent.click(screen.getByRole('button', { name: 'Looks right' }))
  await waitFor(() =>
    expect(calls.find((c) => c.method === 'PUT')?.body).toMatchObject({ txnId: other.id }),
  )
})

it('asks about a charge that turned up under another name', async () => {
  const calls = mockApi({
    'GET /api/receipts/:id': receipt({
      status: 'done',
      candidates: [charge],
      items: [item('a', 'ORG BANANAS', 5000, { categoryId: ids.groceries })],
    }),
    'PUT /api/receipts/:id': receipt({ status: 'done', txn: charge }),
  })
  show()
  expect(await screen.findByRole('radio', { name: /Corner Grocer/ })).toBeChecked()
  fireEvent.click(screen.getByRole('button', { name: 'Yes, split it' }))
  await waitFor(() =>
    expect(calls.find((c) => c.method === 'PUT')?.body).toMatchObject({ txnId: charge.id }),
  )
})

it('sends the photo for the charge and goes to the receipt', async () => {
  const calls = mockApi({
    'POST /api/receipts': receipt({ status: 'reading' }),
    'GET /api/receipts/:id': receipt({ status: 'failed', problem: 'unreadable' }),
  })
  renderWithProviders(
    <Routes>
      <Route path="receipts/:id" element={<Receipt />} />
      <Route path="*" element={<ReceiptRow txn={charge} />} />
    </Routes>,
  )
  fireEvent.change(screen.getByLabelText('Receipt photo or PDF'), {
    // Bytes as text: a jsdom File cannot be sent through Node's fetch.
    target: { files: ['photo'] },
  })
  expect(await screen.findByText('Too hard to read')).toBeInTheDocument()
  expect(calls.find((c) => c.method === 'POST')?.query.get('txn')).toBe(charge.id)
})

it('lists receipts that wait for someone, and nothing otherwise', async () => {
  mockApi({ 'GET /api/receipts': { receipts: [receipt()] } })
  renderWithProviders(<OpenReceipts />)
  expect(await screen.findByRole('link', { name: /Example Wholesale/ })).toHaveAttribute(
    'href',
    '/receipts/r1',
  )
})

it('keeps the lines adding up to the total', () => {
  const r = receipt({ totalCents: 5600 })
  const d = draftOf(r, { ...noEdits, categories: { b: ids.shopping } })
  expect(d.restCents).toBe(500)
  expect(d.body).toBeUndefined()
  const ok = draftOf(r, { ...noEdits, categories: { b: ids.shopping, [REST]: ids.dining } })
  expect(groups(ok.lines).map((g) => g.cents)).toEqual([3000, 2100, 500])
  const sum = ok.body?.items.reduce((s, i) => s + i.netCents, ok.body.taxCents)
  expect(sum).toBe(5600)
  expect(draftOf(r, { ...noEdits, total: '51.00' }).restCents).toBe(0)
})
