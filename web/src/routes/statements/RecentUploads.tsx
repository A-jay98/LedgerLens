import { Link } from 'react-router'
import { useAccounts } from '../../api/hooks/accounts'
import { useImports } from '../../api/hooks/imports'
import { Icon } from '../../components/Icon'
import { Loading, Pill } from '../../components/ui'
import { shortDate } from '../../lib/dates'
import { accountLabel } from './AccountStatus'
import { statusChip } from './help'

export function RecentUploads({ isAdmin }: { isAdmin: boolean }) {
  const imports = useImports({ limit: 20 })
  const accounts = useAccounts()
  const byId = new Map((accounts.data ?? []).map((a) => [a.id, a]))
  return (
    <section aria-labelledby="recent-h" className="rounded-lg border border-border bg-surface">
      <div className="px-4 pb-2 pt-4">
        <h2 id="recent-h" className="font-serif text-xl font-semibold">
          Recent uploads
        </h2>
        <p className="text-sm text-ink-muted">
          Original files are kept. The same file twice is recognised and not imported again.
        </p>
      </div>
      {imports.data?.length === 0 && (
        <p className="px-4 pb-4 text-sm text-ink-muted">Nothing uploaded yet.</p>
      )}
      {imports.data?.length ? (
        <ul className="divide-y divide-border">
          {imports.data.map((i) => {
            const chip = statusChip(i, isAdmin)
            return (
              <li key={i.id}>
                <Link
                  to={`/statements/${i.id}`}
                  className="flex flex-col gap-1 px-4 py-3 hover:bg-surface-2"
                >
                  <span className="flex items-center gap-2">
                    <Icon name="receipt" className="size-4 shrink-0 text-ink-muted" />
                    <span className="min-w-0 flex-1 truncate font-mono text-sm">{i.fileName}</span>
                    {i.ocrUsed && (
                      <span title="Read from a scan: check the figures">
                        <Pill tone="idle">OCR</Pill>
                      </span>
                    )}
                    <Pill tone={chip.tone}>{chip.label}</Pill>
                  </span>
                  <span className="pl-6 text-xs text-ink-muted">
                    {accountLabel(i.accountId ? byId.get(i.accountId) : undefined)}
                    {i.periodStart && i.periodEnd
                      ? ` \u00b7 ${shortDate(i.periodStart)} to ${shortDate(i.periodEnd)}`
                      : ''}
                    {i.status === 'committed' ? ` \u00b7 ${i.newCount} added` : ''}
                    {` \u00b7 ${i.via === 'shortcut' ? 'phone' : 'web'}`}
                  </span>
                </Link>
              </li>
            )
          })}
        </ul>
      ) : (
        <Loading query={imports} />
      )}
    </section>
  )
}
