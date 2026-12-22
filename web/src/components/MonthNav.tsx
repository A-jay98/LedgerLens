import { addMonths, monthLabel } from '../lib/dates'
import { Icon } from './Icon'

/** Previous / next month around the label. `min` and `max` ("2026-11") stop the arrows. */
export function MonthNav({
  month,
  onChange,
  min,
  max,
}: {
  month: string
  onChange: (month: string) => void
  min?: string
  max?: string
}) {
  const prev = addMonths(month, -1)
  const next = addMonths(month, 1)
  const btn =
    'grid size-9 place-items-center rounded-md border border-border-strong hover:bg-surface-2 disabled:opacity-40 disabled:hover:bg-transparent'
  return (
    <nav aria-label="Month" className="inline-flex items-center gap-2">
      <button
        type="button"
        className={btn}
        aria-label={`Previous month, ${monthLabel(prev)}`}
        disabled={!!min && prev < min}
        onClick={() => onChange(prev)}
      >
        <Icon name="chevL" className="size-4" />
      </button>
      <span aria-live="polite" className="min-w-32 text-center font-serif text-lg font-semibold">
        {monthLabel(month)}
      </span>
      <button
        type="button"
        className={btn}
        aria-label={`Next month, ${monthLabel(next)}`}
        disabled={!!max && next > max}
        onClick={() => onChange(next)}
      >
        <Icon name="chevR" className="size-4" />
      </button>
    </nav>
  )
}
