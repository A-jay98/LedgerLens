import { addMonths } from '../../lib/dates'

/**
 * `history` is the API's up-to-7 calendar months, oldest first, this month last, with 0
 * filled in for months that have no data at all. A month the ledger knows nothing about
 * is not a real zero, so it becomes `null` here and charts leave a gap.
 */
export function historyPoints(
  history: number[],
  month: string,
  months: readonly { month: string; complete: boolean }[],
): (number | null)[] {
  // Unknown months are not zeros, and a month still filling in would read as a false drop.
  const usable = new Set(months.filter((m) => m.complete).map((m) => m.month))
  return history.map((v, i) => (usable.has(addMonths(month, i - (history.length - 1))) ? v : null))
}

/** Points that are real, i.e. how much history there is to compare with. */
export const realCount = (pts: (number | null)[]) => pts.filter((p) => p !== null).length
