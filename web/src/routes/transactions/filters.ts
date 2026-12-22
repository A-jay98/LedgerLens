import { useCallback } from 'react'
import { useSearchParams } from 'react-router'
import { useMonths } from '../../api/hooks/insights'
import type { TxnFilter } from '../../api/hooks/transactions'

/** `month=all` shows every month; no `month` means the server's default month. */
export const ALL_MONTHS = 'all'

const KINDS = ['spend', 'income', 'transfer', 'card_payment', 'refund', 'fee', 'interest'] as const
type Kind = (typeof KINDS)[number]

export type ListFilters = {
  month?: string
  who?: string
  q?: string
  account?: string
  category?: string
  merchant?: string
  kind?: Kind
  uncategorised: boolean
  review: boolean
}

const MONTH = /^\d{4}-(0[1-9]|1[0-2])$/

/**
 * The list's filters live in the URL so a view can be linked to (Flow opens
 * `/transactions?category=<id>&month=2026-11`) and survives a reload:
 * `month` (YYYY-MM or "all"), `who`, `q`, `account`, `category`, `merchant`, `kind`,
 * `uncategorised=1`, `review=1`.
 */
export function useListFilters() {
  const [params, setParams] = useSearchParams()
  const months = useMonths()

  const raw = params.get('month')
  const month = raw === ALL_MONTHS || (raw && MONTH.test(raw)) ? raw : undefined
  const kind = KINDS.find((k) => k === params.get('kind'))

  const filters: ListFilters = {
    month,
    who: params.get('who') || undefined,
    q: params.get('q') || undefined,
    account: params.get('account') || undefined,
    category: params.get('category') || undefined,
    merchant: params.get('merchant') || undefined,
    kind,
    uncategorised: params.get('uncategorised') === '1',
    review: params.get('review') === '1',
  }

  // No month in the URL: the household's default month, once known.
  const effectiveMonth = month === ALL_MONTHS ? undefined : (month ?? months.data?.default)
  const ready = month !== undefined || months.isSuccess || months.isError

  // react-query hashes the key by value, so a fresh object each render is fine.
  const query: TxnFilter = {
    month: effectiveMonth,
    personId: filters.who,
    q: filters.q,
    accountId: filters.account,
    categoryId: filters.category,
    merchantId: filters.merchant,
    kind: filters.kind,
    uncategorised: filters.uncategorised || undefined,
    review: filters.review || undefined,
  }

  const set = useCallback(
    (patch: Partial<Record<string, string | undefined>>) =>
      setParams(
        (prev) => {
          const next = new URLSearchParams(prev)
          for (const [k, v] of Object.entries(patch)) {
            if (v) next.set(k, v)
            else next.delete(k)
          }
          return next
        },
        { replace: true },
      ),
    [setParams],
  )

  return { filters, query, effectiveMonth, ready, months: months.data, set }
}
