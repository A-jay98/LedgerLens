import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { IMPORTS, ids, STATEMENTS } from '../../test/fixtures'
import { mockApi, renderWithProviders } from '../../test/mockApi'
import { Statements } from '../Statements'

afterEach(() => vi.unstubAllGlobals())

const imp = (over: object = {}) => ({ ...IMPORTS[0], ...over })
// jsdom's Blob cannot be read by fetch under Vitest, so a byte array stands in for the File.
const pdf = (name: string) =>
  Object.assign(new Uint8Array([1, 2]), { name, size: 2 }) as unknown as File

it('uploads several files and says what happened to each', async () => {
  let n = 0
  const calls = mockApi({
    'GET /api/imports': { imports: [] },
    'POST /api/uploads': (r: { query: URLSearchParams }) => {
      n++
      return Response.json(
        imp({
          id: `00000000-0000-4000-8000-0000000000a${n}`,
          fileName: r.query.get('filename'),
          status: n === 1 ? 'committed' : 'unbalanced',
          problem: n === 1 ? undefined : 'unbalanced',
        }),
        { status: 202 },
      )
    },
  })
  renderWithProviders(<Statements />)
  const input = await screen.findByTestId('file-input')
  fireEvent.change(input, { target: { files: [pdf('a.pdf'), pdf('b.pdf')] } })
  expect(await screen.findByText(/Balanced to the cent and imported/)).toBeInTheDocument()
  expect(
    await screen.findByText(/Nothing was imported: the lines do not add up/),
  ).toBeInTheDocument()
  expect(calls.filter((c) => c.path === '/api/uploads')).toHaveLength(2)
  expect(screen.getAllByRole('link', { name: /Open and fix|See the details/ })).toHaveLength(2)
})

it('refuses an unsupported file before sending it', async () => {
  const calls = mockApi({ 'GET /api/imports': { imports: [] } })
  renderWithProviders(<Statements />)
  const input = await screen.findByTestId('file-input')
  fireEvent.change(input, {
    target: {
      files: [
        Object.assign(new Uint8Array([1]), { name: 'photo.png', size: 1 }) as unknown as File,
      ],
    },
  })
  expect(await screen.findByText(/Only PDF, OFX\/QFX and CSV/)).toBeInTheDocument()
  expect(calls.some((c) => c.path === '/api/uploads')).toBe(false)
})

it('shows a failed upload plainly', async () => {
  mockApi({
    'GET /api/imports': { imports: [] },
    'POST /api/uploads': Response.json(
      { code: 'too_large', title: 'Too large', detail: 'The file is too large', status: 413 },
      { status: 413, headers: { 'Content-Type': 'application/problem+json' } },
    ),
  })
  renderWithProviders(<Statements />)
  fireEvent.change(await screen.findByTestId('file-input'), {
    target: { files: [pdf('a.pdf')] },
  })
  expect(await screen.findByRole('alert')).toHaveTextContent('The file is too large')
})

it('says so when the account list cannot be loaded', async () => {
  mockApi({
    'GET /api/statements': Response.json(
      { code: 'internal', title: 'Server error', status: 500 },
      { status: 500, headers: { 'Content-Type': 'application/problem+json' } },
    ),
    'GET /api/imports': { imports: IMPORTS },
  })
  renderWithProviders(<Statements />)
  expect(await screen.findByText('statement-2026-10.pdf')).toBeInTheDocument()
  expect(await screen.findByText(/could not load the account list/i)).toBeInTheDocument()
})

it('lists each account with its state and a way to fix a held one', async () => {
  mockApi({
    'GET /api/imports': { imports: [] },
    'GET /api/statements': {
      accounts: [
        ...STATEMENTS.slice(0, 1),
        {
          accountId: ids.card,
          state: 'held',
          heldImportId: '00000000-0000-4000-8000-0000000000b1',
          missingMonths: ['2026-09'],
        },
      ],
    },
  })
  renderWithProviders(<Statements />)
  expect(await screen.findByText('Up to date')).toBeInTheDocument()
  expect(screen.getByRole('link', { name: 'Fix the held upload' })).toHaveAttribute(
    'href',
    '/statements/00000000-0000-4000-8000-0000000000b1',
  )
  expect(screen.getByText(/Missing: Sep 2026/)).toBeInTheDocument()
})

it('asks for accounts first when there are none', async () => {
  mockApi({ 'GET /api/accounts': { accounts: [] }, 'GET /api/imports': { imports: [] } })
  renderWithProviders(<Statements />)
  await waitFor(() => expect(screen.getByText('Add your accounts first')).toBeInTheDocument())
})

it('shows an error for a failing status list that is not "not implemented"', async () => {
  mockApi({
    'GET /api/statements': Response.json(
      { code: 'internal', title: 'Oops', status: 500 },
      { status: 500, headers: { 'Content-Type': 'application/problem+json' } },
    ),
    'GET /api/imports': { imports: [] },
  })
  renderWithProviders(<Statements />)
  expect(await screen.findByText(/Could not load the account list/)).toBeInTheDocument()
})

it('marks scanned uploads with an OCR chip', async () => {
  mockApi({
    'GET /api/statements': { accounts: [] },
    'GET /api/imports': {
      imports: [{ ...(IMPORTS[0] as (typeof IMPORTS)[number]), ocrUsed: true }],
    },
  })
  renderWithProviders(<Statements />)
  expect(await screen.findByText('OCR')).toBeInTheDocument()
})

it('explains when a statement was available for a due account', async () => {
  mockApi({
    'GET /api/imports': { imports: [] },
    'GET /api/statements': {
      accounts: [
        {
          accountId: ids.card,
          state: 'overdue',
          lastPeriodEnd: '2026-10-31',
          expectedOn: '2026-12-03',
        },
      ],
    },
  })
  renderWithProviders(<Statements />)
  expect(await screen.findByText('Overdue')).toBeInTheDocument()
  expect(screen.getByText(/It was available from/)).toBeInTheDocument()
})
