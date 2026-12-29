import { type ReactNode, useRef } from 'react'
import { Link, useNavigate } from 'react-router'
import { receiptOf, useOrderCharge } from '../../api/hooks/orders'
import { useUploadReceipt } from '../../api/hooks/receipts'
import type { Txn } from '../../api/hooks/transactions'
import { Icon } from '../../components/Icon'
import { btnPrimary, ErrorLine } from '../../components/ui'

/**
 * Takes or picks a photo (or PDF) of a receipt, uploads it and goes to it. On a phone the
 * browser offers the camera and the photo library itself, so there is nothing to choose here.
 */
export function AddReceipt({
  txnId,
  className = `${btnPrimary} inline-flex shrink-0 items-center gap-1.5`,
  children = 'Add receipt',
  onDone,
}: {
  txnId?: string
  className?: string
  children?: ReactNode
  /** Called once the photo is uploaded, just before going to the receipt. */
  onDone?: () => void
}) {
  const file = useRef<HTMLInputElement>(null)
  const upload = useUploadReceipt()
  const navigate = useNavigate()
  return (
    <div className="flex flex-col gap-1">
      <input
        ref={file}
        type="file"
        accept="image/*,.heic,.heif,application/pdf"
        className="sr-only"
        aria-label="Receipt photo or PDF"
        tabIndex={-1}
        onChange={(e) => {
          const f = e.target.files?.[0]
          e.target.value = ''
          if (f)
            upload.mutate(
              { file: f, txnId },
              {
                onSuccess: (r) => {
                  onDone?.()
                  navigate(`/receipts/${r.id}`)
                },
              },
            )
        }}
      />
      <button
        type="button"
        className={className}
        disabled={upload.isPending}
        onClick={() => file.current?.click()}
      >
        <Icon name="receipt" className="size-4" />
        {upload.isPending ? 'Sending…' : children}
      </button>
      <ErrorLine error={upload.error} />
    </div>
  )
}

const row =
  'flex w-full items-center gap-2 rounded-md border border-dashed border-border-strong px-3 py-2.5 text-left text-sm font-medium text-ink no-underline hover:bg-surface-2'

/** On a transaction: the receipt that split it, or the way to add one. */
export function ReceiptRow({ txn }: { txn: Txn }) {
  const charge = useOrderCharge(txn.splits.length > 0 ? txn.id : undefined)
  const order = charge.data?.matches.find((m) => m.status === 'confirmed')?.order
  const id = order && receiptOf(order)
  if (id)
    return (
      <Link to={`/receipts/${id}`} className={row}>
        <Icon name="receipt" className="size-4 text-brand" />
        See the receipt
      </Link>
    )
  return (
    <AddReceipt txnId={txn.id} className={row}>
      <span>
        Add the receipt
        <span className="block font-normal text-ink-muted">It splits this by category for you</span>
      </span>
    </AddReceipt>
  )
}
