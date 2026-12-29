import { Link } from 'react-router'
import { type Receipt, useOpenReceipts } from '../../api/hooks/receipts'
import { Icon } from '../../components/Icon'
import { shortDate } from '../../lib/dates'
import { formatMoney } from '../../lib/money'

const say = (r: Receipt) =>
  r.status === 'reading'
    ? 'Reading…'
    : r.status === 'failed'
      ? 'Could not be read'
      : `${formatMoney(r.totalCents, { sign: 'abs' })}, ${r.status === 'done' ? 'is this its charge?' : 'needs a quick look'}`

/** Receipts waiting for someone; nothing at all when there are none. */
export function OpenReceipts() {
  const { data } = useOpenReceipts()
  if (!data?.length) return null
  return (
    <ul
      aria-label="Receipts to check"
      className="m-0 mb-4 list-none divide-y divide-border rounded-lg border border-brand/30 bg-brand-soft p-0"
    >
      {data.map((r) => (
        <li key={r.id}>
          <Link
            to={`/receipts/${r.id}`}
            className="flex items-center gap-3 px-3 py-3 text-sm text-ink no-underline"
          >
            <Icon name="receipt" className="size-5 text-brand" />
            <span className="min-w-0 flex-1">
              <span className="block truncate font-medium">
                {r.merchant || 'Receipt'}
                {r.purchasedOn && ` · ${shortDate(r.purchasedOn)}`}
              </span>
              <span className="text-ink-muted">{say(r)}</span>
            </span>
            <Icon name="chevR" className="size-4 text-ink-muted" />
          </Link>
        </li>
      ))}
    </ul>
  )
}
