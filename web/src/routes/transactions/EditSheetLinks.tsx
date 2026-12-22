import { useAccounts } from '../../api/hooks/accounts'
import type { Txn } from '../../api/hooks/transactions'
import { LinkRow } from './LinkRow'

/** The "linked refund or transfer" part of the edit sheet: one `LinkRow` per link (T18). */
export function EditSheetLinks({ txn }: { txn: Txn }) {
  const accounts = useAccounts().data ?? []
  const links = txn.links.filter((l) => l.status !== 'rejected')
  if (links.length === 0) return null
  return (
    <section aria-label="Linked transactions" className="flex flex-col gap-2">
      <p className="text-xs font-semibold uppercase tracking-wide text-ink-muted">Linked</p>
      <ul className="m-0 flex list-none flex-col gap-2 p-0">
        {links.map((l) => (
          <LinkRow
            key={l.id}
            link={l}
            accountName={accounts.find((a) => a.id === l.accountId)?.name}
          />
        ))}
      </ul>
    </section>
  )
}
