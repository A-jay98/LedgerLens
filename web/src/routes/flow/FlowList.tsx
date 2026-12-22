import { CategoryIcon } from '../../components/CategoryIcon'
import { Meter } from '../../components/Meter'
import { formatDollars } from '../../lib/money'
import type { Row } from './graph'

/** The same numbers as the diagram, as a list: the phone view and the text alternative. */
export function FlowList({
  rows,
  total,
  onDrill,
}: {
  rows: Row[]
  total: number
  onDrill: (id: string) => void
}) {
  return (
    <ul className="m-0 list-none divide-y divide-border p-0">
      {rows.map((r) => {
        const pct = total > 0 ? Math.round((r.cents / total) * 100) : 0
        const text = `${r.name}: ${formatDollars(r.cents, { sign: 'signed' })}, ${pct}% of spending`
        return (
          <li key={r.id}>
            <button
              disabled={r.direct}
              type="button"
              onClick={() => onDrill(r.id)}
              aria-label={`${text}. Show transactions`}
              className="grid w-full grid-cols-[2rem_1fr_auto] items-center gap-x-3 gap-y-1 py-3 text-left hover:bg-surface-2 disabled:cursor-default disabled:hover:bg-transparent"
            >
              <CategoryIcon icon={r.icon} color={r.color} />
              <span className="truncate font-medium">{r.name}</span>
              <span className="tabular-nums">{formatDollars(r.cents, { sign: 'signed' })}</span>
              <span />
              <Meter value={Math.max(0, r.cents)} max={total} color={r.color} label={text} />
              <span className="w-10 text-right text-xs text-ink-muted tabular-nums">{pct}%</span>
            </button>
          </li>
        )
      })}
    </ul>
  )
}
