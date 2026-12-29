import { Link } from 'react-router'
import { AddReceipt } from '../routes/receipts/AddReceipt'
import { Icon, type IconName } from './Icon'
import { Sheet } from './Sheet'

const row =
  'flex w-full items-center gap-3 rounded-md border border-border px-3 py-3 text-left font-medium text-ink no-underline hover:bg-surface-2'

function Row({
  to,
  icon,
  title,
  hint,
  badge,
  onDone,
}: {
  to: string
  icon: IconName
  title: string
  hint: string
  badge?: number
  onDone: () => void
}) {
  return (
    <Link to={to} onClick={onDone} className={row}>
      <Icon name={icon} className="size-5 text-brand" />
      <span>
        {title}
        <span className="block text-sm font-normal text-ink-muted">{hint}</span>
      </span>
      {!!badge && (
        <span className="ml-auto rounded-full bg-brand-soft px-2 text-xs font-semibold text-brand">
          <span className="sr-only">, </span>
          {badge}
        </span>
      )}
    </Link>
  )
}

/** The one Add entry point: everything that brings new data in, or finishes some off. */
export function AddSheet({
  open,
  onClose,
  reviewCount,
}: {
  open: boolean
  onClose: () => void
  reviewCount: number
}) {
  return (
    <Sheet open={open} onClose={onClose} title="Add">
      <div className="flex flex-col gap-2">
        <AddReceipt className={row} onDone={onClose}>
          <span>
            Receipt
            <span className="block text-sm font-normal text-ink-muted">
              Photo of a store receipt; it splits by category
            </span>
          </span>
        </AddReceipt>
        <Row
          to="/statements"
          icon="upload"
          title="Statement"
          hint="Upload a PDF, OFX or CSV from your bank"
          onDone={onClose}
        />
        <Row
          to="/orders"
          icon="bag"
          title="Online order"
          hint="Itemise an Amazon or other order"
          onDone={onClose}
        />
        <Row
          to="/review"
          icon="inbox"
          title="Review"
          hint="Confirm categories that need a look"
          badge={reviewCount}
          onDone={onClose}
        />
      </div>
    </Sheet>
  )
}
