import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { mockApi, renderWithProviders } from '../../test/mockApi'
import { PhoneSetup } from './PhoneSetup'

afterEach(() => vi.unstubAllGlobals())

const tok = {
  id: '00000000-0000-4000-8000-0000000000c1',
  name: 'My iPhone',
  scopes: ['capture'],
  createdAt: '2026-12-01T10:00:00Z',
  lastUsedAt: null,
}

it('lists phones and revokes one after a confirmation', async () => {
  let live = [tok]
  const calls = mockApi({
    'GET /api/me/device-tokens': () => ({ tokens: live }),
    'DELETE /api/me/device-tokens/:id': () => {
      live = []
      return new Response(null, { status: 204 })
    },
  })
  renderWithProviders(<PhoneSetup />)
  expect(await screen.findByText('My iPhone')).toBeInTheDocument()
  expect(screen.getByText(/never used/)).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: 'Revoke My iPhone' }))
  expect(calls.some((c) => c.method === 'DELETE')).toBe(false) // asks first
  fireEvent.click(screen.getByRole('button', { name: 'Keep' }))
  fireEvent.click(screen.getByRole('button', { name: 'Revoke My iPhone' }))
  fireEvent.click(screen.getByRole('button', { name: 'Revoke My iPhone' }))
  await waitFor(() => expect(screen.getByText('No phones set up yet.')).toBeInTheDocument())
  expect(calls.filter((c) => c.method === 'DELETE')).toHaveLength(1)
})

it('creates an upload-only token and shows it once', async () => {
  const calls = mockApi({
    'GET /api/me/device-tokens': { tokens: [] },
    'POST /api/me/device-tokens': () =>
      Response.json({ token: tok, secret: 'llt_secretvalue' }, { status: 201 }),
  })
  renderWithProviders(<PhoneSetup />)
  fireEvent.click(await screen.findByRole('button', { name: 'Set up a phone' }))
  const dialog = await screen.findByRole('dialog', { hidden: true })
  expect(within(dialog).queryByTestId('token-secret')).not.toBeInTheDocument()
  fireEvent.change(within(dialog).getByLabelText('Phone name'), { target: { value: 'My iPhone' } })
  fireEvent.click(within(dialog).getByRole('button', { name: 'Create token' }))
  expect(await within(dialog).findByTestId('token-secret')).toHaveTextContent('llt_secretvalue')
  expect(calls.find((c) => c.method === 'POST')?.body).toEqual({
    name: 'My iPhone',
    scopes: ['capture'],
  })
  expect(within(dialog).getByText(/Get Contents of URL/)).toBeInTheDocument()
  expect(within(dialog).getByText(/Authorization/)).toBeInTheDocument()
})

it('shows no token when the dialog is opened again', async () => {
  mockApi({
    'GET /api/me/device-tokens': { tokens: [] },
    'POST /api/me/device-tokens': () =>
      Response.json({ token: tok, secret: 'llt_secretvalue' }, { status: 201 }),
  })
  renderWithProviders(<PhoneSetup />)
  fireEvent.click(await screen.findByRole('button', { name: 'Set up a phone' }))
  const d = await screen.findByRole('dialog', { hidden: true })
  fireEvent.change(within(d).getByLabelText('Phone name'), { target: { value: 'x' } })
  fireEvent.click(within(d).getByRole('button', { name: 'Create token' }))
  await within(d).findByTestId('token-secret')
  fireEvent.click(within(d).getByRole('button', { name: 'Done' }))
  fireEvent.click(screen.getByRole('button', { name: 'Set up a phone' }))
  expect(screen.queryByText('llt_secretvalue')).not.toBeInTheDocument()
})
