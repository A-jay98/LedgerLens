import { useState } from 'react'
import type { Receipt, ReceiptItem } from '../../api/hooks/receipts'

/** The strip of the receipt where a line was read, with a little of its neighbours. */
export function Crop({ receipt, item }: { receipt: Receipt; item: ReceiptItem }) {
  const [size, setSize] = useState<{ w: number; h: number } | undefined>()
  if (!receipt.hasPage || item.bottom <= item.top) return null
  const pad = (item.bottom - item.top) * 0.6
  const top = Math.max(0, item.top - pad)
  const part = Math.min(1, item.bottom + pad) - top
  return (
    <div
      className="relative w-full overflow-hidden rounded-md bg-white ring-1 ring-border"
      style={{ aspectRatio: size ? `${size.w} / ${size.h * part}` : '10 / 1' }}
    >
      <img
        src={`/api/receipts/${receipt.id}/page`}
        alt={`The receipt where it says ${item.name}`}
        className="absolute left-0 top-0 w-full max-w-none"
        style={{ transform: `translateY(${-top * 100}%)` }}
        onLoad={(e) =>
          setSize({ w: e.currentTarget.naturalWidth, h: e.currentTarget.naturalHeight })
        }
      />
    </div>
  )
}
