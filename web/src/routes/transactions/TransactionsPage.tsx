import { useEffect, useRef, useState } from 'react'
import { useAccounts } from '../../api/hooks/accounts'
import { useCategoryIndex } from '../../api/hooks/categories'
import { exportUrl, type Txn, useTransactions } from '../../api/hooks/transactions'
import { Amount } from '../../components/Amount'
import { Chip } from '../../components/Chip'
import { EmptyState, PageHeader } from '../../components/EmptyState'
import { Icon } from '../../components/Icon'
import { MonthNav } from '../../components/MonthNav'
import { btn, ErrorLine, input, Loading } from '../../components/ui'
import { WhoFilter } from '../../components/WhoFilter'
import type { CategoryIndex, CategoryNode } from '../../lib/categories'
import { dayHeading } from '../../lib/dates'
import { EditSheet } from './EditSheet'
import { ALL_MONTHS, useListFilters } from './filters'
import { TxnRow } from './TxnRow'

const KINDS = [
  ['spend', 'Spending'],
  ['income', 'Money in'],
  ['refund', 'Refunds'],
  ['transfer', 'Transfers'],
  ['card_payment', 'Card payments'],
  ['fee', 'Fees'],
  ['interest', 'Interest'],
] as const

/** Debounces what is typed before it goes to the URL (and so to the server). */
function useDebounced<T>(value: T, ms = 300): T {
  const [v, setV] = useState(value)
  useEffect(() => {
    const t = setTimeout(() => setV(value), ms)
    return () => clearTimeout(t)
  }, [value, ms])
  return v
}

export function TransactionsPage() {
  const { filters, query, effectiveMonth, ready, months, set } = useListFilters()
  const accounts = useAccounts().data ?? []
  const { index } = useCategoryIndex()
  const [search, setSearch] = useState(filters.q ?? '')
  const debounced = useDebounced(search)
  const [open, setOpen] = useState<Txn | undefined>()
  const [showFilters, setShowFilters] = useState(false)

  // Back/forward or a link can change `q` under us; typing goes the other way, via `debounced`.
  const latest = useRef({ q: filters.q, set, typed: debounced })
  latest.current = { q: filters.q, set, typed: debounced }
  useEffect(() => {
    if ((filters.q ?? '') !== latest.current.typed.trim()) setSearch(filters.q ?? '')
  }, [filters.q])
  useEffect(() => {
    const q = debounced.trim() || undefined
    if (q !== latest.current.q) latest.current.set({ q })
  }, [debounced])

  const list = useTransactions({ ...query, limit: 50 }, ready)
  const rows = list.data?.pages.flatMap((p) => p.transactions) ?? []
  const first = list.data?.pages[0]
  const days = groupByDay(rows)
  const narrowed =
    !!filters.q ||
    !!filters.account ||
    !!filters.category ||
    !!filters.merchant ||
    !!filters.kind ||
    filters.uncategorised ||
    filters.review

  const monthIds = months?.months.map((m) => m.month) ?? []
  const chips: { label: string; clear: () => void }[] = []
  if (filters.account)
    chips.push({
      label: `Account: ${accounts.find((a) => a.id === filters.account)?.name ?? 'unknown'}`,
      clear: () => set({ account: undefined }),
    })
  if (filters.category)
    chips.push({
      label: `Category: ${index.byId.get(filters.category)?.name ?? 'unknown'}`,
      clear: () => set({ category: undefined }),
    })
  if (filters.merchant)
    chips.push({ label: 'One merchant', clear: () => set({ merchant: undefined }) })
  if (filters.kind)
    chips.push({
      label: `Kind: ${KINDS.find(([k]) => k === filters.kind)?.[1] ?? filters.kind}`,
      clear: () => set({ kind: undefined }),
    })
  if (filters.uncategorised)
    chips.push({ label: 'Uncategorised', clear: () => set({ uncategorised: undefined }) })
  if (filters.review) chips.push({ label: 'Needs review', clear: () => set({ review: undefined }) })
  const activeCount = chips.length
  const csv = exportUrl({ ...query, limit: undefined })

  return (
    <>
      <PageHeader title="Transactions" />
      <div className="mb-4 flex flex-col gap-3">
        <div className="flex flex-wrap items-center gap-3">
          {effectiveMonth ? (
            <MonthNav
              month={effectiveMonth}
              onChange={(m) => set({ month: m })}
              min={monthIds[0]}
              max={monthIds[monthIds.length - 1]}
            />
          ) : (
            <span className="font-serif text-lg font-semibold">All months</span>
          )}
          <WhoFilter value={filters.who} onChange={(p) => set({ who: p })} />
        </div>
        <div className="flex items-center gap-2">
          <label className="relative min-w-0 flex-1">
            <span className="sr-only">Search merchant or descriptor</span>
            <Icon
              name="search"
              className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-ink-muted"
            />
            <input
              type="search"
              className={`${input} h-11 w-full pl-9`}
              placeholder="Search transactions"
              maxLength={100}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          </label>
          <button
            type="button"
            className={`${btn} h-11`}
            aria-expanded={showFilters}
            aria-controls="txn-filters"
            onClick={() => setShowFilters((v) => !v)}
          >
            <Icon name="filter" className="size-4" />
            Filter{activeCount > 0 ? ` · ${activeCount}` : ''}
          </button>
        </div>
        {showFilters && (
          <div
            id="txn-filters"
            className="flex flex-wrap items-center gap-2 rounded-lg border border-border bg-surface-2 p-3"
          >
            <select
              aria-label="Account"
              className={input}
              value={filters.account ?? ''}
              onChange={(e) => set({ account: e.target.value || undefined })}
            >
              <option value="">All accounts</option>
              {accounts.map((a) => (
                <option key={a.id} value={a.id}>
                  {a.name}
                </option>
              ))}
            </select>
            <select
              aria-label="Category"
              className={input}
              value={filters.category ?? ''}
              onChange={(e) => set({ category: e.target.value || undefined })}
            >
              <option value="">All categories</option>
              {index.tree.map((n) => (
                <CategoryOptions key={n.category.id} node={n} index={index} />
              ))}
            </select>
            <select
              aria-label="Kind"
              className={input}
              value={filters.kind ?? ''}
              onChange={(e) => set({ kind: e.target.value || undefined })}
            >
              <option value="">All kinds</option>
              {KINDS.map(([k, l]) => (
                <option key={k} value={k}>
                  {l}
                </option>
              ))}
            </select>
            <label className="inline-flex h-9 items-center gap-2 text-sm">
              <input
                type="checkbox"
                checked={filters.uncategorised}
                onChange={(e) => set({ uncategorised: e.target.checked ? '1' : undefined })}
              />
              Uncategorised
            </label>
            <label className="inline-flex h-9 items-center gap-2 text-sm">
              <input
                type="checkbox"
                checked={filters.review}
                onChange={(e) => set({ review: e.target.checked ? '1' : undefined })}
              />
              Needs review
            </label>
            <span className="flex-1" />
            <button
              type="button"
              className={btn}
              onClick={() =>
                set({ month: effectiveMonth ? ALL_MONTHS : (months?.default ?? undefined) })
              }
            >
              {effectiveMonth ? 'All months' : 'One month'}
            </button>
            <a className={`${btn} no-underline`} href={csv} download>
              <Icon name="down" className="size-4" />
              Export CSV
            </a>
          </div>
        )}
        {chips.length > 0 && (
          <div className="flex flex-wrap gap-2">
            {chips.map((c) => (
              <FilterChip key={c.label} label={c.label} onClear={c.clear} />
            ))}
          </div>
        )}
      </div>

      <Loading query={list} />
      {first && (
        <div className="mb-2 flex items-center justify-between gap-3 text-sm text-ink-muted">
          <span role="status">
            {first.count} {first.count === 1 ? 'transaction' : 'transactions'} ·{' '}
            <Amount cents={first.sumCents} className="font-medium text-ink" />
            {filters.who && ' · their share'}
          </span>
        </div>
      )}
      {first && rows.length === 0 && (
        <EmptyState icon="list" title={narrowed ? 'Nothing matches' : 'No transactions here'}>
          {narrowed
            ? 'Try removing a filter or searching for something else.'
            : 'Import a statement and its transactions will be listed here.'}
        </EmptyState>
      )}
      <div className="flex flex-col gap-4">
        {days.map(([day, items]) => (
          <section key={day} aria-label={dayHeading(day)}>
            <h2 className="mb-1 text-xs font-semibold uppercase tracking-wide text-ink-muted">
              {dayHeading(day)}
            </h2>
            <ul className="m-0 list-none divide-y divide-border rounded-lg border border-border bg-surface p-0">
              {items.map((t) => (
                <TxnRow key={t.id} txn={t} onOpen={setOpen} who={filters.who} />
              ))}
            </ul>
          </section>
        ))}
      </div>
      <ErrorLine error={list.error} />
      {list.hasNextPage && (
        <button
          type="button"
          className={`${btn} mt-4`}
          disabled={list.isFetchingNextPage}
          onClick={() => list.fetchNextPage()}
        >
          Load more
        </button>
      )}

      <EditSheet
        txn={open && (rows.find((r) => r.id === open.id) ?? open)}
        onClose={() => setOpen(undefined)}
      />
    </>
  )
}

function CategoryOptions({ node, index }: { node: CategoryNode; index: CategoryIndex }) {
  const c = node.category
  return (
    <>
      <option value={c.id}>{index.path(c.id)}</option>
      {node.children.map((ch) => (
        <CategoryOptions key={ch.category.id} node={ch} index={index} />
      ))}
    </>
  )
}

function FilterChip({ label, onClear }: { label: string; onClear: () => void }) {
  return (
    <span className="inline-flex items-center gap-1">
      <Chip tone="brand">{label}</Chip>
      <button
        type="button"
        aria-label={`Remove filter: ${label}`}
        className="grid size-7 place-items-center rounded-full hover:bg-surface-2"
        onClick={onClear}
      >
        <Icon name="close" className="size-3.5" />
      </button>
    </span>
  )
}

/** Rows arrive newest first, so a day's rows are adjacent. */
export function groupByDay(rows: Txn[]): [string, Txn[]][] {
  const out: [string, Txn[]][] = []
  for (const t of rows) {
    const last = out[out.length - 1]
    if (last && last[0] === t.postedOn) last[1].push(t)
    else out.push([t.postedOn, [t]])
  }
  return out
}
