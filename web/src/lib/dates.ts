/**
 * Dates from the API are calendar dates ("2026-11-03") and months are "2026-11".
 * They are never turned into local-time instants, so a time zone cannot shift them.
 */
const MONTHS_LONG = [
  'January',
  'February',
  'March',
  'April',
  'May',
  'June',
  'July',
  'August',
  'September',
  'October',
  'November',
  'December',
]
const WEEKDAYS = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday']

export type Ymd = { y: number; m: number; d: number }

export function parseDate(date: string): Ymd {
  const [y, m, d] = date.split('-').map(Number)
  if (!y || !m || !d) throw new Error(`not a calendar date: ${date}`)
  return { y, m, d }
}

export function parseMonth(month: string): { y: number; m: number } {
  const [y, m] = month.split('-').map(Number)
  if (!y || !m || m > 12) throw new Error(`not a month: ${month}`)
  return { y, m }
}

const pad = (n: number) => String(n).padStart(2, '0')

export const monthOf = (date: string) => date.slice(0, 7)

/** Today's calendar date in the viewer's own time zone. */
export function today(now = new Date()): string {
  return `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`
}

export function monthName(month: string, style: 'long' | 'short' = 'long'): string {
  const { m } = parseMonth(month)
  const name = MONTHS_LONG[m - 1] as string
  return style === 'long' ? name : name.slice(0, 3)
}

/** "November 2026", or "Nov 2026" when short. */
export function monthLabel(month: string, style: 'long' | 'short' = 'long'): string {
  return `${monthName(month, style)} ${parseMonth(month).y}`
}

export function addMonths(month: string, delta: number): string {
  const { y, m } = parseMonth(month)
  const idx = y * 12 + (m - 1) + delta
  return `${Math.floor(idx / 12)}-${pad((idx % 12) + 1)}`
}

export function daysInMonth(month: string): number {
  const { y, m } = parseMonth(month)
  return new Date(Date.UTC(y, m, 0)).getUTCDate()
}

export function weekday(date: string): string {
  const { y, m, d } = parseDate(date)
  return WEEKDAYS[new Date(Date.UTC(y, m - 1, d)).getUTCDay()] as string
}

/** "Nov 3", with the year when it is not `ref`'s year. */
export function shortDate(date: string, ref?: string): string {
  const { y, m, d } = parseDate(date)
  const base = `${monthName(`${y}-${pad(m)}`, 'short')} ${d}`
  return ref && parseDate(ref).y !== y ? `${base}, ${y}` : base
}

/** Heading above a day's transactions: "Today", "Yesterday", else "Tuesday, Nov 3". */
export function dayHeading(date: string, now = today()): string {
  if (date === now) return 'Today'
  if (date === addDays(now, -1)) return 'Yesterday'
  return `${weekday(date)}, ${shortDate(date, now)}`
}

export function addDays(date: string, delta: number): string {
  const { y, m, d } = parseDate(date)
  const t = new Date(Date.UTC(y, m - 1, d + delta))
  return `${t.getUTCFullYear()}-${pad(t.getUTCMonth() + 1)}-${pad(t.getUTCDate())}`
}

/** Whole days from a to b (b later is positive). */
export function daysBetween(a: string, b: string): number {
  const f = (s: string) => {
    const { y, m, d } = parseDate(s)
    return Date.UTC(y, m - 1, d)
  }
  return Math.round((f(b) - f(a)) / 86_400_000)
}
