import { Link } from 'react-router'
import { type Account, useAccounts } from '../../api/hooks/accounts'
import { useStatementStatus } from '../../api/hooks/imports'
import { Icon } from '../../components/Icon'
import { Pill } from '../../components/ui'
import { ApiError } from '../../lib/api'
import { monthLabel, shortDate } from '../../lib/dates'
import type { Pick } from './Uploader'

export const accountLabel = (a?: Account) =>
  a ? `${a.name}${a.last4 ? ` \u00b7\u00b7${a.last4}` : ''}` : 'Not filed yet'

const STATE = {
  current: { tone: 'ok', label: 'Up to date' },
  due: { tone: 'warn', label: 'Due' },
  overdue: { tone: 'bad', label: 'Overdue' },
  held: { tone: 'warn', label: 'Needs you' },
  unknown: { tone: 'idle', label: 'No statement yet' },
} as const

/**
 * Per account: is this cycle's statement in? The endpoint answers 501 until the reminders
 * task lands, and the whole section is hidden while it does (or while it fails).
 */
export function AccountStatus({ pick }: { pick: Pick }) {
  const status = useStatementStatus()
  const accounts = useAccounts()
  // Reminders answer 501 until they are built: that hides the section. Any other failure is shown.
  if (
    status.error &&
    !(status.error instanceof ApiError && status.error.code === 'not_implemented')
  )
    return (
      <p className="text-sm text-danger">Could not load the account list. Try again shortly.</p>
    )
  if (status.isPending || !status.data?.length) return null
  const byId = new Map((accounts.data ?? []).map((a) => [a.id, a]))
  return (
    <section aria-labelledby="acct-h" className="rounded-lg border border-border bg-surface">
      <h2 id="acct-h" className="px-4 pb-2 pt-4 font-serif text-xl font-semibold">
        Accounts
      </h2>
      <ul className="divide-y divide-border">
        {status.data.map((s) => {
          const a = byId.get(s.accountId)
          const st = STATE[s.state] ?? STATE.unknown
          const sub =
            s.state === 'held'
              ? 'Your last upload is waiting for you.'
              : s.lastPeriodEnd
                ? `Covered through ${shortDate(s.lastPeriodEnd)}`
                : 'Upload the first statement to start.'
          return (
            <li key={s.accountId} className="flex flex-col gap-1.5 px-4 py-3">
              <div className="flex items-center gap-2">
                <span className="min-w-0 flex-1 truncate font-medium">{accountLabel(a)}</span>
                <Pill tone={st.tone}>{st.label}</Pill>
              </div>
              <p className="text-sm text-ink-muted">
                {sub}
                {s.expectedOn && s.state !== 'held' && ` Next expected ${shortDate(s.expectedOn)}.`}
              </p>
              {!!s.missingMonths?.length && (
                <p className="text-sm text-warn">
                  Missing: {s.missingMonths.map((m) => monthLabel(m, 'short')).join(', ')}. Upload
                  those statements so balances line up.
                </p>
              )}
              <div className="flex flex-wrap gap-2">
                {s.heldImportId && (
                  <Link
                    to={`/statements/${s.heldImportId}`}
                    className="inline-flex h-8 items-center whitespace-nowrap rounded-md border border-border-strong px-3 text-sm font-medium hover:bg-surface-2"
                  >
                    Fix the held upload
                  </Link>
                )}
                {s.state !== 'current' && (
                  <button
                    type="button"
                    aria-label={`Upload a statement for ${accountLabel(a)}`}
                    onClick={() => pick(s.accountId)}
                    className="inline-flex h-8 items-center gap-1.5 whitespace-nowrap rounded-md border border-border-strong px-3 text-sm font-medium hover:bg-surface-2"
                  >
                    <Icon name="upload" className="size-3.5" />
                    Upload
                  </button>
                )}
              </div>
            </li>
          )
        })}
      </ul>
    </section>
  )
}
