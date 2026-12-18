import { render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { App } from './App'

it('shows the server version from /api/health', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn(async () => Response.json({ status: 'ok', version: 'r7', commit: 'abc' })),
  )
  render(<App />)
  expect(screen.getByRole('heading', { name: 'LedgerLens' })).toBeInTheDocument()
  expect(await screen.findByText('Server: r7')).toBeInTheDocument()
})
