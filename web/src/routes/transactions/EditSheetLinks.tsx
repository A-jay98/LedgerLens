import type { Txn } from '../../api/hooks/transactions'
import { Amount } from '../../components/Amount'
import { Chip } from '../../components/Chip'
import { shortDate } from '../../lib/dates'

const KIND_LABEL = {
  refund: 'Refund',
  transfer: 'Transfer between your accounts',
  card_payment: 'Card payment',
} as const

/**
 * The "linked refund or transfer" slot of the edit sheet. It only shows the links the
 * transaction already has. T18 replaces the body of this component with its `LinkRow`
 * (confirm, reject, and link by hand); the sheet itself does not change.
 */
export function EditSheetLinks({ txn }: { txn: Txn }) {
  const links = txn.links.filter((l) => l.status !== 'rejected')
  if (links.length === 0) return null
  return (
    <section aria-label="Linked transactions" className="flex flex-col gap-2">
      <p className="text-xs font-semibold uppercase tracking-wide text-ink-muted">Linked</p>
      <ul className="m-0 flex list-none flex-col gap-2 p-0">
        {links.map((l) => (
          <li
            key={l.id}
            className="flex flex-wrap items-center gap-2 rounded-md border border-border bg-surface-2 px-3 py-2 text-sm"
          >
            <Chip icon="link">{KIND_LABEL[l.kind]}</Chip>
            <span className="min-w-0 flex-1 truncate">
              {shortDate(l.postedOn)} · {l.description}
            </span>
            <Amount cents={l.amountCents} />
            {(l.status === 'suggested' || l.status === 'auto') && (
              <span className="text-xs text-ink-muted">
                {l.status === 'auto' ? 'Matched automatically' : 'Suggested'}
              </span>
            )}
          </li>
        ))}
      </ul>
    </section>
  )
}
