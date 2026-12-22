import { useMutation, useQueryClient } from '@tanstack/react-query'
import { api } from '../../api/client'
import { invalidate, LEDGER } from '../../api/hooks/keys'
import type { components } from '../../api/schema'
import { Amount } from '../../components/Amount'
import { Chip } from '../../components/Chip'
import { Icon } from '../../components/Icon'
import { btn, ErrorLine } from '../../components/ui'
import { must, mustOk } from '../../lib/api'
import { shortDate } from '../../lib/dates'

export type TxnLink = components['schemas']['TxnLink']

/** Confirms or rejects a link. Refreshes everything computed from transactions. */
export function useDecideLink() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ id, status }: { id: string; status: 'confirmed' | 'rejected' }) =>
      mustOk(await api.PUT('/links/{id}', { params: { path: { id } }, body: { status } })),
    onSuccess: () => invalidate(qc, ...LEDGER),
  })
}

/** Links two transactions by hand; `fromId` is the refund or the side that received the money. */
export function useCreateLink() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: { kind: TxnLink['kind']; fromId: string; toId: string }) =>
      must(await api.POST('/links', { body })),
    onSuccess: () => invalidate(qc, ...LEDGER),
  })
}

/** What the other half is, in words, seen from the transaction being shown. */
export function linkLabel(link: Pick<TxnLink, 'kind' | 'amountCents'>): string {
  const otherIsCredit = link.amountCents > 0
  switch (link.kind) {
    case 'refund':
      return otherIsCredit ? 'Refunded by' : 'Refund of'
    case 'card_payment':
      return otherIsCredit ? 'Paid to card' : 'Paid from'
    default:
      return otherIsCredit ? 'Transfer to' : 'Transfer from'
  }
}

/**
 * One link on a transaction's edit sheet. A suggestion asks to be confirmed or dismissed; a
 * link made automatically or confirmed can be undone. Undoing sends the pair back to being
 * ordinary transactions and it is never suggested again.
 */
export function LinkRow({ link, accountName }: { link: TxnLink; accountName?: string }) {
  const decide = useDecideLink()
  const suggested = link.status === 'suggested'
  const busy = decide.isPending
  return (
    <li className="flex flex-col gap-2 rounded-md border border-border bg-surface-2 p-3">
      <div className="flex items-start gap-3">
        <Icon name="link" className="mt-0.5 size-4 shrink-0 text-ink-muted" />
        <div className="min-w-0 flex-1">
          <p className="text-sm font-medium">{linkLabel(link)}</p>
          <p className="truncate text-sm text-ink-muted">{link.description}</p>
          <p className="text-xs text-ink-muted">
            {shortDate(link.postedOn)}
            {accountName ? ` · ${accountName}` : ''}
          </p>
        </div>
        <div className="flex flex-col items-end gap-1">
          <Amount cents={link.amountCents} className="text-sm" />
          {suggested ? (
            <Chip tone="warn">Suggested</Chip>
          ) : (
            <Chip tone="good" icon="check">
              {link.status === 'auto' ? 'Linked' : 'Confirmed'}
            </Chip>
          )}
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {suggested && (
          <button
            type="button"
            className={btn}
            disabled={busy}
            onClick={() => decide.mutate({ id: link.id, status: 'confirmed' })}
          >
            Yes, link them
          </button>
        )}
        <button
          type="button"
          className={btn}
          disabled={busy}
          onClick={() => decide.mutate({ id: link.id, status: 'rejected' })}
        >
          {suggested ? 'Not a match' : 'Unlink'}
        </button>
      </div>
      <ErrorLine error={decide.error} />
    </li>
  )
}
