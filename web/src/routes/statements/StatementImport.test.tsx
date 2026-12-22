import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Route, Routes } from 'react-router'
import { afterEach, expect, it, vi } from 'vitest'
import { IMPORTS, ids, ME } from '../../test/fixtures'
import '../../test/dialog'
import { type MockRequest, mockApi, renderWithProviders } from '../../test/mockApi'
import { StatementImport } from '../StatementImport'

afterEach(() => vi.unstubAllGlobals())

const ID = IMPORTS[0]?.id as string
const base = IMPORTS[0] as NonNullable<(typeof IMPORTS)[number]>

type Over = Record<string, unknown>
const detail = (
  over: Over = {},
  lines: unknown[] = [],
  suspects: number[] = [],
  csv?: unknown,
) => ({
  import: { ...base, ...over },
  lines,
  suspects,
  ...(csv ? { csv } : {}),
})
const csv = () => ({
  delimiter: ',',
  columns: 3,
  rows: [
    ['Date', 'Description', 'Amount'],
    ['2026-10-05', 'COFFEE SHOP', '-4.50'],
    ['2026-10-06', 'PAYROLL', '1200.00'],
  ],
  guess: {
    hasHeader: true,
    dateColumn: 0,
    descriptionColumn: 1,
    amountColumn: 2,
    dateFormat: '2006-1-2',
  },
  dateFormats: ['2006-1-2'],
})
const line = (lineNo: number, amountCents: number, description = `LINE ${lineNo}`) => ({
  lineNo,
  postedOn: '2026-10-05',
  amountCents,
  description,
  duplicate: false,
})

function show(d: unknown, routes: Record<string, unknown> = {}, admin = false) {
  const calls = mockApi({
    [`GET /api/imports/${ID}`]: d,
    'GET /api/me': { ...ME, isAdmin: admin },
    ...routes,
  })
  renderWithProviders(
    <Routes>
      <Route path="/statements" element={<p>list page</p>} />
      <Route path="/statements/:id" element={<StatementImport />} />
    </Routes>,
    { path: `/statements/${ID}` },
  )
  return calls
}
const last = (calls: MockRequest[], path: string) => calls.filter((c) => c.path === path).at(-1)

it('queued: says it is reading', async () => {
  show(detail({ status: 'queued' }))
  expect(await screen.findByText('Reading your statement')).toBeInTheDocument()
})

it('committed: balanced, reviews offered, Amex marked beta', async () => {
  show(detail({ parserId: 'amex_ca_pdf' }, [line(1, -34_212)]))
  expect(await screen.findByText('Balanced to the cent and imported')).toBeInTheDocument()
  expect(screen.getByText('Beta: built from a sample')).toBeInTheDocument()
  expect(screen.getByText(/\$0.00 ✓ balanced/)).toBeInTheDocument()
  expect(screen.getByRole('link', { name: 'Review 3 transactions' })).toBeInTheDocument()
  expect(screen.queryByText('Download redacted layout')).not.toBeInTheDocument()
})

it('scanned: shows the OCR chip with a hint to check the figures', async () => {
  show(detail({ ocrUsed: true }, [line(1, -34_212)]))
  expect(await screen.findByText('OCR: check the figures')).toBeInTheDocument()
})

it('unknown layout: tells what to do; the redacted layout is for admins only', async () => {
  show(detail({ status: 'needs_input', problem: 'unknown_layout', closingCents: undefined }))
  expect(
    await screen.findByText(/Ask an admin to download the redacted layout/),
  ).toBeInTheDocument()
  expect(screen.queryByRole('link', { name: 'Download redacted layout' })).not.toBeInTheDocument()
})

it('unknown layout, admin: redacted layout link and its explanation', async () => {
  show(detail({ status: 'needs_input', problem: 'unknown_layout' }), {}, true)
  const a = await screen.findByRole('link', { name: 'Download redacted layout' })
  expect(a).toHaveAttribute('href', `/api/imports/${ID}/redacted`)
  expect(
    screen.getByText(/names, digits and merchants masked/, { selector: 'p' }),
  ).toBeInTheDocument()
})

it('csv waiting for a mapping shows the mapping form, not a dead end', async () => {
  show(
    detail({ status: 'needs_input', problem: 'unknown_layout', fileName: 'x.csv' }, [], [], csv()),
  )
  expect(await screen.findByText('This CSV needs its columns mapped')).toBeInTheDocument()
  expect(screen.getByRole('heading', { name: 'Map the columns' })).toBeInTheDocument()
  expect(screen.queryByText(/not available yet/)).not.toBeInTheDocument()
})

it('a CSV that does not balance offers its mapping again, folded away', async () => {
  show(
    detail(
      { status: 'unbalanced', problem: 'unbalanced', diffCents: 100, fileName: 'x.csv' },
      [line(1, -500)],
      [],
      csv(),
    ),
  )
  expect(await screen.findByText('Change the column mapping')).toBeInTheDocument()
})

it('unreadable PDF: says to get a text PDF or OFX/CSV', async () => {
  show(detail({ status: 'failed', problem: 'unreadable' }))
  expect(await screen.findByText('This file has no text we can read')).toBeInTheDocument()
  expect(screen.getByText(/OFX\/QFX or CSV export/)).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Read again' })).toBeInTheDocument()
})

it('account unknown: picks an account and resolves with its id', async () => {
  const calls = show(
    detail({ status: 'needs_input', problem: 'account_unknown', accountId: undefined }),
    { [`POST /api/imports/${ID}/resolve`]: Response.json({}, { status: 202 }) },
  )
  await userEvent.selectOptions(await screen.findByLabelText(/Which account/), ids.card)
  await userEvent.click(screen.getByRole('button', { name: 'File under this account' }))
  await waitFor(() =>
    expect(last(calls, `/api/imports/${ID}/resolve`)?.body).toEqual({ accountId: ids.card }),
  )
})

it('a CSV waiting for its account pre-selects the likely one but does not file it', async () => {
  const calls = show(
    {
      ...detail({
        status: 'needs_input',
        problem: 'account_unknown',
        accountId: undefined,
        fileName: 'x.csv',
      }),
      suggestedAccountId: ids.card,
    },
    { [`POST /api/imports/${ID}/resolve`]: Response.json({}, { status: 202 }) },
  )
  const select = await screen.findByLabelText(/Which account/)
  expect(select).toHaveValue(ids.card)
  expect(calls.some((c) => c.path === `/api/imports/${ID}/resolve`)).toBe(false)
  await userEvent.click(screen.getByRole('button', { name: 'File under this account' }))
  await waitFor(() =>
    expect(last(calls, `/api/imports/${ID}/resolve`)?.body).toEqual({ accountId: ids.card }),
  )
})

it('balances missing on a card: asks for the amount owed and sends the owed sign', async () => {
  const calls = show(
    detail({
      status: 'needs_input',
      problem: 'balances_missing',
      accountId: ids.card,
      openingCents: undefined,
      closingCents: undefined,
    }),
    { [`POST /api/imports/${ID}/resolve`]: Response.json({}, { status: 202 }) },
  )
  await userEvent.type(await screen.findByLabelText(/Amount owed at the start/), '500')
  await userEvent.type(screen.getByLabelText(/Amount owed at the end/), '842.12')
  await userEvent.click(screen.getByRole('button', { name: /Check again/ }))
  await waitFor(() =>
    expect(last(calls, `/api/imports/${ID}/resolve`)?.body).toEqual({
      openingCents: -50_000,
      closingCents: -84_212,
    }),
  )
})

it('overlap: confirms with allowOverlap', async () => {
  const calls = show(detail({ status: 'needs_input', problem: 'overlap' }), {
    [`POST /api/imports/${ID}/resolve`]: Response.json({}, { status: 202 }),
  })
  await userEvent.click(await screen.findByRole('button', { name: 'Import anyway' }))
  await waitFor(() =>
    expect(last(calls, `/api/imports/${ID}/resolve`)?.body).toEqual({ allowOverlap: true }),
  )
})

const unbalanced = () =>
  detail(
    {
      status: 'unbalanced',
      problem: 'unbalanced',
      diffCents: 2_000,
      openingCents: 0,
      closingCents: -8_000,
      linesCents: -10_000,
    },
    [line(1, -4_000), line(2, 1_000, 'FEE'), line(3, -7_000)],
    [2],
  )

it('unbalanced: marks the suspect, previews a flip and sends flipLines', async () => {
  const calls = show(unbalanced(), {
    [`POST /api/imports/${ID}/resolve`]: Response.json({}, { status: 202 }),
  })
  expect(await screen.findByText('Matches the difference')).toBeInTheDocument()
  expect(screen.getByTestId('off-by')).toHaveTextContent('$20.00')
  await userEvent.click(screen.getByRole('button', { name: /Select the matching line/ }))
  expect(screen.getByText(/it would be/)).toHaveTextContent('balanced')
  expect(screen.getByText('Sign flipped')).toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: /^Flip 1 and re-check/ }))
  await waitFor(() =>
    expect(last(calls, `/api/imports/${ID}/resolve`)?.body).toEqual({ flipLines: [2] }),
  )
})

it('unbalanced: only an admin can force, with a reason', async () => {
  show(unbalanced())
  await screen.findByText('Matches the difference')
  expect(screen.queryByRole('button', { name: /Import anyway/ })).not.toBeInTheDocument()
})

it('unbalanced, admin: force needs a reason and sends it', async () => {
  const calls = show(unbalanced(), { [`POST /api/imports/${ID}/force`]: { ...base } }, true)
  await userEvent.click(await screen.findByRole('button', { name: /Import anyway/ }))
  const dlg = screen.getByRole('dialog')
  const go = within(dlg).getByRole('button', { name: 'Import with this reason' })
  expect(go).toBeDisabled()
  await userEvent.type(within(dlg).getByLabelText('Reason'), 'Bank fee misprinted')
  await userEvent.click(go)
  await waitFor(() =>
    expect(last(calls, `/api/imports/${ID}/force`)?.body).toEqual({
      reason: 'Bank fee misprinted',
    }),
  )
})

it('discard asks first, then returns to the list', async () => {
  const calls = show(detail(), { [`DELETE /api/imports/${ID}`]: null })
  await userEvent.click(await screen.findByRole('button', { name: 'Discard…' }))
  expect(screen.getByText(/42 transactions it added are removed/)).toBeInTheDocument()
  await userEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Discard' }))
  expect(await screen.findByText('list page')).toBeInTheDocument()
  expect(calls.some((c) => c.method === 'DELETE')).toBe(true)
})

it('discarded: offers to read the file again and links the original', async () => {
  show(detail({ status: 'discarded' }))
  expect(await screen.findByRole('button', { name: 'Read again' })).toBeInTheDocument()
  expect(screen.getByRole('link', { name: 'Download the original' })).toHaveAttribute(
    'href',
    `/api/imports/${ID}/file`,
  )
})

it('unbalanced card: balance fields show what is owed as positive numbers', async () => {
  show(
    detail(
      {
        status: 'unbalanced',
        problem: 'unbalanced',
        accountId: ids.card,
        openingCents: -50_000,
        closingCents: -84_212,
        linesCents: -36_212,
        diffCents: -2_000,
      },
      [line(1, -36_212)],
    ),
  )
  expect(await screen.findByLabelText(/Amount owed at the start/)).toHaveValue('500.00')
  expect(screen.getByLabelText(/Amount owed at the end/)).toHaveValue('842.12')
})

it('flip preview: a wrong pick leaves a remainder; a resolved flip clears the selection', async () => {
  const calls = show(unbalanced(), {
    [`POST /api/imports/${ID}/resolve`]: Response.json({}, { status: 202 }),
  })
  await userEvent.click(await screen.findByLabelText('Flip sign, line 1'))
  expect(screen.getByText(/it would be/)).toHaveTextContent('off by $100.00')
  await userEvent.click(screen.getByLabelText('Flip sign, line 3'))
  expect(screen.getByText(/it would be/)).toHaveTextContent('off by $240.00')
  await userEvent.click(screen.getByLabelText('Flip sign, line 1'))
  await userEvent.click(screen.getByLabelText('Flip sign, line 3'))
  await userEvent.click(screen.getByLabelText('Flip sign, line 2'))
  await userEvent.click(screen.getByRole('button', { name: /^Flip 1 and re-check/ }))
  await waitFor(() => expect(last(calls, `/api/imports/${ID}/resolve`)).toBeTruthy())
  await waitFor(() => expect(screen.queryByText('Sign flipped')).not.toBeInTheDocument())
})

it('failed parse error and currency say what to do', async () => {
  show(detail({ status: 'failed', problem: 'parse_error' }))
  expect(await screen.findByText('The file could not be read')).toBeInTheDocument()
  expect(screen.getByText(/ask an admin to download the redacted layout/)).toBeInTheDocument()
})

it('read again on a discarded import opens the new import', async () => {
  const NEW = '00000000-0000-4000-8000-0000000000c9'
  show(detail({ status: 'discarded' }), {
    [`POST /api/imports/${ID}/retry`]: Response.json(
      { ...base, id: NEW, status: 'queued' },
      { status: 202 },
    ),
    [`GET /api/imports/${NEW}`]: detail({ id: NEW, status: 'queued' }),
  })
  await userEvent.click(await screen.findByRole('button', { name: 'Read again' }))
  expect(await screen.findByText('Reading your statement')).toBeInTheDocument()
})
