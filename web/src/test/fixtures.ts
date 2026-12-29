/**
 * Made-up data for screen tests and screenshots. Typed against the API schema, so a
 * contract change breaks the fixtures at compile time. Nothing here comes from a real statement.
 */
import type { components } from '../api/schema'

type S = components['schemas']

const id = (n: number) => `00000000-0000-7000-8000-${String(n).padStart(12, '0')}`

export const ids = {
  household: id(1),
  userA: id(10),
  userB: id(11),
  personA: id(20),
  personB: id(21),
  chequing: id(30),
  card: id(31),
  cardTwo: id(32),
  food: id(40),
  groceries: id(41),
  dining: id(42),
  home: id(43),
  rent: id(44),
  transport: id(45),
  gas: id(46),
  shopping: id(47),
  income: id(48),
  salary: id(49),
}

export const ME: S['Me'] = {
  id: ids.userA,
  displayName: 'Sam Rivera',
  email: 'sam@example.test',
  isAdmin: false,
  theme: 'system',
  onboarding: 'none',
  household: { id: ids.household, name: 'Rivera household', role: 'owner' },
  person: { id: ids.personA, displayName: 'Sam Rivera' },
}

export const PERSONS: S['Person'][] = [
  {
    id: ids.personA,
    displayName: 'Sam Rivera',
    hasLogin: true,
    accounts: 2,
    transactions: 14,
    rules: 0,
  },
  {
    id: ids.personB,
    displayName: 'Jo Kim',
    hasLogin: true,
    accounts: 1,
    transactions: 6,
    rules: 0,
  },
]

export const ACCOUNTS: S['Account'][] = [
  {
    id: ids.chequing,
    archived: false,
    defaultShared: false,
    name: 'Everyday chequing',
    institution: 'Example Bank',
    kind: 'chequing',
    last4: '1234',
    balanceCents: 321_045,
    balanceOn: '2026-11-30',
    holders: [{ personId: ids.personA, role: 'primary' }],
  },
  {
    id: ids.card,
    archived: false,
    defaultShared: false,
    name: 'Example Rewards Card',
    institution: 'Example Card Co',
    kind: 'credit',
    last4: '9876',
    balanceCents: -84_212,
    balanceOn: '2026-11-30',
    holders: [
      {
        personId: ids.personA,
        role: 'primary',
        cardLast4: '9876',
        statementName: 'CARDMEMBER ONE',
      },
      {
        personId: ids.personB,
        role: 'authorized',
        cardLast4: '5432',
        statementName: 'CARDMEMBER TWO',
      },
    ],
  },
  {
    id: ids.cardTwo,
    archived: false,
    defaultShared: false,
    name: 'Second card',
    institution: 'Example Bank',
    kind: 'credit',
    last4: '4455',
    holders: [{ personId: ids.personB, role: 'primary' }],
  },
]

const cat = (
  idv: string,
  name: string,
  colorSlot: number,
  icon: string,
  sort: number,
  parentId?: string,
  kind: S['CategoryKind'] = 'spend',
): S['Category'] => ({ id: idv, name, colorSlot, icon, sort, parentId, kind, archived: false })

/** Flat, as the API returns it. */
export const CATEGORIES: S['Category'][] = [
  cat(ids.home, 'Home', 1, 'home', 1),
  cat(ids.rent, 'Rent', 1, 'home', 1, ids.home),
  cat(ids.food, 'Food', 2, 'food', 2),
  cat(ids.groceries, 'Groceries', 2, 'food', 1, ids.food),
  cat(ids.dining, 'Dining out', 2, 'food', 2, ids.food),
  cat(ids.transport, 'Transport', 3, 'car', 3),
  cat(ids.gas, 'Gas', 3, 'car', 1, ids.transport),
  cat(ids.shopping, 'Shopping', 4, 'bag', 4),
  cat(ids.income, 'Money in', 0, 'dollar', 9, undefined, 'income'),
  cat(ids.salary, 'Salary', 0, 'dollar', 1, ids.income, 'income'),
]

let n = 100
const txn = (
  over: Partial<S['Txn']> & Pick<S['Txn'], 'postedOn' | 'amountCents' | 'merchant'>,
): S['Txn'] => ({
  id: id(n++),
  accountId: ids.card,
  description: over.merchant.toUpperCase(),
  merchantId: id(n++),
  kind: over.amountCents > 0 ? 'income' : 'spend',
  note: '',
  shared: false,
  splits: [],
  links: [],
  ...over,
})

export const TRANSACTIONS: S['Txn'][] = [
  txn({
    postedOn: '2026-11-28',
    amountCents: -8_412,
    merchant: 'Corner Grocer',
    categoryId: ids.groceries,
    categorySource: 'rule',
    personId: ids.personA,
    personSource: 'cardholder',
  }),
  txn({
    postedOn: '2026-11-27',
    amountCents: -4_650,
    merchant: 'Example Bistro',
    categoryId: ids.dining,
    categorySource: 'user',
    personId: ids.personB,
    personSource: 'cardholder',
  }),
  txn({
    postedOn: '2026-11-26',
    amountCents: -3_975,
    merchant: 'Northside Fuel',
    accountId: ids.cardTwo,
    review: 'new_merchant',
    suggestedCategoryId: ids.gas,
    suggestedConfidence: 0.86,
    personId: ids.personB,
    personSource: 'primary',
  }),
  txn({
    postedOn: '2026-11-25',
    amountCents: 460_000,
    merchant: 'Acme Payroll',
    accountId: ids.chequing,
    kind: 'income',
    categoryId: ids.salary,
    categorySource: 'rule',
    personId: ids.personA,
    personSource: 'rule',
  }),
  txn({
    postedOn: '2026-11-25',
    amountCents: -1_899,
    merchant: 'Mystery Shop 4417',
    review: 'unsure',
    personId: ids.personA,
    personSource: 'cardholder',
  }),
]

export const TXN_PAGE: S['TxnPage'] = {
  transactions: TRANSACTIONS,
  count: TRANSACTIONS.length,
  sumCents: TRANSACTIONS.reduce((s, t) => s + t.amountCents, 0),
}

export const MONTHS: S['Months'] = {
  default: '2026-11',
  months: [
    { month: '2026-09', complete: true, missingAccountIds: [] },
    { month: '2026-10', complete: true, missingAccountIds: [] },
    {
      month: '2026-11',
      complete: false,
      missingAccountIds: [ids.cardTwo],
      coveredThrough: '2026-11-28',
    },
  ],
}

export const STATEMENTS: S['StatementStatus'][] = [
  { accountId: ids.chequing, state: 'current', lastPeriodEnd: '2026-11-30' },
  { accountId: ids.card, state: 'due', expectedOn: '2026-12-02', lastPeriodEnd: '2026-10-31' },
  { accountId: ids.cardTwo, state: 'unknown' },
]

export const IMPORTS: S['Import'][] = [
  {
    id: id(60),
    fileName: 'statement-2026-10.pdf',
    sha256: 'a'.repeat(64),
    via: 'web',
    status: 'committed',
    detail: '',
    accountId: ids.card,
    parserId: 'example',
    ocrUsed: false,
    periodStart: '2026-10-01',
    periodEnd: '2026-10-31',
    openingCents: -50_000,
    closingCents: -84_212,
    linesCents: -34_212,
    diffCents: 0,
    balanceSource: 'statement',
    gap: false,
    lineCount: 42,
    newCount: 42,
    reviewCount: 3,
    createdAt: '2026-11-02T14:00:00Z',
    committedAt: '2026-11-02T14:00:05Z',
  },
]

export const HOME: S['HomeSummary'] = {
  month: '2026-11',
  complete: false,
  in: { cents: 851_800, usualCents: 826_800, history: [826_800, 826_800, 851_800] },
  out: { cents: -412_300, usualCents: -560_000, history: [-540_000, -580_000, -412_300] },
  kept: { cents: 439_500, usualCents: 266_800, history: [286_800, 246_800, 439_500] },
  pace: {
    day: 28,
    daysInMonth: 30,
    spentCents: 412_300,
    usualByDayCents: 520_000,
    usualMonthCents: 560_000,
    projectedCents: 441_750,
  },
  categories: [
    { categoryId: ids.home, cents: 240_000, usualCents: 245_000 },
    { categoryId: ids.food, cents: 99_800, usualCents: 118_000 },
    { categoryId: ids.transport, cents: 31_500, usualCents: 45_000 },
    { cents: 6_400 },
  ],
  upcoming: [{ seriesId: id(70), name: 'Example Streaming', on: '2026-12-02', cents: -2_099 }],
  wins: [{ categoryId: ids.food, savedCents: 18_200, reason: 'under_usual' }],
  underUsualStreak: 2,
  needsYou: { review: 2, autoFiled: 0, heldImports: 0, dueStatements: 1, missedBills: 0 },
  inFocus: { spentCents: 0, uncertainCents: 0, autoCents: 0 },
}
