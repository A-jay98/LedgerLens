import { Amount } from '../../components/Amount'
import { Icon } from '../../components/Icon'
import type { CategoryIndex } from '../../lib/categories'
import { dayHeading, daysBetween, shortDate, weekday } from '../../lib/dates'
import { formatDollars } from '../../lib/money'
import { calendarCells, monogram } from './model'
import type { UpcomingCharge } from './types'

const $ = (c: number) => formatDollars(c, { sign: 'abs' })

export function Monogram({
  name,
  color,
  className = 'size-8',
}: {
  name: string
  color: string
  className?: string
}) {
  return (
    <span
      aria-hidden="true"
      className={`grid shrink-0 place-items-center rounded-md font-mono text-[13px] font-semibold ${className}`}
      style={{
        background: `color-mix(in srgb, ${color} 16%, var(--surface))`,
        color: `color-mix(in srgb, ${color} 75%, var(--ink))`,
      }}
    >
      {monogram(name)}
    </span>
  )
}

const DOW = [
  ['S', 'Sunday'],
  ['M', 'Monday'],
  ['T', 'Tuesday'],
  ['W', 'Wednesday'],
  ['T', 'Thursday'],
  ['F', 'Friday'],
  ['S', 'Saturday'],
] as const

/** A month grid from the week of `now` to 30 days ahead (tablets and up). */
export function Calendar({
  now,
  items,
  index,
}: {
  now: string
  items: UpcomingCharge[]
  index: CategoryIndex
}) {
  const cells = calendarCells(now)
  const weeks = Array.from({ length: cells.length / 7 }, (_, i) => cells.slice(i * 7, i * 7 + 7))
  return (
    <div className="hidden md:block" data-testid="bills-calendar">
      <table
        aria-label="Next 30 days"
        className="w-full table-fixed border-separate border-spacing-1"
      >
        <thead>
          <tr>
            {DOW.map(([short, long]) => (
              <th
                key={long}
                scope="col"
                className="pb-1 text-center text-xs font-semibold text-ink-muted"
              >
                <abbr title={long} className="no-underline">
                  {short}
                </abbr>
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {weeks.map((w) => (
            <tr key={w[0]?.date}>
              {w.map((c) => {
                const on = items.filter((u) => u.on === c.date)
                const inWindow = c.offset >= 0 && c.offset <= 30
                const total = on.reduce((s, u) => s + u.cents, 0)
                return (
                  <td
                    key={c.date}
                    className={`h-[76px] rounded-md border p-1.5 align-top text-xs ${
                      c.offset === 0 ? 'border-brand bg-brand-soft' : 'border-border bg-surface'
                    } ${inWindow ? '' : 'opacity-45'}`}
                  >
                    <span className="sr-only">
                      {`${weekday(c.date)}, ${shortDate(c.date)}${c.offset === 0 ? ', today' : ''}${
                        on.length ? `: ${on.map((u) => `${u.name} ${$(u.cents)}`).join(', ')}` : ''
                      }`}
                    </span>
                    <span aria-hidden="true" className="flex h-full flex-col gap-1">
                      <span className="flex items-center justify-between font-medium">
                        <span>{c.day === 1 ? shortDate(c.date) : c.day}</span>
                        {c.offset === 0 && (
                          <span className="text-[11px] font-semibold text-brand">Today</span>
                        )}
                      </span>
                      <span className="flex flex-wrap gap-0.5">
                        {on.slice(0, 3).map((u) => (
                          <Monogram
                            key={u.seriesId}
                            name={u.name}
                            color={index.color(u.categoryId)}
                            className="size-5 !text-[11px]"
                          />
                        ))}
                        {on.length > 3 && (
                          <span className="text-[11px] text-ink-muted">+{on.length - 3}</span>
                        )}
                      </span>
                      {on.length > 0 && (
                        <span className="mt-auto font-semibold tabular-nums">{$(total)}</span>
                      )}
                    </span>
                  </td>
                )
              })}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

/** The same charges as an agenda, for phones. */
export function Agenda({
  now,
  items,
  index,
}: {
  now: string
  items: UpcomingCharge[]
  index: CategoryIndex
}) {
  const rows = [...items].sort((a, b) => a.on.localeCompare(b.on))
  const days = [...new Set(rows.map((r) => r.on))]
  return (
    <div className="md:hidden" data-testid="bills-agenda">
      {days.map((d) => (
        <section key={d} aria-label={dayHeading(d, now)} className="mb-3 last:mb-0">
          <h3 className="mb-1 flex items-center gap-1.5 text-[13px] font-semibold text-ink-muted">
            <Icon name="cal" className="size-3.5" />
            {dayHeading(d, now)}
            {daysBetween(now, d) > 1 && ` · in ${daysBetween(now, d)}d`}
          </h3>
          <ul className="divide-y divide-border">
            {rows
              .filter((r) => r.on === d)
              .map((r) => (
                <li key={`${r.seriesId}-${r.on}`} className="flex items-center gap-3 py-2">
                  <Monogram name={r.name} color={index.color(r.categoryId)} />
                  <span className="min-w-0 flex-1 truncate text-sm font-medium">{r.name}</span>
                  <Amount cents={-r.cents} className="text-sm font-semibold" />
                </li>
              ))}
          </ul>
        </section>
      ))}
    </div>
  )
}
