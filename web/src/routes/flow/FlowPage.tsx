import { useMemo, useState } from 'react'
import { useSearchParams } from 'react-router'
import { useAccounts } from '../../api/hooks/accounts'
import { useCategoryIndex } from '../../api/hooks/categories'
import { useFlow, useMonths } from '../../api/hooks/insights'
import { useTransactions } from '../../api/hooks/transactions'
import { Amount } from '../../components/Amount'
import { Banner } from '../../components/Banner'
import { Chip } from '../../components/Chip'
import { EmptyState, PageHeader } from '../../components/EmptyState'
import { Icon } from '../../components/Icon'
import { MonthNav } from '../../components/MonthNav'
import { Segmented } from '../../components/Segmented'
import { card, Loading } from '../../components/ui'
import { WhoFilter } from '../../components/WhoFilter'
import { monthLabel, shortDate } from '../../lib/dates'
import { formatDollars } from '../../lib/money'
import { useMonthAndWho } from '../../lib/useMonthAndWho'
import { FlowList } from './FlowList'
import {
  accountGraph,
  focusGraph,
  inOutGraph,
  type Mode,
  rowsFor,
  spentUnder,
  UNCATEGORISED,
} from './graph'
import { layoutFlow } from './layout'
import { Sankey } from './Sankey'

const isPhone = () =>
  typeof window !== 'undefined' && !!window.matchMedia?.('(max-width: 639px)').matches
const WIDE = 820

export function FlowPage() {
  const { month: urlMonth, who, setMonth, setWho } = useMonthAndWho()
  const [params, setParams] = useSearchParams()
  const focus = params.get('cat') || undefined
  const mode: Mode = params.get('view') === 'accounts' ? 'accounts' : 'inout'
  const setParam = (k: string, v?: string) =>
    setParams(
      (prev) => {
        const n = new URLSearchParams(prev)
        if (v) n.set(k, v)
        else n.delete(k)
        return n
      },
      { replace: true },
    )
  const [display, setDisplay] = useState<'diagram' | 'list'>(isPhone() ? 'list' : 'diagram')

  const months = useMonths()
  const flow = useFlow(urlMonth, who)
  const { index } = useCategoryIndex()
  const accounts = useAccounts()
  const data = flow.data
  const month = data?.month ?? urlMonth ?? months.data?.default
  const info = months.data?.months.find((m) => m.month === month)
  const list = months.data?.months ?? []

  const names = useMemo(
    () => new Map((accounts.data ?? []).map((a) => [a.id, a.name])),
    [accounts.data],
  )
  const wide = typeof window !== 'undefined' && window.innerWidth >= WIDE

  const graph = useMemo(() => {
    if (!data) return undefined
    if (focus && focus !== UNCATEGORISED) return focusGraph(data, index, focus)
    return mode === 'accounts'
      ? accountGraph(data, index, (id) => names.get(id) ?? 'Account')
      : inOutGraph(data, index, wide)
  }, [data, index, focus, mode, wide, names])
  const dropped = useMemo(
    () => (graph ? layoutFlow(graph.nodes, graph.links, { width: 1, height: 1 }).dropped : []),
    [graph],
  )

  if (flow.isPending || months.isPending) {
    return (
      <>
        <PageHeader title="Flow" />
        <Loading query={flow.isError ? flow : months.isError ? months : flow} />
      </>
    )
  }
  if (flow.isError) {
    return (
      <>
        <PageHeader title="Flow" />
        <Loading query={flow} />
      </>
    )
  }

  if (!data) return null
  const empty = data.incomeCents === 0 && data.spentCents === 0
  const rows =
    focus === UNCATEGORISED ? [] : focus ? rowsFor(data, index, focus) : rowsFor(data, index)
  const spent =
    focus === UNCATEGORISED
      ? (rowsFor(data, index).find((r) => r.id === UNCATEGORISED)?.cents ?? 0)
      : focus
        ? spentUnder(data, index, focus)
        : data.spentCents
  const kept = data.incomeCents - data.spentCents
  const focusName =
    focus === UNCATEGORISED
      ? 'Uncategorised'
      : focus
        ? (index.byId.get(focus)?.name ?? 'Category')
        : ''
  const trail =
    focus && focus !== UNCATEGORISED ? index.path(focus).split(' › ') : focus ? [focusName] : []
  const drill = (id: string) => {
    // A category with no children (or the uncategorised bucket) opens its transactions.
    setParam('cat', id)
  }
  const keptDrawn =
    !focus && mode === 'inout' ? graph?.links.find((l) => l.target === 'kept')?.value : undefined
  const flatList = !!focus && rows.length === 0

  return (
    <>
      <PageHeader title="Where it went">
        Money in, through the household, out to categories. Transfers between your accounts and card
        payments are left out; refunds are netted against what they came from.
      </PageHeader>

      <div className="mb-4 flex flex-wrap items-center gap-3">
        {!focus && (
          <Segmented
            label="View"
            value={mode}
            onChange={(v) => setParam('view', v === 'inout' ? undefined : v)}
            options={[
              {
                value: 'inout',
                label: (
                  <>
                    <Icon name="flow" className="size-4" />
                    Money in → out
                  </>
                ),
              },
              {
                value: 'accounts',
                label: (
                  <>
                    <Icon name="wallet" className="size-4" />
                    By account
                  </>
                ),
              },
            ]}
          />
        )}
        <WhoFilter value={who} onChange={setWho} />
        <span className="flex-1" />
        {month && (
          <MonthNav
            month={month}
            onChange={(m) => {
              setMonth(m)
              setParam('cat')
            }}
            min={list[0]?.month}
            max={list[list.length - 1]?.month}
          />
        )}
      </div>

      {info && !info.complete && (
        <div className="mb-4">
          <Banner tone="warn" title={`${monthLabel(info.month)} is not complete yet`}>
            {info.coveredThrough ? `Statements reach ${shortDate(info.coveredThrough)}; ` : ''}
            {info.missingAccountIds.length === 1
              ? '1 account is missing the rest of the month.'
              : `${info.missingAccountIds.length} accounts are missing the rest of the month.`}{' '}
            Totals below only count what has been imported.
          </Banner>
        </div>
      )}

      {empty ? (
        <EmptyState icon="flow" title="Nothing to follow this month">
          Import a statement that covers {month ? monthLabel(month) : 'this month'} and the money
          will show up here.
        </EmptyState>
      ) : (
        <section className={card} aria-label="Money flow">
          <div className="mb-3 flex flex-wrap items-center gap-2">
            {focus ? (
              <nav aria-label="Category" className="flex flex-wrap items-center gap-1 text-sm">
                <button
                  type="button"
                  className="inline-flex h-8 items-center gap-1 rounded-md px-2 font-medium text-brand hover:bg-surface-2"
                  onClick={() => setParam('cat')}
                >
                  <Icon name="chevL" className="size-4" />
                  All of {month ? monthLabel(month) : 'the month'}
                </button>
                <b>{trail.join(' › ')}</b>
                <span className="ml-1 tabular-nums text-ink-muted">
                  {formatDollars(spent, { sign: 'signed' })}
                </span>
              </nav>
            ) : (
              <>
                <Chip tone="good" icon="wallet">
                  In {formatDollars(data.incomeCents, { sign: 'signed' })}
                </Chip>
                <Chip icon="receipt">Out {formatDollars(data.spentCents, { sign: 'signed' })}</Chip>
                <Chip tone={kept < 0 ? 'warn' : 'brand'} icon="dollar">
                  Kept {formatDollars(kept, { sign: 'signed' })}
                </Chip>
              </>
            )}
            <span className="flex-1" />
            {!flatList && (
              <Segmented
                label="Display"
                value={display}
                onChange={setDisplay}
                options={[
                  { value: 'diagram', label: 'Diagram' },
                  { value: 'list', label: 'List' },
                ]}
              />
            )}
          </div>

          {!flatList &&
            (display === 'diagram' && graph ? (
              <Sankey
                nodes={graph.nodes}
                links={graph.links}
                base={graph.inCents}
                height={focus ? 320 : 480}
                ariaLabel={`Money flow for ${month ? monthLabel(month) : 'the month'}`}
                onDrill={drill}
              />
            ) : (
              <FlowList rows={rows} total={Math.max(1, spent)} onDrill={drill} />
            ))}

          {dropped.length > 0 && (
            <p className="mt-3 text-xs text-ink-muted">
              Not drawn, because they net to nothing or less after refunds:{' '}
              {dropped
                .map((d) =>
                  d.value ? `${d.label} (${formatDollars(d.value, { sign: 'signed' })})` : d.label,
                )
                .join(', ')}
              .
              {keptDrawn !== undefined && keptDrawn !== kept && (
                <>
                  {' '}
                  Kept is drawn as {formatDollars(keptDrawn, { sign: 'signed' })}; the{' '}
                  {formatDollars(kept, { sign: 'signed' })} above also counts those refunds.
                </>
              )}
            </p>
          )}
        </section>
      )}

      {focus && month && (
        <CategoryTransactions month={month} who={who} category={focus} name={focusName} />
      )}
    </>
  )
}

function CategoryTransactions({
  month,
  who,
  category,
  name,
}: {
  month: string
  who?: string
  category: string
  name: string
}) {
  const q = useTransactions({
    month,
    personId: who,
    ...(category === UNCATEGORISED ? { uncategorised: true } : { categoryId: category }),
    limit: 50,
  })
  const rows = q.data?.pages.flatMap((p) => p.transactions) ?? []
  const first = q.data?.pages[0]
  return (
    <section className={`${card} mt-4`} aria-label={`${name} transactions`}>
      <h2 className="mb-2 font-serif text-lg font-semibold">
        {name} transactions
        {first && (
          <span className="ml-2 text-sm font-normal text-ink-muted tabular-nums">
            {first.count} · <Amount cents={first.sumCents} sign="signed" />
          </span>
        )}
      </h2>
      <Loading query={q} />
      {first && rows.length === 0 && (
        <p className="text-sm text-ink-muted">No transactions in this month.</p>
      )}
      <ul className="m-0 list-none divide-y divide-border p-0">
        {rows.map((t) => (
          <li key={t.id} className="flex items-baseline gap-3 py-2 text-sm">
            <span className="w-14 shrink-0 text-ink-muted tabular-nums">
              {shortDate(t.postedOn)}
            </span>
            <span className="min-w-0 flex-1 truncate">{t.merchant}</span>
            <Amount cents={t.amountCents} />
          </li>
        ))}
      </ul>
      {q.hasNextPage && (
        <button
          type="button"
          className="mt-3 h-9 rounded-md border border-border-strong px-3 text-sm font-medium hover:bg-surface-2"
          disabled={q.isFetchingNextPage}
          onClick={() => q.fetchNextPage()}
        >
          Show more
        </button>
      )}
    </section>
  )
}
