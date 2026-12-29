/** Pure helpers for the Trends charts: scales, ticks, and the numbers the headings quote. */
import type { components } from '../../api/schema'
import { monthName, parseMonth } from '../../lib/dates'

export type Trends = components['schemas']['Trends']
export type TrendMonth = Trends['months'][number]

/** Round `v` up to 1, 2 or 5 × a power of ten. */
function niceStep(raw: number): number {
  if (!(raw > 0)) return 1
  const p = 10 ** Math.floor(Math.log10(raw))
  const f = raw / p
  return (f <= 1 ? 1 : f <= 2 ? 2 : f <= 5 ? 5 : 10) * p
}

/** Axis ticks (in cents) covering [lo, hi], zero included when the range crosses it. */
export function niceTicks(
  lo: number,
  hi: number,
  count = 4,
): { ticks: number[]; min: number; max: number } {
  if (!(hi > lo)) hi = lo + 10_000
  const step = niceStep((hi - lo) / count)
  const min = Math.floor(lo / step) * step
  const max = Math.ceil(hi / step) * step
  const ticks: number[] = []
  for (let v = min; v <= max + step / 2; v += step) ticks.push(Math.round(v))
  return { ticks, min, max }
}

/** "$4k", "$450", "−$2k" */
export function axisLabel(cents: number): string {
  const d = Math.abs(cents) / 100
  const s = d >= 1000 ? `$${+(d / 1000).toFixed(1)}k` : `$${Math.round(d)}`
  return cents < 0 ? `\u2212${s}` : s
}

/** "Nov", or "Nov 2026" with `year`. */
export function monthTick(month: string, year = false): string {
  return year ? `${monthName(month, 'short')} ${parseMonth(month).y}` : monthName(month, 'short')
}

/**
 * Which x-axis labels to draw for columns `slot` pixels wide: every one when they fit, every
 * second one when they are tight. The year goes on the first label and on each January, but
 * only when there is room for it.
 */
export function axisLabels(months: string[], slot: number): { index: number; text: string }[] {
  const every = slot >= 30 ? 1 : 2
  const year = slot >= 56
  return months.flatMap((m, index) =>
    index % every === 0
      ? [{ index, text: monthTick(m, year && (index === 0 || parseMonth(m).m === 1)) }]
      : [],
  )
}

/** "Dec 2025 to Nov 2026" */
export const rangeLabel = (months: string[]) =>
  months.length
    ? `${monthName(months[0] as string, 'short')} ${parseMonth(months[0] as string).y} to ${monthName(months[months.length - 1] as string, 'short')} ${parseMonth(months[months.length - 1] as string).y}`
    : ''

/** The steady part of a month's in or out: what is left after one-offs. */
export const steadyPart = (total: number, oneOff: number) => total - oneOff

/**
 * How the room between steady income and steady spending moved: the gap in the first month
 * where both are known, the gap in the last, and the change. Undefined with fewer than two.
 */
export function steadyGap(months: TrendMonth[]) {
  const gaps = months
    .map((m, i) =>
      m.steadyInCents !== undefined && m.steadyOutCents !== undefined
        ? { i, month: m.month, gap: m.steadyInCents - m.steadyOutCents }
        : undefined,
    )
    .filter((g): g is { i: number; month: string; gap: number } => !!g)
  const first = gaps[0]
  const last = gaps[gaps.length - 1]
  if (!first || !last || first === last) return undefined
  return { since: first.month, first: first.gap, last: last.gap, change: last.gap - first.gap }
}

/** Runs of consecutive indexes where `has` holds; used to break lines at missing months. */
export function runs(n: number, has: (i: number) => boolean): number[][] {
  const out: number[][] = []
  let cur: number[] = []
  for (let i = 0; i < n; i++) {
    if (has(i)) cur.push(i)
    else if (cur.length) {
      out.push(cur)
      cur = []
    }
  }
  if (cur.length) out.push(cur)
  return out
}

/** Categories as monthly series, biggest total first; series shorter than the window are padded with 0 at the front. */
export function categorySeries(t: Trends) {
  const n = t.months.length
  return t.categories
    .map((c) => ({
      categoryId: c.categoryId,
      cents: [...Array(Math.max(0, n - c.cents.length)).fill(0), ...c.cents.slice(-n)] as number[],
      usualCents: c.usualCents,
    }))
    .sort((a, b) => sum(b.cents) - sum(a.cents))
}

const sum = (a: number[]) => a.reduce((s, v) => s + v, 0)

/** Whole-percent share of income kept over these months; undefined when there was no income. */
export function keptShare(months: TrendMonth[]): number | undefined {
  const inn = months.reduce((a, m) => a + m.inCents, 0)
  if (inn <= 0) return undefined
  const kept = months.reduce((a, m) => a + m.keptCents, 0)
  return Math.max(0, Math.round((kept / inn) * 100))
}
