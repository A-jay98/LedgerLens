import type { Receipt, ReceiptItem, ReceiptWrite } from '../../api/hooks/receipts'
import { parseMoney } from '../../lib/money'

/** Id of the line that stands for money no item accounts for. */
export const REST = 'rest'

/** What the person changed on a receipt, over what was read. Prices and amounts are as typed. */
export type Edits = {
  merchant?: string
  purchasedOn?: string
  total?: string
  tax?: string
  txnId?: string
  prices: Record<string, string>
  categories: Record<string, string>
}

export const noEdits: Edits = { prices: {}, categories: {} }

export type Line = {
  id: string
  name: string
  netCents: number
  taxCents: number
  categoryId?: string
  item?: ReceiptItem
}

/** The receipt with the edits on it, what is left to answer, and the body to save. */
export function draftOf(r: Receipt, e: Edits) {
  const total = e.total === undefined ? r.totalCents : (parseMoney(e.total) ?? 0)
  const tax = e.tax === undefined ? r.taxCents : (parseMoney(e.tax) ?? -1)
  const badPrice = (id: string) =>
    e.prices[id] !== undefined && parseMoney(e.prices[id] as string) === undefined
  const lines: Line[] = r.items.map((item) => ({
    id: item.id,
    name: item.name,
    netCents: parseMoney(e.prices[item.id] ?? '') ?? item.netCents,
    taxCents: item.taxCents,
    categoryId: e.categories[item.id] ?? item.categoryId,
    item,
  }))
  const restCents = total - tax - lines.reduce((s, l) => s + l.netCents, 0)
  if (restCents !== 0)
    lines.push({
      id: REST,
      name: 'Not on the list',
      netCents: restCents,
      taxCents: 0,
      categoryId: e.categories[REST],
    })
  // The only charge of this amount is most likely the one; saving says so.
  const txnId = e.txnId ?? (!r.txn && r.candidates.length === 1 ? r.candidates[0]?.id : undefined)
  const merchant = (e.merchant ?? r.merchant).trim()
  const purchasedOn = e.purchasedOn ?? r.purchasedOn ?? ''

  const ready =
    merchant !== '' &&
    purchasedOn !== '' &&
    total > 0 &&
    tax >= 0 &&
    tax <= total &&
    lines.length > 0 &&
    lines.every((l) => l.categoryId && !badPrice(l.id))
  const body: ReceiptWrite | undefined = ready
    ? {
        merchant,
        purchasedOn,
        taxCents: tax,
        totalCents: total,
        ...(txnId ? { txnId } : {}),
        items: lines.map((l) => ({
          ...(l.item ? { id: l.id } : {}),
          name: l.name,
          netCents: l.netCents,
          categoryId: l.categoryId as string,
        })),
      }
    : undefined
  return { total, tax, lines, restCents, txnId, merchant, purchasedOn, badPrice, body }
}

/** Lines worth a look: read with doubt, or with no category yet. Fixed by what was read, so a line does not vanish while it is being answered. */
export const doubtful = (r: Receipt) => r.items.filter((i) => i.unsure || !i.categoryId)

export type Group = { categoryId?: string; cents: number; lines: Line[] }

/** Lines by category, tax included, largest first. */
export function groups(lines: Line[]): Group[] {
  const by = new Map<string | undefined, Group>()
  for (const l of lines) {
    const g = by.get(l.categoryId) ?? { categoryId: l.categoryId, cents: 0, lines: [] }
    g.cents += l.netCents + l.taxCents
    g.lines.push(l)
    by.set(l.categoryId, g)
  }
  return [...by.values()].sort((a, b) => b.cents - a.cents)
}
