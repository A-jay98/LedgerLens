import { type ReactNode, useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import type { Txn } from '../../api/hooks/transactions'
import { useAcceptSuggestions, useTransactions } from '../../api/hooks/transactions'
import { Banner } from '../../components/Banner'
import { EmptyState, PageHeader } from '../../components/EmptyState'
import { Segmented } from '../../components/Segmented'
import { btnPrimary, ErrorLine, Loading } from '../../components/ui'
import { OpenReceipts } from '../receipts/OpenReceipts'
import { EditSheet } from './EditSheet'
import { REASON_LABEL, TxnRow } from './TxnRow'

type Reason = keyof typeof REASON_LABEL
const REASONS = Object.keys(REASON_LABEL) as Reason[]
const ACCEPT_CHUNK = 500

/** A confident suggestion is already the category, waiting for a yes. */
const readyToAccept = (t: Txn) =>
  t.review === 'new_merchant' && !!t.suggestedCategoryId && t.categoryId === t.suggestedCategoryId

/** What the app filed by itself, for a quick look: keep a choice, or open it to correct. */
function FiledForYou() {
  const list = useTransactions({ auto: true, limit: 200 })
  const accept = useAcceptSuggestions()
  const [open, setOpen] = useState<Txn | undefined>()
  const rows = list.data?.pages.flatMap((p) => p.transactions) ?? []
  const first = list.data?.pages[0]
  const keep = (ids: string[]) => accept.mutate(ids)
  return (
    <>
      <p className="mb-3 text-sm text-ink-muted">
        Confident suggestions the app filed without asking, from the merchant name only. Keep one to
        confirm it, or open it to pick another: the merchant is remembered and its past charges
        follow.
      </p>
      <Loading query={list} />
      <ErrorLine error={list.error} />
      <ErrorLine error={accept.error} />
      {first && rows.length === 0 && (
        <EmptyState icon="spark" title="Nothing filed automatically">
          Confident suggestions will show up here, ready to keep or correct.
        </EmptyState>
      )}
      {rows.length > 1 && (
        <div className="mb-3">
          <button
            type="button"
            className={btnPrimary}
            disabled={accept.isPending}
            onClick={() => keep(rows.map((t) => t.id).slice(0, ACCEPT_CHUNK))}
          >
            Keep all {rows.length}
          </button>
        </div>
      )}
      {rows.length > 0 && (
        <ul className="m-0 list-none divide-y divide-border rounded-lg border border-border bg-surface p-0">
          {rows.map((t) => (
            <TxnRow
              key={t.id}
              txn={t}
              onOpen={setOpen}
              trailing={
                <button
                  type="button"
                  className="h-9 shrink-0 rounded-md border border-border-strong px-3 text-sm font-medium hover:bg-surface-2 disabled:opacity-50"
                  disabled={accept.isPending}
                  onClick={() => keep([t.id])}
                  aria-label={`Keep ${t.merchant}`}
                >
                  Keep
                </button>
              }
            />
          ))}
        </ul>
      )}
      {list.hasNextPage && (
        <button
          type="button"
          className="mt-4 h-9 rounded-md border border-border-strong px-3 text-sm font-medium hover:bg-surface-2"
          disabled={list.isFetchingNextPage}
          onClick={() => list.fetchNextPage()}
        >
          Load more
        </button>
      )}
      <EditSheet txn={open} onClose={() => setOpen(undefined)} onSaved={() => setOpen(undefined)} />
    </>
  )
}

export function ReviewPage() {
  const [params, setParams] = useSearchParams()
  const view = params.get('view') === 'auto' ? 'auto' : 'review'
  const setView = (v: 'review' | 'auto') =>
    setParams(v === 'auto' ? { view: 'auto' } : {}, { replace: true })
  const filed = useTransactions({ auto: true, limit: 1 })
  const nFiled = filed.data?.pages[0]?.count ?? 0
  const switcher = (nFiled > 0 || view === 'auto') && (
    <div className="mb-3">
      <Segmented
        label="View"
        value={view}
        onChange={setView}
        options={[
          { value: 'review', label: 'Needs a look' },
          { value: 'auto', label: `Filed for you ${nFiled}` },
        ]}
      />
    </div>
  )
  if (view === 'auto')
    return (
      <>
        <PageHeader title="Review">What the app categorised by itself.</PageHeader>
        {switcher}
        <FiledForYou />
      </>
    )
  return <ReviewQueue switcher={switcher} />
}

function ReviewQueue({ switcher }: { switcher: ReactNode }) {
  const list = useTransactions({ review: true, limit: 200 })
  const accept = useAcceptSuggestions()
  const [reason, setReason] = useState<Reason | 'all'>('all')
  const [open, setOpen] = useState<Txn | undefined>()
  const [accepted, setAccepted] = useState<number | undefined>()

  const all = list.data?.pages.flatMap((p) => p.transactions) ?? []
  const first = list.data?.pages[0]
  const rows = reason === 'all' ? all : all.filter((t) => t.review === reason)
  const counts = (r: Reason) => all.filter((t) => t.review === r).length
  const ready = all.filter(readyToAccept)
  const total = first?.count ?? 0

  const acceptAll = async () => {
    const ids = ready.map((t) => t.id)
    let n = 0
    try {
      for (let i = 0; i < ids.length; i += ACCEPT_CHUNK) {
        n += (await accept.mutateAsync(ids.slice(i, i + ACCEPT_CHUNK))).accepted
      }
    } catch {
      // accept.error is shown under the banner
    } finally {
      if (n > 0) setAccepted(n)
    }
  }

  // After a save, go on to the row after this one (or the one before at the end).
  const advance = (saved: Txn) => {
    const i = rows.findIndex((t) => t.id === saved.id)
    const next = rows[i + 1] ?? rows[i - 1]
    setOpen(next && next.id !== saved.id ? next : undefined)
  }

  return (
    <>
      <PageHeader title="Review">
        {first
          ? total === 0
            ? 'Nothing is waiting.'
            : `${total} ${total === 1 ? 'transaction needs' : 'transactions need'} a look.`
          : 'Transactions that need a category or a second look.'}
      </PageHeader>
      {switcher}
      <p className="mb-3 text-sm text-ink-muted">
        An online charge with several things in it?{' '}
        <Link to="/orders" className="underline">
          Split it by order
        </Link>
        .
      </p>
      <OpenReceipts />
      <Loading query={list} />
      <ErrorLine error={list.error} />
      {first && total === 0 && (
        <EmptyState icon="inbox" title={accepted ? 'All caught up' : 'Nothing to review'}>
          {accepted
            ? `${accepted} suggestions accepted. New merchants will wait here.`
            : 'Transactions that need a category or a second look will wait here.'}
        </EmptyState>
      )}
      {ready.length > 0 && (
        <div className="mb-4">
          <Banner
            tone="ok"
            title={`${ready.length} ${ready.length === 1 ? 'suggestion is' : 'suggestions are'} ready`}
            action={
              <button
                type="button"
                className={btnPrimary}
                disabled={accept.isPending}
                onClick={acceptAll}
              >
                Accept {ready.length} {ready.length === 1 ? 'suggestion' : 'suggestions'}
              </button>
            }
          >
            The LLM read the descriptor only. Accepting also remembers each merchant for next time.
          </Banner>
          <ErrorLine error={accept.error} />
        </div>
      )}
      {all.length > 0 && (
        <div className="mb-3 overflow-x-auto">
          <Segmented
            label="Reason"
            value={reason}
            onChange={setReason}
            options={[
              { value: 'all', label: `All ${all.length}` },
              ...REASONS.filter((r) => counts(r) > 0).map((r) => ({
                value: r,
                label: `${REASON_LABEL[r]} ${counts(r)}`,
              })),
            ]}
          />
        </div>
      )}
      {rows.length > 0 && (
        <ul className="m-0 list-none divide-y divide-border rounded-lg border border-border bg-surface p-0">
          {rows.map((t) => (
            <TxnRow key={t.id} txn={t} onOpen={setOpen} />
          ))}
        </ul>
      )}
      {list.hasNextPage && (
        <button
          type="button"
          className="mt-4 h-9 rounded-md border border-border-strong px-3 text-sm font-medium hover:bg-surface-2"
          disabled={list.isFetchingNextPage}
          onClick={() => list.fetchNextPage()}
        >
          Load more
        </button>
      )}
      <EditSheet txn={open} onClose={() => setOpen(undefined)} onSaved={advance} />
    </>
  )
}
