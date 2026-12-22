import type { HomeSummary } from '../../api/hooks/insights'
import { Chip } from '../../components/Chip'
import { Icon } from '../../components/Icon'
import { card } from '../../components/ui'
import { daysInMonth, monthName } from '../../lib/dates'
import { formatDollars } from '../../lib/money'

const $ = (c: number) => formatDollars(c, { sign: 'abs' })

/**
 * Spending against what is usual. A complete month is the total against the usual month,
 * nothing projected. An incomplete one adds "usual by today" and where it is heading.
 */
export function PaceCard({ home, streak }: { home: HomeSummary; streak: number }) {
  const { pace, out, complete, month } = home
  const spent = complete ? out.cents : pace.spentCents
  const usualMonth = pace.usualMonthCents
  const byDay = complete ? undefined : pace.usualByDayCents
  const projected = complete ? undefined : pace.projectedCents
  const ref = complete ? usualMonth : byDay
  const diff = ref !== undefined ? ref - spent : undefined
  const scale = Math.max(spent, usualMonth ?? 0, projected ?? 0, byDay ?? 0, 1) * 1.08
  const pct = (n: number) => `${Math.min(100, Math.max(0, (n / scale) * 100))}%`

  const parts = [`Spent ${$(spent)}`]
  if (byDay !== undefined) parts.push(`usual by today ${$(byDay)}`)
  if (usualMonth !== undefined) parts.push(`usual month ${$(usualMonth)}`)
  if (projected !== undefined) parts.push(`on track for ${$(projected)}`)

  return (
    <section className={card} aria-label="Pace">
      <div className="flex flex-wrap items-end gap-x-4 gap-y-2">
        <div>
          <span className="flex items-center gap-1.5 text-[13px] text-ink-muted">
            <Icon name="cal" className="size-4" />
            {monthName(month)} ·{' '}
            {complete ? 'full month' : `day ${pace.day} of ${daysInMonth(month)}`}
          </span>
          <span className="font-serif text-[40px] font-semibold leading-[44px] tabular-nums">
            {spent < 0 ? formatDollars(-spent) : $(spent)}
          </span>
        </div>
        <div className="flex flex-wrap gap-2 pb-1.5">
          {diff !== undefined && (
            <Chip tone={diff >= 0 ? 'good' : 'warn'} icon={diff >= 0 ? 'check' : 'alert'}>
              {$(Math.abs(diff))} {diff >= 0 ? 'under' : 'over'} {complete ? 'usual' : 'pace'}
            </Chip>
          )}
          {complete && streak >= 2 && (
            <Chip tone="brand" icon="flame">
              {streak}-month streak
            </Chip>
          )}
        </div>
      </div>

      {usualMonth !== undefined || byDay !== undefined ? (
        <>
          <div
            role="img"
            aria-label={parts.join('; ')}
            className="relative mt-5 h-5 rounded-sm bg-surface-2"
          >
            {projected !== undefined && (
              <i
                className="absolute inset-y-0 left-0 rounded-sm"
                style={{
                  width: pct(projected),
                  background:
                    'repeating-linear-gradient(135deg, var(--brand-soft) 0 5px, transparent 5px 9px)',
                  outline: '1px dashed var(--brand)',
                  outlineOffset: '-1px',
                }}
              />
            )}
            <i
              className="absolute inset-y-0 left-0 rounded-sm bg-brand"
              style={{ width: pct(Math.max(spent, 0)) }}
            />
            {byDay !== undefined && (
              <b
                aria-hidden="true"
                className="absolute -inset-y-1.5 w-0.5 rounded-sm bg-ink"
                style={{ left: pct(byDay) }}
              />
            )}
            {usualMonth !== undefined && (
              <b
                aria-hidden="true"
                className="absolute -inset-y-1.5 w-0.5 rounded-sm bg-border-strong"
                style={{ left: pct(usualMonth) }}
              />
            )}
          </div>
          <ul className="mt-3 flex flex-wrap gap-x-5 gap-y-1 text-[13px] text-ink-muted">
            <Key swatch="bg-brand">spent</Key>
            {byDay !== undefined && <Key swatch="bg-ink">usual by today {$(byDay)}</Key>}
            {usualMonth !== undefined && (
              <Key swatch="bg-border-strong">usual month {$(usualMonth)}</Key>
            )}
            {projected !== undefined && (
              <Key swatch="bg-brand-soft">on track for {$(projected)}</Key>
            )}
          </ul>
        </>
      ) : (
        <p className="mt-4 text-[13px] text-ink-muted">
          Your usual month appears after two full months of statements.
        </p>
      )}
    </section>
  )
}

function Key({ swatch, children }: { swatch: string; children: React.ReactNode }) {
  return (
    <li className="flex items-center gap-1.5">
      <i aria-hidden="true" className={`inline-block h-2.5 w-2.5 rounded-sm ${swatch}`} />
      {children}
    </li>
  )
}
