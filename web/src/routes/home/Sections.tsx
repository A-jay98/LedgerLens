import { Link } from 'react-router'
import type { HomeSummary } from '../../api/hooks/insights'
import { Amount } from '../../components/Amount'
import { CategoryIcon } from '../../components/CategoryIcon'
import { Chip } from '../../components/Chip'
import { Icon } from '../../components/Icon'
import { Meter } from '../../components/Meter'
import { card } from '../../components/ui'
import type { CategoryIndex } from '../../lib/categories'
import { daysBetween, shortDate, today } from '../../lib/dates'
import { formatDollars } from '../../lib/money'

const $ = (c: number) => formatDollars(c, { sign: 'abs' })

function catInfo(index: CategoryIndex, id?: string) {
  const c = id ? index.byId.get(id) : undefined
  return {
    name: c?.name ?? 'Uncategorised',
    icon: c?.icon ?? 'dots',
    color: index.color(id),
  }
}

export function CategoryMeters({
  home,
  index,
  flowQuery,
}: {
  home: HomeSummary
  index: CategoryIndex
  flowQuery: string
}) {
  if (home.categories.length === 0) return null
  const biggest = Math.max(...home.categories.map((c) => c.cents), 1)
  return (
    <section className={card} aria-labelledby="home-cats">
      <h2 id="home-cats" className="mb-4 flex items-center gap-2 font-serif text-lg font-semibold">
        <Icon name="target" className="size-5 text-brand" />
        Categories
        {!home.complete && (
          <span className="ml-auto font-sans text-[13px] font-normal text-ink-muted">
            line = usual by today
          </span>
        )}
      </h2>
      <ul className="grid gap-x-6 gap-y-3 md:grid-cols-2 xl:grid-cols-3">
        {home.categories.map((c) => {
          const cat = catInfo(index, c.categoryId)
          // Without a usual the bar shows the share of the biggest category instead.
          const max = c.usualCents ?? biggest
          const tick = home.complete ? undefined : c.usualByDayCents
          const over = tick !== undefined && c.cents > tick
          const to = c.categoryId
            ? `/flow?${flowQuery}${flowQuery ? '&' : ''}focus=${c.categoryId}`
            : '/review'
          return (
            <li key={c.categoryId ?? 'none'}>
              <Link
                to={to}
                className="block rounded-md p-2 hover:bg-surface-2 focus-visible:outline-2 focus-visible:outline-brand"
              >
                <span className="mb-2 flex items-center gap-3">
                  <CategoryIcon icon={cat.icon} color={cat.color} />
                  <span className="min-w-0 flex-1 truncate text-sm font-medium">{cat.name}</span>
                  {over && (
                    <span className="text-warn" role="img" aria-label="Ahead of usual pace">
                      <Icon name="up" className="size-4" />
                    </span>
                  )}
                  <Amount cents={-c.cents} whole className="text-[15px] font-semibold" />
                </span>
                <Meter
                  value={Math.max(0, c.cents)}
                  max={max}
                  usual={tick}
                  color={cat.color}
                  label={`${cat.name}: ${$(c.cents)} spent${
                    c.usualCents !== undefined ? `, ${$(c.usualCents)} usual` : ''
                  }`}
                />
              </Link>
            </li>
          )
        })}
      </ul>
    </section>
  )
}

export function Upcoming({ home, index }: { home: HomeSummary; index: CategoryIndex }) {
  const now = today()
  const rows = home.upcoming
    .map((u) => ({ ...u, days: daysBetween(now, u.on) }))
    .filter((u) => u.days >= 0 && u.days <= 14)
    .sort((a, b) => a.days - b.days)
  if (rows.length === 0) return null
  const total = rows.reduce((s, r) => s + r.cents, 0)
  return (
    <section className={card} aria-labelledby="home-next">
      <h2 id="home-next" className="mb-3 flex items-center gap-2 font-serif text-lg font-semibold">
        <Icon name="cal" className="size-5 text-brand" />
        Next 2 weeks
        <Link to="/bills" className="ml-auto font-sans text-[13px] font-medium text-brand">
          All bills
        </Link>
      </h2>
      <ul className="divide-y divide-border">
        {rows.map((r) => {
          const cat = catInfo(index, r.categoryId)
          return (
            <li key={`${r.seriesId}-${r.on}`} className="flex items-center gap-3 py-2">
              <CategoryIcon icon={cat.icon} color={cat.color} className="size-8" />
              <span className="min-w-0 flex-1">
                <span className="block truncate text-sm font-medium">{r.name}</span>
                <span className="text-[13px] text-ink-muted">
                  {shortDate(r.on)}
                  {r.days <= 3 && ` · ${r.days === 0 ? 'today' : `in ${r.days}d`}`}
                </span>
              </span>
              <Amount cents={-r.cents} className="text-sm font-semibold" />
            </li>
          )
        })}
      </ul>
      <div className="mt-3">
        <Chip icon="receipt">{$(total)} due</Chip>
      </div>
    </section>
  )
}

const WIN_TEXT = {
  lowest_in_months: (n?: number) => (n ? `Lowest in ${n} months` : 'Lowest in a while'),
  streak_under_usual: (n?: number) => (n ? `${n} months under usual` : 'Under usual again'),
  under_usual: () => 'Under usual',
} as const

export function Wins({ home, index }: { home: HomeSummary; index: CategoryIndex }) {
  // The API only sends wins for complete months; nothing to show otherwise.
  if (!home.complete || home.wins.length === 0) return null
  return (
    <section className={card} aria-labelledby="home-wins">
      <h2 id="home-wins" className="mb-3 flex items-center gap-2 font-serif text-lg font-semibold">
        <Icon name="trophy" className="size-5 text-brand" />
        Wins
      </h2>
      <ul className="divide-y divide-border">
        {home.wins.map((w) => {
          const cat = catInfo(index, w.categoryId)
          return (
            <li key={`${w.categoryId}-${w.reason}`} className="flex items-center gap-3 py-2">
              <CategoryIcon icon={cat.icon} color={cat.color} className="size-8" />
              <span className="min-w-0 flex-1">
                <span className="block truncate text-sm font-medium">{cat.name}</span>
                <span className="text-[13px] text-ink-muted">{WIN_TEXT[w.reason](w.months)}</span>
              </span>
              <Chip tone="good" icon="down">
                {$(w.savedCents)}
              </Chip>
            </li>
          )
        })}
      </ul>
    </section>
  )
}

export function NeedsYou({ home }: { home: HomeSummary }) {
  const n = home.needsYou
  const items = [
    { n: n.review, to: '/review', icon: 'inbox', text: `${n.review} to review`, tone: 'warn' },
    {
      n: n.heldImports,
      to: '/statements',
      icon: 'upload',
      text: `${n.heldImports} ${n.heldImports === 1 ? 'import is' : 'imports are'} on hold`,
      tone: 'warn',
    },
    {
      n: n.dueStatements,
      to: '/statements',
      icon: 'upload',
      text: `${n.dueStatements} ${n.dueStatements === 1 ? 'statement' : 'statements'} due`,
      tone: 'warn',
    },
    {
      n: n.missedBills,
      to: '/bills',
      icon: 'alert',
      text: `${n.missedBills} missed ${n.missedBills === 1 ? 'charge' : 'charges'}`,
      tone: 'plain',
    },
  ] as const
  const shown = items.filter((i) => i.n > 0)
  if (shown.length === 0) return null
  return (
    <section className={card} aria-labelledby="home-needs">
      <h2 id="home-needs" className="mb-3 flex items-center gap-2 font-serif text-lg font-semibold">
        <Icon name="inbox" className="size-5 text-brand" />
        Needs you
      </h2>
      <div className="flex flex-wrap gap-2">
        {shown.map((i) => (
          <Link
            key={i.text}
            to={i.to}
            className="rounded-full focus-visible:outline-2 focus-visible:outline-brand"
          >
            <Chip tone={i.tone} icon={i.icon}>
              {i.text}
            </Chip>
          </Link>
        ))}
      </div>
    </section>
  )
}
