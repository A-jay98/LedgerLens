import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { mockApi, renderWithProviders } from '../../test/mockApi'
import { LinkRow, linkLabel, type TxnLink } from './LinkRow'

const link = (over: Partial<TxnLink> = {}): TxnLink => ({
  id: '018f0000-0000-7000-8000-0000000000a1',
  kind: 'refund',
  status: 'suggested',
  txnId: '018f0000-0000-7000-8000-0000000000b1',
  amountCents: -4599,
  postedOn: '2026-03-02',
  accountId: '018f0000-0000-7000-8000-0000000000c1',
  description: 'SHOPCO 123',
  ...over,
})

afterEach(() => vi.unstubAllGlobals())

it('words the other half by its direction', () => {
  expect(linkLabel({ kind: 'refund', amountCents: -100 })).toBe('Refund of')
  expect(linkLabel({ kind: 'refund', amountCents: 100 })).toBe('Refunded by')
  expect(linkLabel({ kind: 'card_payment', amountCents: 100 })).toBe('Paid to card')
  expect(linkLabel({ kind: 'transfer', amountCents: -100 })).toBe('Transfer from')
})

it('confirms a suggestion', async () => {
  const calls = mockApi({ 'PUT /api/links/:id': null })
  renderWithProviders(
    <ul>
      <LinkRow link={link()} accountName="Card" />
    </ul>,
  )
  expect(screen.getByText('Refund of')).toBeInTheDocument()
  expect(screen.getByText('Suggested')).toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: 'Yes, link them' }))
  await waitFor(() => expect(calls.some((c) => c.method === 'PUT')).toBe(true))
  expect(calls.find((c) => c.method === 'PUT')?.body).toEqual({ status: 'confirmed' })
})

it('unlinks an automatic link', async () => {
  const calls = mockApi({ 'PUT /api/links/:id': null })
  renderWithProviders(
    <ul>
      <LinkRow link={link({ status: 'auto' })} />
    </ul>,
  )
  expect(screen.getByText('Linked')).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Yes, link them' })).toBeNull()
  await userEvent.click(screen.getByRole('button', { name: 'Unlink' }))
  await waitFor(() => expect(calls.some((c) => c.method === 'PUT')).toBe(true))
  expect(calls.find((c) => c.method === 'PUT')?.body).toEqual({ status: 'rejected' })
})
