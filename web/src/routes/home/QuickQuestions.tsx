import { useMemo, useState } from 'react'
import { useCategoryIndex } from '../../api/hooks/categories'
import type { HomeSummary } from '../../api/hooks/insights'
import {
  type Txn,
  useAcceptSuggestions,
  useTransactions,
  useUpdateTransaction,
} from '../../api/hooks/transactions'
import { Amount } from '../../components/Amount'
import { Icon } from '../../components/Icon'
import { btnPrimary, card, ErrorLine } from '../../components/ui'
import { shortDate } from '../../lib/dates'
import { EditSheet } from '../transactions/EditSheet'

/** At most this many questions a visit: a habit, not a chore. */
export const MAX_QUESTIONS = 3
/** Charges under this are never asked about (cents). */
export const MIN_ASK_CENTS = 1500
const ALTERNATIVES = 3

/** The ones a person can answer with a category; the rest wait in Review. */
export const askable = (t: Txn) =>
  (t.review === 'new_merchant' || t.review === 'unsure') && -t.amountCents >= MIN_ASK_CENTS

/** One question at a time, answered with one tap. */
/** Follows the month and person Home shows. */
export function QuickQuestions({ home, who }: { home: HomeSummary; who?: string }) {
  const list = useTransactions({ review: true, month: home.month, personId: who, limit: 50 })
  const { index } = useCategoryIndex()
  const accept = useAcceptSuggestions()
  const update = useUpdateTransaction()
  const [done, setDone] = useState(0)
  const [skipped, setSkipped] = useState<string[]>([])
  const [other, setOther] = useState<Txn | undefined>()

  const queue = useMemo(
    () =>
      (list.data?.pages.flatMap((p) => p.transactions) ?? [])
        .filter(askable)
        .filter((t) => !skipped.includes(t.id))
        .sort((a, b) => a.amountCents - b.amountCents),
    [list.data, skipped],
  )
  const txn = queue[0]
  const total = Math.min(MAX_QUESTIONS, done + queue.length)
  if (list.isPending) return null
  if (done >= MAX_QUESTIONS || !txn) {
    if (done === 0) return null
    return (
      <section className={`${card} flex items-center gap-3`} aria-label="Quick questions">
        <Icon name="check" className="size-6 text-brand" />
        <p className="m-0 font-medium">
          {done >= MAX_QUESTIONS ? 'Nice, that is enough for today.' : 'All clear. Thank you!'}
        </p>
      </section>
    )
  }

  const suggested = txn.suggestedCategoryId
  const top = home.categories
    .map((c) => c.categoryId)
    .filter((id): id is string => !!id && id !== suggested)
    .slice(0, ALTERNATIVES)
  const busy = accept.isPending || update.isPending
  const next = () => setDone((n) => n + 1)
  const pick = (categoryId: string) => {
    const onSuccess = () => next()
    // A no-op accept (the suggestion is gone) must not use up a question.
    if (categoryId === suggested)
      accept.mutate([txn.id], {
        onSuccess: (r) => (r.accepted > 0 ? next() : setSkipped((x) => [...x, txn.id])),
      })
    else update.mutate({ id: txn.id, categoryId, rule: { category: true } }, { onSuccess })
  }
  const choice =
    'inline-flex h-11 items-center gap-2 rounded-full border border-border-strong px-4 text-sm font-medium hover:bg-surface-2 disabled:opacity-50'

  return (
    <section className={card} aria-labelledby="home-ask">
      <div className="mb-1 flex items-center justify-between text-[13px] text-ink-muted">
        <span>
          Question {Math.min(done + 1, total)} of {total}
        </span>
        <button
          type="button"
          className="-m-2 p-2 underline"
          onClick={() => setSkipped((s) => [...s, txn.id])}
        >
          Not now
        </button>
      </div>
      <h2 id="home-ask" className="font-serif text-xl font-semibold">
        What was {txn.merchant ?? txn.description}?
      </h2>
      <p className="mb-3 mt-0.5 text-sm text-ink-muted">
        <Amount cents={txn.amountCents} /> on {shortDate(txn.postedOn)}
      </p>
      <div className="flex flex-wrap gap-2">
        {suggested && (
          <button
            type="button"
            disabled={busy}
            onClick={() => pick(suggested)}
            className={`${btnPrimary} !h-11 !rounded-full`}
          >
            {index.byId.get(suggested)?.name ?? 'Yes'}
          </button>
        )}
        {top.map((id) => (
          <button
            key={id}
            type="button"
            disabled={busy}
            onClick={() => pick(id)}
            className={choice}
          >
            {index.byId.get(id)?.name}
          </button>
        ))}
        <button type="button" disabled={busy} onClick={() => setOther(txn)} className={choice}>
          Something else…
        </button>
      </div>
      <ErrorLine error={accept.error ?? update.error} />
      <EditSheet
        txn={other}
        onClose={() => setOther(undefined)}
        onSaved={() => {
          setOther(undefined)
          next()
        }}
      />
    </section>
  )
}
