import { addMonths } from '../../lib/dates'

/**
 * `history` is the API's up-to-7 calendar months, oldest first, this month last, with 0
 * filled in for months that have no data at all. A month the ledger knows nothing about
 * is not a real zero, so it becomes `null` here and charts leave a gap.
 */
export function historyPoints(
  history: number[],
  month: string,
  knownMonths: readonly string[],
): (number | null)[] {
  const known = new Set(knownMonths)
  return history.map((v, i) => (known.has(addMonths(month, i - (history.length - 1))) ? v : null))
}

/** Points that are real, i.e. how much history there is to compare with. */
export const realCount = (pts: (number | null)[]) => pts.filter((p) => p !== null).length
