import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import type { ImportDetail } from '../../api/hooks/imports'
import { ACCOUNTS, IMPORTS, ids } from '../../test/fixtures'
import { mockApi, renderWithProviders } from '../../test/mockApi'
import { CsvMapping } from './CsvMapping'
import {
  assign,
  buildProfile,
  layoutsFor,
  readCents,
  readDate,
  rolesFromProfile,
} from './csvMapping'

afterEach(() => vi.unstubAllGlobals())

const imp = IMPORTS[0] as NonNullable<(typeof IMPORTS)[number]>
const ID = imp.id

type Csv = NonNullable<ImportDetail['csv']>
const make = (over: Partial<Csv> = {}, importOver: Record<string, unknown> = {}): ImportDetail => ({
  import: {
    ...imp,
    status: 'needs_input',
    problem: 'unknown_layout',
    fileName: 'x.csv',
    ...importOver,
  },
  lines: [],
  suspects: [],
  csv: {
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
    ...over,
  },
})

async function show(detail: ImportDetail) {
  const calls = mockApi({
    [`POST /api/imports/${ID}/resolve`]: Response.json({}, { status: 202 }),
  })
  renderWithProviders(<CsvMapping detail={detail} />)
  await screen.findByRole('heading', { name: 'Map the columns' })
  return calls
}
const sent = (calls: ReturnType<typeof mockApi>) =>
  calls.filter((c) => c.path === `/api/imports/${ID}/resolve`).at(-1)?.body

it('pre-fills from the guess and saves the mapping', async () => {
  const calls = await show(make())
  expect(screen.getByRole('combobox', { name: 'Date holds' })).toHaveValue('date')
  expect(screen.getByRole('combobox', { name: 'Amount holds' })).toHaveValue('amount')
  // The check shows how the rows will be read, with words as well as signs.
  expect(await screen.findByText('$4.50 out')).toBeInTheDocument()
  expect(screen.getByText('+$1,200.00 in')).toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: 'Save mapping and read the file' }))
  await waitFor(() =>
    expect(sent(calls)).toEqual({
      csvProfile: {
        hasHeader: true,
        dateColumn: 0,
        descriptionColumn: 1,
        amountColumn: 2,
        dateFormat: '2006-1-2',
      },
    }),
  )
})

it('an ambiguous day and month is asked about, never guessed', async () => {
  const calls = await show(
    make({
      rows: [
        ['Date', 'Description', 'Amount'],
        ['03/04/2026', 'A', '-1.00'],
        ['05/06/2026', 'B', '-2.00'],
      ],
      guess: {
        hasHeader: true,
        dateColumn: 0,
        descriptionColumn: 1,
        amountColumn: 2,
        dateFormat: '',
      },
      dateFormats: ['2/1/2006', '1/2/2006'],
    }),
  )
  expect(screen.getByText(/can be read two ways/)).toBeInTheDocument()
  expect(screen.getByLabelText(/Apr 3, 2026 · day first/)).not.toBeChecked()
  expect(screen.getByLabelText(/Mar 4, 2026 · month first/)).not.toBeChecked()
  const save = screen.getByRole('button', { name: 'Save mapping and read the file' })
  expect(save).toBeDisabled()
  expect(screen.getByText(/Still needed: the date format/)).toBeInTheDocument()
  await userEvent.click(screen.getByLabelText(/Apr 3, 2026 · day first/))
  expect(save).toBeEnabled()
  await userEvent.click(save)
  await waitFor(() =>
    expect((sent(calls) as { csvProfile: { dateFormat: string } }).csvProfile.dateFormat).toBe(
      '2/1/2006',
    ),
  )
})

it('positive spending: the sign question flips the check and is sent', async () => {
  const calls = await show(
    make({
      rows: [
        ['Date', 'Description', 'Amount'],
        ['2026-10-05', 'COFFEE', '4.50'],
        ['2026-10-06', 'REFUND', '-2.00'],
      ],
    }),
  )
  await userEvent.click(screen.getByLabelText(/As a positive number/))
  expect(screen.getByText('$4.50 out')).toBeInTheDocument()
  expect(screen.getByText('+$2.00 in')).toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: 'Save mapping and read the file' }))
  await waitFor(() =>
    expect(
      (sent(calls) as { csvProfile: { invertAmount?: boolean } }).csvProfile.invertAmount,
    ).toBe(true),
  )
})

it('money out and money in columns replace the amount column', async () => {
  const calls = await show(
    make({
      columns: 4,
      rows: [
        ['Date', 'Description', 'Withdrawals', 'Deposits'],
        ['2026-10-05', 'COFFEE', '4.50', ''],
        ['2026-10-06', 'PAYROLL', '', '100.00'],
      ],
      guess: {
        hasHeader: true,
        dateColumn: 0,
        descriptionColumn: 1,
        debitColumn: 2,
        creditColumn: 3,
        dateFormat: '2006-1-2',
      },
    }),
  )
  expect(screen.queryByText(/How does this file show money you spent/)).not.toBeInTheDocument()
  expect(screen.getByText('$4.50 out')).toBeInTheDocument()
  expect(screen.getByText('+$100.00 in')).toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: 'Save mapping and read the file' }))
  await waitFor(() =>
    expect(sent(calls)).toEqual({
      csvProfile: {
        hasHeader: true,
        dateColumn: 0,
        descriptionColumn: 1,
        debitColumn: 2,
        creditColumn: 3,
        dateFormat: '2006-1-2',
      },
    }),
  )
})

it('a role moves between columns instead of doubling, and a missing role blocks saving', async () => {
  await show(make())
  const amount = screen.getByRole('combobox', { name: 'Amount holds' })
  await userEvent.selectOptions(amount, 'ignore')
  expect(screen.getByText(/Still needed: an Amount column/)).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Save mapping and read the file' })).toBeDisabled()
  await userEvent.selectOptions(
    screen.getByRole('combobox', { name: 'Description holds' }),
    'amount',
  )
  expect(screen.getByRole('combobox', { name: 'Description holds' })).toHaveValue('amount')
  expect(screen.getByRole('combobox', { name: 'Amount holds' })).toHaveValue('ignore')
})

it('a first-time preset is flagged as "check these"', async () => {
  await show(make({ preset: 'date, description, debit, credit, card' }))
  expect(screen.getByText('Check these.')).toBeInTheDocument()
})

it('without an account, asks which one and sends it with the mapping', async () => {
  const calls = await show(make({}, { accountId: undefined }))
  const save = screen.getByRole('button', { name: 'Save mapping and read the file' })
  expect(save).toBeDisabled()
  await userEvent.selectOptions(
    await screen.findByLabelText(/Which account is this file from/),
    ids.card,
  )
  await userEvent.click(save)
  await waitFor(() => expect((sent(calls) as { accountId: string }).accountId).toBe(ids.card))
})

it('cells that do not read are marked, not hidden', async () => {
  await show(
    make({
      rows: [
        ['Date', 'Description', 'Amount'],
        ['2026-10-05', 'COFFEE', 'n/a'],
      ],
    }),
  )
  const check = screen.getByRole('region', { name: /Check: how the first rows/ })
  expect(within(check).getAllByText('?').length).toBe(1)
  expect(screen.getByRole('button', { name: 'Save mapping and read the file' })).toBeDisabled()
})

it('shows the server error when saving fails', async () => {
  mockApi({
    [`POST /api/imports/${ID}/resolve`]: Response.json(
      {
        type: 'about:blank',
        title: 'Bad',
        status: 400,
        code: 'invalid_value',
        detail: 'Not usable.',
      },
      { status: 400 },
    ),
  })
  renderWithProviders(<CsvMapping detail={make()} />)
  await userEvent.click(
    await screen.findByRole('button', { name: 'Save mapping and read the file' }),
  )
  expect(await screen.findByRole('alert')).toBeInTheDocument()
})

it('uses the profile saved on the account over the guess', async () => {
  mockApi({
    'GET /api/accounts': {
      accounts: ACCOUNTS.map((a) =>
        a.id === ids.card
          ? {
              ...a,
              csvProfile: {
                hasHeader: true,
                dateColumn: 0,
                descriptionColumn: 2,
                amountColumn: 1,
                dateFormat: '2006-1-2',
              },
            }
          : a,
      ),
    },
  })
  renderWithProviders(<CsvMapping detail={make()} />)
  expect(await screen.findByRole('combobox', { name: 'Description holds' })).toHaveValue('amount')
})

it('reads money and dates like the server does', () => {
  expect(
    [
      '$1,234.56',
      '(12.30)',
      '12.30-',
      '-$5',
      '12,30',
      '1 234,56',
      '\u22127.00',
      '0.5',
      '3.100',
      'abc',
      '1.234',
      '',
    ].map(readCents),
  ).toEqual([
    123456,
    -1230,
    -1230,
    -500,
    1230,
    123456,
    -700,
    50,
    310,
    undefined,
    undefined,
    undefined,
  ])
  expect(readDate('2/1/2006', '5/10/2026')).toBe('2026-10-05')
  expect(readDate('1/2/2006', '5/10/2026')).toBe('2026-05-10')
  expect(readDate('2006-1-2', '2026-10-05 14:22:00')).toBe('2026-10-05')
  expect(readDate('2-Jan-2006', '5-Oct-2026')).toBe('2026-10-05')
  expect(readDate('2/1/06', '05/10/26')).toBe('2026-10-05')
  expect(readDate('20060102', '20261005')).toBe('2026-10-05')
  expect(readDate('1/2/2006', '31/10/2026')).toBeUndefined()
  expect(layoutsFor(['25/10/2026', '03/04/2026'])).toEqual(['2/1/2006'])
  expect(layoutsFor(['03/04/2026'])).toEqual(['2/1/2006', '1/2/2006'])
})

it('roles and profile round-trip', () => {
  const p = {
    hasHeader: false,
    dateColumn: 0,
    descriptionColumn: 1,
    debitColumn: 2,
    creditColumn: 3,
    cardColumn: 4,
    dateFormat: '2006-1-2',
  }
  const roles = rolesFromProfile(p, 5)
  expect(roles).toEqual(['date', 'description', 'debit', 'credit', 'card'])
  expect(
    buildProfile({ roles, hasHeader: false, dateFormat: '2006-1-2', spendPositive: false }).profile,
  ).toEqual(p)
  expect(assign(roles, 4, 'amount')).toEqual(['date', 'description', 'ignore', 'ignore', 'amount'])
})
