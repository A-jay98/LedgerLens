import type { CsvProfile } from '../../api/hooks/accounts'
import { formatMoney } from '../../lib/money'

/** What a column holds. "ignore" is the default for anything not needed. */
export type Role =
  | 'ignore'
  | 'date'
  | 'description'
  | 'amount'
  | 'debit'
  | 'credit'
  | 'balance'
  | 'card'
  | 'currency'

export const ROLE_LABEL: Record<Role, string> = {
  ignore: 'Not needed',
  date: 'Date',
  description: 'Description',
  amount: 'Amount (one column)',
  debit: 'Money out (debit)',
  credit: 'Money in (credit)',
  balance: 'Balance after the transaction',
  card: 'Card or cardholder',
  currency: 'Currency',
}

/** Role order in the picker: the three that are always needed first. */
export const ROLES: Role[] = [
  'ignore',
  'date',
  'description',
  'amount',
  'debit',
  'credit',
  'balance',
  'card',
  'currency',
]

/** The date layouts the server reads (Go layouts, as stored on the account). Mirrors csvfile.Layouts. */
export const LAYOUTS = [
  { go: '2006-1-2', label: 'YYYY-MM-DD' },
  { go: '2/1/2006', label: 'DD/MM/YYYY' },
  { go: '1/2/2006', label: 'MM/DD/YYYY' },
  { go: '2006/1/2', label: 'YYYY/MM/DD' },
  { go: '2-1-2006', label: 'DD-MM-YYYY' },
  { go: '1-2-2006', label: 'MM-DD-YYYY' },
  { go: '2.1.2006', label: 'DD.MM.YYYY' },
  { go: '2/1/06', label: 'DD/MM/YY' },
  { go: '1/2/06', label: 'MM/DD/YY' },
  { go: '2-Jan-2006', label: 'DD-Mon-YYYY' },
  { go: '2 Jan 2006', label: 'DD Mon YYYY' },
  { go: 'Jan 2, 2006', label: 'Mon DD, YYYY' },
  { go: '20060102', label: 'YYYYMMDD' },
] as const

const MON = ['jan', 'feb', 'mar', 'apr', 'may', 'jun', 'jul', 'aug', 'sep', 'oct', 'nov', 'dec']

type Field = 'y' | 'y2' | 'm' | 'd' | 'mon'
const compiled = new Map<string, { re: RegExp; fields: Field[] }>()

function compile(layout: string) {
  let c = compiled.get(layout)
  if (c) return c
  const fields: Field[] = []
  let src = ''
  if (layout === '20060102') {
    src = '(\\d{4})(\\d{2})(\\d{2})'
    fields.push('y', 'm', 'd')
  } else {
    for (let i = 0; i < layout.length; ) {
      const rest = layout.slice(i)
      if (rest.startsWith('2006')) {
        src += '(\\d{4})'
        fields.push('y')
        i += 4
      } else if (rest.startsWith('Jan')) {
        src += '([A-Za-z]{3})'
        fields.push('mon')
        i += 3
      } else if (rest.startsWith('06')) {
        src += '(\\d{2})'
        fields.push('y2')
        i += 2
      } else if (rest.startsWith('1')) {
        src += '(\\d{1,2})'
        fields.push('m')
        i += 1
      } else if (rest.startsWith('2')) {
        src += '(\\d{1,2})'
        fields.push('d')
        i += 1
      } else {
        src += (layout[i] as string).replace(/[.*+?^${}()|[\]\\/]/g, '\\$&')
        i += 1
      }
    }
  }
  c = { re: new RegExp(`^${src}$`), fields }
  compiled.set(layout, c)
  return c
}

/** Reads a date with a Go layout, ignoring a time of day. Returns "2026-10-05" or undefined. */
export function readDate(layout: string, text: string): string | undefined {
  const s = text.trim()
  const tryOne = (v: string) => {
    const { re, fields } = compile(layout)
    const m = re.exec(v)
    if (!m) return undefined
    let y = 0
    let mo = 0
    let d = 0
    for (const [i, f] of fields.entries()) {
      const g = m[i + 1] as string
      if (f === 'y') y = Number(g)
      else if (f === 'y2') y = Number(g) < 69 ? 2000 + Number(g) : 1900 + Number(g)
      else if (f === 'm') mo = Number(g)
      else if (f === 'd') d = Number(g)
      else mo = MON.indexOf(g.toLowerCase()) + 1
    }
    const dt = new Date(Date.UTC(y, mo - 1, d))
    if (
      y < 1970 ||
      y > 2100 ||
      mo < 1 ||
      mo > 12 ||
      dt.getUTCMonth() !== mo - 1 ||
      dt.getUTCDate() !== d
    )
      return undefined
    return `${y}-${String(mo).padStart(2, '0')}-${String(d).padStart(2, '0')}`
  }
  const whole = tryOne(s)
  if (whole) return whole
  const i = s.search(/[ T]/)
  return i > 0 && s.slice(i).includes(':') ? tryOne(s.slice(0, i)) : undefined
}

/** The layouts that read every non-blank sample. */
export function layoutsFor(samples: string[]): string[] {
  const filled = samples.filter((s) => s.trim() !== '')
  if (filled.length === 0) return []
  return LAYOUTS.filter((l) => filled.every((s) => readDate(l.go, s) !== undefined)).map(
    (l) => l.go,
  )
}

/** Reads a money cell as the server does: $1,234.56, (12.30), 12.30-, 12,30. Cents or undefined. */
export function readCents(text: string): number | undefined {
  let s = text.trim()
  if (!s) return undefined
  let neg = false
  s = s.replace(/^\$/, '').trim()
  if (s.startsWith('(') && s.endsWith(')')) {
    neg = true
    s = s.slice(1, -1).trim()
  }
  if (s.endsWith('-')) {
    neg = !neg
    s = s.slice(0, -1).trim()
  }
  if (/^[-\u2212\u2013]/.test(s)) {
    neg = !neg
    s = s.slice(1).trim()
  }
  s = s
    .replace(/^\+/, '')
    .replace(/^\$/, '')
    .replace(/[\s\u00a0]/g, '')
  const dot = s.lastIndexOf('.')
  const comma = s.lastIndexOf(',')
  if (
    dot < 0 &&
    (s.match(/,/g)?.length ?? 0) === 1 &&
    s.length - comma - 1 >= 1 &&
    s.length - comma - 1 <= 2
  )
    s = s.replace(',', '.')
  s = s.replace(/,/g, '')
  const m = /^(\d{0,14})(?:\.(\d*))?$/.exec(s)
  if (!m || (!m[1] && !m[2])) return undefined
  const frac = m[2] ?? ''
  if (frac.length > 2 && /[1-9]/.test(frac.slice(2))) return undefined
  const v = Number(m[1] || '0') * 100 + Number(`${frac}00`.slice(0, 2))
  return neg ? -v : v
}

export type FormState = {
  roles: Role[]
  hasHeader: boolean
  dateFormat: string
  /** Money spent is a positive number in the amount column. */
  spendPositive: boolean
}

/** Roles per column from a saved or guessed profile. */
export function rolesFromProfile(p: CsvProfile, columns: number): Role[] {
  const roles: Role[] = Array.from({ length: columns }, () => 'ignore')
  const put = (i: number | undefined, r: Role) => {
    if (i !== undefined && i >= 0 && i < columns) roles[i] = r
  }
  put(p.dateColumn, 'date')
  put(p.descriptionColumn, 'description')
  put(p.amountColumn, 'amount')
  put(p.debitColumn, 'debit')
  put(p.creditColumn, 'credit')
  put(p.balanceColumn, 'balance')
  put(p.cardColumn, 'card')
  put(p.currencyColumn, 'currency')
  return roles
}

/** Gives a column a role, taking it from any other column that had it. */
export function assign(roles: Role[], column: number, role: Role): Role[] {
  const exclusive: Role[] =
    role === 'amount'
      ? ['debit', 'credit']
      : role === 'debit' || role === 'credit'
        ? ['amount']
        : []
  return roles.map((r, i) => {
    if (i === column) return role
    if (role !== 'ignore' && (r === role || exclusive.includes(r))) return 'ignore'
    return r
  })
}

export type Built = { profile?: CsvProfile; missing: string[] }

/** The profile to save, or what is still needed. */
export function buildProfile(s: FormState): Built {
  const col = (r: Role) => {
    const i = s.roles.indexOf(r)
    return i < 0 ? undefined : i
  }
  const missing: string[] = []
  const date = col('date')
  const description = col('description')
  const amount = col('amount')
  const debit = col('debit')
  const credit = col('credit')
  if (date === undefined) missing.push('a Date column')
  if (description === undefined) missing.push('a Description column')
  if (amount === undefined && (debit === undefined || credit === undefined))
    missing.push(
      debit === undefined && credit === undefined
        ? 'an Amount column, or both Money out and Money in'
        : 'both Money out and Money in',
    )
  if (!s.dateFormat) missing.push('the date format')
  if (missing.length > 0 || date === undefined || description === undefined) return { missing }
  const profile: CsvProfile = {
    hasHeader: s.hasHeader,
    dateColumn: date,
    descriptionColumn: description,
    dateFormat: s.dateFormat,
  }
  if (amount !== undefined) {
    profile.amountColumn = amount
    if (s.spendPositive) profile.invertAmount = true
  } else {
    profile.debitColumn = debit
    profile.creditColumn = credit
  }
  for (const [key, role] of [
    ['balanceColumn', 'balance'],
    ['cardColumn', 'card'],
    ['currencyColumn', 'currency'],
  ] as const) {
    const c = col(role)
    if (c !== undefined) profile[key] = c
  }
  return { profile, missing }
}

export type ReadRow = { date?: string; description: string; cents?: number }

/** How the app would read one preview row with this profile; mirrors the server's reading. */
export function readRow(p: CsvProfile, row: string[]): ReadRow {
  const cell = (i: number | undefined) => (i === undefined ? '' : (row[i] ?? ''))
  const out: ReadRow = {
    date: readDate(p.dateFormat, cell(p.dateColumn)),
    description: cell(p.descriptionColumn).trim(),
  }
  if (p.amountColumn !== undefined) {
    const v = readCents(cell(p.amountColumn))
    if (v !== undefined) out.cents = p.invertAmount ? -v : v
  } else {
    const o = readCents(cell(p.debitColumn))
    const i = readCents(cell(p.creditColumn))
    // A filled cell that is not a number makes the row unreadable, as on the server.
    const bad = (i: number | undefined, v: number | undefined) =>
      cell(i).trim() !== '' && v === undefined
    if (!bad(p.debitColumn, o) && !bad(p.creditColumn, i) && (o !== undefined || i !== undefined))
      out.cents = Math.abs(i ?? 0) - Math.abs(o ?? 0)
  }
  return out
}

/** "Money out" and "money in" words for the check table, never colour alone. */
export const centsText = (c: number) => `${formatMoney(c)} ${c < 0 ? 'out' : 'in'}`
