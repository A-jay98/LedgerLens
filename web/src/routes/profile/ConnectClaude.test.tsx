import { fireEvent, screen, within } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { mockApi, renderWithProviders } from '../../test/mockApi'
import { ConnectClaude } from './ConnectClaude'

afterEach(() => vi.unstubAllGlobals())

const phone = {
  id: '00000000-0000-4000-8000-0000000000c1',
  name: 'My iPhone',
  scopes: ['capture'],
  createdAt: '2026-12-01T10:00:00Z',
}
const laptop = {
  id: '00000000-0000-4000-8000-0000000000c2',
  name: 'Laptop',
  scopes: ['mcp:read'],
  createdAt: '2026-12-02T10:00:00Z',
}

it('says it is off, and where an admin turns it on', async () => {
  mockApi({
    'GET /api/mcp/status': { enabled: false },
    'GET /api/me/device-tokens': { tokens: [] },
  })
  renderWithProviders(<ConnectClaude />)
  expect(await screen.findByText(/switched off/)).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Connect a computer' })).not.toBeInTheDocument()
})

it('lists only Claude tokens, never the phone upload ones', async () => {
  mockApi({
    'GET /api/mcp/status': { enabled: true },
    'GET /api/me/device-tokens': { tokens: [phone, laptop] },
  })
  renderWithProviders(<ConnectClaude />)
  expect(await screen.findByText('Laptop')).toBeInTheDocument()
  expect(screen.getByText(/Read only/)).toBeInTheDocument()
  expect(screen.queryByText('My iPhone')).not.toBeInTheDocument()
})

it('creates a read-and-propose token by default and shows it once with the setup steps', async () => {
  const calls = mockApi({
    'GET /api/mcp/status': { enabled: true },
    'GET /api/me/device-tokens': { tokens: [] },
    'POST /api/me/device-tokens': () =>
      Response.json(
        { token: { ...laptop, scopes: ['mcp:read', 'mcp:write'] }, secret: 'llt_secretvalue' },
        { status: 201 },
      ),
  })
  renderWithProviders(<ConnectClaude />)
  fireEvent.click(await screen.findByRole('button', { name: 'Connect a computer' }))
  const dialog = await screen.findByRole('dialog', { hidden: true })
  expect(within(dialog).queryByTestId('token-secret')).not.toBeInTheDocument()
  fireEvent.change(within(dialog).getByLabelText('Computer name'), { target: { value: 'Laptop' } })
  fireEvent.click(within(dialog).getByRole('button', { name: 'Create token' }))
  expect(await within(dialog).findByTestId('token-secret')).toHaveTextContent('llt_secretvalue')
  expect(calls.find((c) => c.method === 'POST')?.body).toEqual({
    name: 'Laptop',
    scopes: ['mcp:read', 'mcp:write'],
  })
  expect(within(dialog).getByText(/claude mcp add ledgerlens/)).toBeInTheDocument()
  expect(within(dialog).getByText(/claude_desktop_config|Edit Config/)).toBeInTheDocument()
  // The secret is never part of the commands the page prints.
  expect(dialog.textContent?.split('llt_secretvalue').length).toBe(2)
})
