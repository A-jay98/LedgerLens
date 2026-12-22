import type { ImportDetail } from '../../api/hooks/imports'
import { Amount } from '../../components/Amount'
import { Chip } from '../../components/Chip'
import { shortDate } from '../../lib/dates'

/** The lines as read, in statement order. With `onToggle`, each can be marked as wrong-way round. */
export function LinesList({
  detail,
  flipped,
  onToggle,
}: {
  detail: ImportDetail
  flipped: Set<number>
  onToggle?: (lineNo: number) => void
}) {
  const suspects = new Set(detail.suspects)
  if (!detail.lines.length)
    return <p className="text-sm text-ink-muted">No lines were read from this file.</p>
  return (
    <ul className="divide-y divide-border rounded-lg border border-border bg-surface">
      {detail.lines.map((l) => {
        const isFlipped = flipped.has(l.lineNo)
        const cents = isFlipped ? -l.amountCents : l.amountCents
        return (
          <li key={l.lineNo} className="flex items-start gap-3 px-3 py-2.5 text-sm">
            <span className="w-14 shrink-0 text-ink-muted">{shortDate(l.postedOn)}</span>
            <span className="flex min-w-0 flex-1 flex-col gap-1">
              <span className="break-words font-mono text-[13px]">{l.description}</span>
              <span className="flex flex-wrap items-center gap-1.5">
                {suspects.has(l.lineNo) && (
                  <Chip tone="warn" icon="alert">
                    Matches the difference
                  </Chip>
                )}
                {l.duplicate && <Chip>Already in your ledger</Chip>}
                {isFlipped && <Chip tone="brand">Sign flipped</Chip>}
                {l.cardholder && <span className="text-xs text-ink-muted">{l.cardholder}</span>}
              </span>
              {onToggle && (
                <label className="flex items-center gap-2 text-xs text-ink-muted">
                  <input
                    type="checkbox"
                    checked={isFlipped}
                    onChange={() => onToggle(l.lineNo)}
                    aria-label={`Flip the sign of line ${l.lineNo}`}
                  />
                  Flip sign
                </label>
              )}
            </span>
            <Amount cents={cents} className="shrink-0" />
          </li>
        )
      })}
    </ul>
  )
}
