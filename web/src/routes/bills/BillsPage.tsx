import { useMemo, useState } from 'react'
import { useCategoryIndex } from '../../api/hooks/categories'
import { usePersons } from '../../api/hooks/household'
import { type Recurring, useBills, useUpdateRecurring } from '../../api/hooks/insights'
import { Amount } from '../../components/Amount'
import { Banner } from '../../components/Banner'
import { Chip } from '../../components/Chip'
import { EmptyState, PageHeader } from '../../components/EmptyState'
import { Icon } from '../../components/Icon'
import { PersonAvatar } from '../../components/PersonAvatar'
import { Ring } from '../../components/Ring'
import { Sheet } from '../../components/Sheet'
import { btn, card, ErrorLine, Loading } from '../../components/ui'
import { WhoFilter } from '../../components/WhoFilter'
import { shortDate, today } from '../../lib/dates'
import { formatDollars, formatMoney } from '../../lib/money'
import { useMonthAndWho } from '../../lib/useMonthAndWho'
import { Agenda, Calendar, Monogram } from './Calendar'
import { CADENCE, group, headsUp, lockedShare, perYear } from './model'

const $ = (c: number) => formatDollars(c, { sign: 'abs' })
const PER = {
  weekly: 'wk',
  biweekly: '2wk',
  monthly: 'mo',
  quarterly: 'qtr',
  yearly: 'yr',
} as const
const $2 = (c: number) => formatMoney(c, { sign: 'abs' })

export function BillsPage() {
  const { who, setWho } = useMonthAndWho()
  const q = useBills(who)
  const { index } = useCategoryIndex()
  const [managing, setManaging] = useState<Recurring>()
  const b = q.data
  const g = useMemo(() => (b ? group(b) : undefined), [b])
  const upcoming = useMemo(() => {
    const live = new Set([...(g?.fixed ?? []), ...(g?.subs ?? [])].map((s) => s.id))
    return (b?.upcoming ?? []).filter((u) => live.has(u.seriesId))
  }, [b, g])
  const now = today()

  return (
    <>
      <PageHeader title="Bills &amp; subscriptions" />
      {b && g ? (
        <>
          <div className="mb-4 flex flex-wrap items-center gap-3">
            <WhoFilter value={who} onChange={setWho} />
          </div>
          {g.fixed.length + g.subs.length + g.setAside.length === 0 ? (
            <EmptyState icon="receipt" title="No bills detected">
              Repeating charges and subscriptions appear after a few months of statements.
            </EmptyState>
          ) : (
            <div className="grid grid-cols-1 gap-4">
              <Reactivated g={g} onManage={setManaging} />
              <HeadsUp g={g} />
              <section className={card} aria-labelledby="bills-next">
                <h2
                  id="bills-next"
                  className="mb-3 flex items-center gap-2 font-serif text-lg font-semibold"
                >
                  <Icon name="cal" className="size-5 text-brand" />
                  Next 30 days
                  <span className="ml-auto font-sans">
                    <Chip icon="receipt">{$(upcoming.reduce((s, u) => s + u.cents, 0))} due</Chip>
                  </span>
                </h2>
                {upcoming.length === 0 ? (
                  <p className="text-sm text-ink-muted">Nothing is due in the next 30 days.</p>
                ) : (
                  <>
                    <Agenda now={now} items={upcoming} index={index} />
                    <details className="group mt-3">
                      <summary className="flex h-9 cursor-pointer list-none items-center gap-2 text-sm font-medium text-brand">
                        <Icon
                          name="chevR"
                          className="size-4 transition-transform group-open:rotate-90"
                        />
                        Show as a calendar
                      </summary>
                      <div className="mt-2">
                        <Calendar now={now} items={upcoming} index={index} />
                      </div>
                    </details>
                  </>
                )}
              </section>
              <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
                <SeriesList
                  id="bills-fixed"
                  icon="home"
                  title="Fixed bills"
                  total={b.fixedMonthlyCents}
                  list={g.fixed}
                  empty="No fixed bills found yet."
                  now={now}
                  onManage={setManaging}
                />
                <SeriesList
                  id="bills-subs"
                  icon="repeat"
                  title="Subscriptions"
                  total={b.subscriptionsMonthlyCents}
                  list={g.subs}
                  empty="No subscriptions found yet."
                  now={now}
                  onManage={setManaging}
                />
              </div>
              <details className="group">
                <summary className="flex h-10 cursor-pointer list-none items-center gap-2 rounded-md px-2 text-sm font-medium text-brand hover:bg-surface-2">
                  <Icon name="chevR" className="size-4 transition-transform group-open:rotate-90" />
                  How your month splits
                </summary>
                <div className="mt-2">
                  <Summary b={b} />
                </div>
              </details>
              <SetAside list={g.setAside} />
            </div>
          )}
        </>
      ) : (
        <Loading query={q} />
      )}
      <ManageSheet series={managing} onClose={() => setManaging(undefined)} />
    </>
  )
}

/* ---------- summary ---------- */

function Summary({ b }: { b: NonNullable<ReturnType<typeof useBills>['data']> }) {
  const locked = b.fixedMonthlyCents + b.subscriptionsMonthlyCents
  const share = lockedShare(b)
  const { fixedCents, subscriptionsCents, flexibleCents } = b.split
  const total = fixedCents + subscriptionsCents + Math.max(0, flexibleCents)
  const label = `Fixed ${$(fixedCents)}, subscriptions ${$(subscriptionsCents)}, flexible ${$(flexibleCents)}`
  return (
    <div className="grid grid-cols-1 gap-4 md:grid-cols-3">
      <section className={card} aria-label="Locked in each month">
        <div className="flex items-center gap-4">
          {share !== undefined && (
            <Ring
              value={share}
              size={104}
              label={`${Math.round(share * 100)}% of steady income is locked in`}
              color="var(--cat-1)"
            >
              <span className="text-center font-serif text-xl font-semibold leading-none">
                {Math.round(share * 100)}%
                <small className="block font-sans text-[11px] font-normal text-ink-muted">
                  of income
                </small>
              </span>
            </Ring>
          )}
          <div>
            <span className="flex items-center gap-1.5 text-[13px] text-ink-muted">
              <Icon name="receipt" className="size-4" />
              Locked in each month
            </span>
            <span className="block font-serif text-[28px] font-semibold leading-9 tabular-nums">
              {$(locked)}
            </span>
            <span className="text-[13px] text-ink-muted">before you buy a thing</span>
          </div>
        </div>
      </section>
      <section className={card} aria-label="Subscriptions per year">
        <span className="flex items-center gap-1.5 text-[13px] text-ink-muted">
          <Icon name="repeat" className="size-4" />
          Subscriptions
        </span>
        <span className="block font-serif text-[28px] font-semibold leading-9 tabular-nums">
          {$(b.subscriptionsMonthlyCents * 12)}
          <span className="font-sans text-sm font-normal text-ink-muted"> /yr</span>
        </span>
        <span className="text-[13px] text-ink-muted">{$(b.subscriptionsMonthlyCents)} a month</span>
      </section>
      <section className={card} aria-label="Where the month went">
        <span className="flex items-center gap-1.5 text-[13px] text-ink-muted">
          <Icon name="wallet" className="size-4" />
          {monthWord(b.split.month)} split
        </span>
        {total > 0 ? (
          <div
            role="img"
            aria-label={label}
            className="mt-3 flex h-3 overflow-hidden rounded-full bg-surface-2"
          >
            <i style={{ flex: fixedCents, background: 'var(--cat-1)' }} />
            <i style={{ flex: subscriptionsCents, background: 'var(--cat-5)' }} />
            <i
              style={{
                flex: Math.max(0, flexibleCents),
                boxShadow: 'inset 0 0 0 1px var(--border-strong)',
              }}
            />
          </div>
        ) : (
          <p className="mt-2 text-sm text-ink-muted">No spending that month.</p>
        )}
        <ul className="mt-3 flex flex-wrap gap-x-4 gap-y-1 text-[13px]">
          <Key color="var(--cat-1)" text={`Fixed ${$(fixedCents)}`} />
          <Key color="var(--cat-5)" text={`Subs ${$(subscriptionsCents)}`} />
          <Key color="var(--surface-2)" ring text={`Flexible ${$(flexibleCents)}`} />
        </ul>
      </section>
    </div>
  )
}

const monthWord = (m: string) =>
  new Date(Date.UTC(Number(m.slice(0, 4)), Number(m.slice(5, 7)) - 1, 1)).toLocaleString('en-CA', {
    month: 'long',
    timeZone: 'UTC',
  })

function Key({ color, text, ring }: { color: string; text: string; ring?: boolean }) {
  return (
    <li className="flex items-center gap-1.5">
      <i
        className="size-2.5 rounded-sm"
        style={{
          background: color,
          boxShadow: ring ? 'inset 0 0 0 1px var(--border-strong)' : undefined,
        }}
      />
      {text}
    </li>
  )
}

/* ---------- heads up ---------- */

/** A cancelled subscription that charged again: the one thing here that costs money. */
function Reactivated({
  g,
  onManage,
}: {
  g: ReturnType<typeof group>
  onManage: (s: Recurring) => void
}) {
  const list = [...g.fixed, ...g.subs].filter((s) => s.reactivated)
  return (
    <>
      {list.map((s) => (
        <Banner
          key={s.id}
          tone="warn"
          title={`${s.name} charged you again after you cancelled it`}
          action={
            <button type="button" className={btn} onClick={() => onManage(s)}>
              Review
            </button>
          }
        >
          {$2(s.amountCents)} on {shortDate(s.lastOn)}. If you did cancel, it may need cancelling
          again with them.
        </Banner>
      ))}
    </>
  )
}

function HeadsUp({ g }: { g: ReturnType<typeof group> }) {
  const update = useUpdateRecurring()
  const items = headsUp(g).filter((h) => h.type !== 'reactivated')
  if (items.length === 0) return null
  return (
    <section className={card} aria-labelledby="bills-heads">
      <h2
        id="bills-heads"
        className="mb-3 flex items-center gap-2 font-serif text-lg font-semibold"
      >
        <Icon name="alert" className="size-5 text-warn" />
        Heads up
      </h2>
      <ul className="flex flex-wrap gap-2">
        {items.map((h) => (
          <li key={`${h.type}-${h.s.id}`}>
            {h.type === 'price' && (
              <Chip tone={h.cents > 0 ? 'warn' : 'good'} icon={h.cents > 0 ? 'up' : 'down'}>
                {h.s.name} {h.cents > 0 ? '+' : '\u2212'}
                {$2(Math.abs(h.cents))}
              </Chip>
            )}
            {h.type === 'new' && (
              <Chip tone="brand" icon="bolt">
                New: {h.s.name} {$2(h.s.amountCents)}/{PER[h.s.cadence]}
              </Chip>
            )}
            {h.type === 'missed' && (
              <span className="inline-flex items-center gap-1 rounded-full bg-surface-2 pl-2.5 text-[13px] font-medium">
                <Icon name="pause" className="size-3.5" />
                {h.s.name} stopped?
                <button
                  type="button"
                  className="ml-1 h-7 rounded-full px-2.5 text-brand hover:bg-brand-soft"
                  disabled={update.isPending}
                  onClick={() => update.mutate({ id: h.s.id, status: 'cancelled' })}
                >
                  Mark cancelled
                </button>
              </span>
            )}
          </li>
        ))}
      </ul>
      <ErrorLine error={update.error} />
    </section>
  )
}

/* ---------- lists ---------- */

function SeriesList({
  id,
  icon,
  title,
  total,
  list,
  empty,
  now,
  onManage,
}: {
  id: string
  icon: 'home' | 'repeat'
  title: string
  total: number
  list: Recurring[]
  empty: string
  now: string
  onManage: (s: Recurring) => void
}) {
  const { index } = useCategoryIndex()
  const persons = usePersons()
  const many = (persons.data?.length ?? 0) > 1
  return (
    <section className={card} aria-labelledby={id}>
      <h2 id={id} className="mb-2 flex items-center gap-2 font-serif text-lg font-semibold">
        <Icon name={icon} className="size-5 text-brand" />
        {title}
        <span className="ml-auto font-serif text-lg tabular-nums">{$(total)}/mo</span>
      </h2>
      {list.length === 0 ? (
        <p className="text-sm text-ink-muted">{empty}</p>
      ) : (
        <ul className="divide-y divide-border">
          {list.map((s) => (
            <li key={s.id}>
              <button
                type="button"
                aria-haspopup="dialog"
                onClick={() => onManage(s)}
                className="flex w-full items-center gap-3 rounded-md py-2.5 text-left hover:bg-surface-2 focus-visible:outline-2 focus-visible:outline-brand"
              >
                <Monogram name={s.name} color={index.color(s.categoryId)} className="size-9" />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm font-medium">{s.name}</span>
                  <span className="flex flex-wrap items-center gap-x-2 gap-y-1 text-[13px] text-ink-muted">
                    {many && s.personId && (
                      <PersonAvatar personId={s.personId} className="size-5" />
                    )}
                    <span>
                      {CADENCE[s.cadence]} ·{' '}
                      {s.missed ? (
                        <span className="font-medium text-warn">
                          expected {shortDate(s.nextOn, now)}
                        </span>
                      ) : (
                        `next ${shortDate(s.nextOn, now)}`
                      )}
                    </span>
                    {s.reactivated && (
                      <Chip tone="warn" icon="alert">
                        Back after cancelling
                      </Chip>
                    )}
                    {s.changeCents ? (
                      <Chip
                        tone={s.changeCents > 0 ? 'warn' : 'good'}
                        icon={s.changeCents > 0 ? 'up' : 'down'}
                      >
                        {s.changeCents > 0 ? '+' : '\u2212'}
                        {$2(Math.abs(s.changeCents))}
                        {s.changedOn && ` since ${shortDate(s.changedOn, now)}`}
                      </Chip>
                    ) : null}
                    {s.isNew && (
                      <Chip tone="brand" icon="bolt">
                        New
                      </Chip>
                    )}
                    {s.minCents !== s.maxCents && (
                      <span>
                        range {$(s.minCents)} to {$(s.maxCents)}
                      </span>
                    )}
                  </span>
                </span>
                <span className="text-right">
                  <Amount cents={-s.amountCents} className="block text-[15px] font-semibold" />
                  <span className="block text-[13px] tabular-nums text-ink-muted">
                    {$(perYear(s))}/yr
                  </span>
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

/** Cancelled and dismissed series, so a mis-tap can be undone. */
function SetAside({ list }: { list: Recurring[] }) {
  const update = useUpdateRecurring()
  if (list.length === 0) return null
  return (
    <details className={`${card} group`}>
      <summary className="flex cursor-pointer list-none items-center gap-2 text-sm font-medium">
        <Icon name="chevR" className="size-4 transition-transform group-open:rotate-90" />
        Cancelled or not recurring ({list.length})
      </summary>
      <ul className="mt-3 divide-y divide-border">
        {list.map((s) => (
          <li key={s.id} className="flex items-center gap-3 py-2">
            <span className="min-w-0 flex-1">
              <span className="block truncate text-sm font-medium">{s.name}</span>
              <span className="text-[13px] text-ink-muted">
                {s.status === 'cancelled' ? 'Marked cancelled' : 'Marked not recurring'}
              </span>
            </span>
            <button
              type="button"
              className={btn}
              disabled={update.isPending}
              aria-label={`Restore ${s.name}`}
              onClick={() => update.mutate({ id: s.id, status: 'active' })}
            >
              Restore
            </button>
          </li>
        ))}
      </ul>
      <ErrorLine error={update.error} />
    </details>
  )
}

/* ---------- actions ---------- */

function ManageSheet({ series, onClose }: { series?: Recurring; onClose: () => void }) {
  const update = useUpdateRecurring()
  const act = (body: Omit<Parameters<typeof update.mutate>[0], 'id'>) =>
    series &&
    update.mutate(
      { id: series.id, ...body },
      {
        onSuccess: () => {
          update.reset()
          onClose()
        },
      },
    )
  const sub = series?.kind === 'subscription'
  return (
    <Sheet open={!!series} onClose={onClose} title={series?.name ?? ''}>
      {series && (
        <>
          <p className="text-sm text-ink-muted">
            {$2(series.amountCents)} {CADENCE[series.cadence].toLowerCase()}, last charged{' '}
            {shortDate(series.lastOn)}.
            {series.reactivated && ' It was marked cancelled, then charged again.'}
          </p>
          <div className="flex flex-col gap-2">
            <button
              type="button"
              className={`${btn} justify-start text-left`}
              disabled={update.isPending}
              onClick={() => act({ status: 'cancelled' })}
            >
              <Icon name="pause" className="mr-2 inline size-4 align-[-3px]" />
              {series.reactivated ? 'Cancel it again' : 'Mark cancelled'}
            </button>
            {series.reactivated && (
              <button
                type="button"
                className={btn}
                disabled={update.isPending}
                onClick={() => act({ status: 'active' })}
              >
                <Icon name="check" className="mr-2 inline size-4 align-[-3px]" />
                It is active again, dismiss the alert
              </button>
            )}
            <button
              type="button"
              className={btn}
              disabled={update.isPending}
              onClick={() => act({ status: 'dismissed' })}
            >
              <Icon name="close" className="mr-2 inline size-4 align-[-3px]" />
              Not recurring
            </button>
            <button
              type="button"
              className={btn}
              disabled={update.isPending}
              onClick={() => act({ kind: sub ? 'bill' : 'subscription' })}
            >
              <Icon name="repeat" className="mr-2 inline size-4 align-[-3px]" />
              {sub ? 'Move to fixed bills' : 'Move to subscriptions'}
            </button>
          </div>
          <ErrorLine error={update.error} />
        </>
      )}
    </Sheet>
  )
}
