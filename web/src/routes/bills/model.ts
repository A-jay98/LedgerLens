import type { Bills, Recurring } from '../../api/hooks/insights'
import { daysBetween, parseDate } from '../../lib/dates'

/**
 * The API's `series` also holds ended, cancelled and dismissed series, and income. The
 * screen's lists and heads-up only use live ones; the totals come from the API, which counts
 * active series only.
 */
export const isLive = (s: Recurring) => s.status === 'active' && s.kind !== 'income'

export type Grouped = {
  fixed: Recurring[]
  subs: Recurring[]
  /** Cancelled or dismissed by the user, kept so a mistake can be undone. */
  setAside: Recurring[]
}

export function group(b: Bills): Grouped {
  const bills = b.series.filter((s) => s.kind !== 'income')
  return {
    fixed: bills.filter((s) => isLive(s) && s.kind === 'bill'),
    subs: bills.filter((s) => isLive(s) && s.kind === 'subscription'),
    setAside: bills.filter((s) => s.status === 'cancelled' || s.status === 'dismissed'),
  }
}

export type HeadsUp =
  | { type: 'reactivated'; s: Recurring }
  | { type: 'missed'; s: Recurring }
  | { type: 'price'; s: Recurring; cents: number }
  | { type: 'new'; s: Recurring }

/** Reactivated first (the user cancelled it), then missed, price moves, new. */
export function headsUp(g: Grouped): HeadsUp[] {
  const live = [...g.fixed, ...g.subs]
  const out: HeadsUp[] = []
  for (const s of live) if (s.reactivated) out.push({ type: 'reactivated', s })
  for (const s of live) if (s.missed && !s.reactivated) out.push({ type: 'missed', s })
  for (const s of live) if (s.changeCents) out.push({ type: 'price', s, cents: s.changeCents })
  for (const s of live) if (s.isNew && !s.reactivated) out.push({ type: 'new', s })
  return out
}

/** Share of steady income that is locked in; undefined when there is no income to compare to. */
export function lockedShare(b: Bills): number | undefined {
  const income = b.steadyIncomeCents ?? 0
  if (income <= 0) return undefined
  return (b.fixedMonthlyCents + b.subscriptionsMonthlyCents) / income
}

/** What one series costs over a year (yearly ones at face value). */
export const perYear = (s: Recurring) =>
  s.cadence === 'yearly' ? s.amountCents : s.monthlyCents * 12

export const CADENCE: Record<Recurring['cadence'], string> = {
  weekly: 'Weekly',
  biweekly: 'Every 2 weeks',
  monthly: 'Monthly',
  quarterly: 'Quarterly',
  yearly: 'Yearly',
}

export type Cell = { date: string; day: number; label: string; offset: number }

const pad = (n: number) => String(n).padStart(2, '0')

/**
 * Calendar cells from the Sunday on or before `from` through the last day of the 30-day
 * window, in whole weeks. `offset` is days from `from` (negative = earlier this week).
 */
export function calendarCells(from: string, days = 30): Cell[] {
  const { y, m, d } = parseDate(from)
  const dow = new Date(Date.UTC(y, m - 1, d)).getUTCDay()
  const weeks = Math.ceil((dow + days + 1) / 7)
  return Array.from({ length: weeks * 7 }, (_, i) => {
    const t = new Date(Date.UTC(y, m - 1, d - dow + i))
    const date = `${t.getUTCFullYear()}-${pad(t.getUTCMonth() + 1)}-${pad(t.getUTCDate())}`
    return { date, day: t.getUTCDate(), label: date, offset: daysBetween(from, date) }
  })
}

/** "N" for a name, for monograms: the first letter or digit. */
export const monogram = (name: string) =>
  (name.trim().match(/[\p{L}\p{N}]/u)?.[0] ?? '?').toUpperCase()
