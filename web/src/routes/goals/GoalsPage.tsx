import { useState } from 'react'
import { useCategoryIndex } from '../../api/hooks/categories'
import { type Goal, type Goals, type GoalWrite, useGoals, useSetGoal } from '../../api/hooks/goals'
import { usePersons } from '../../api/hooks/household'
import { useMonths } from '../../api/hooks/insights'
import { Banner } from '../../components/Banner'
import { CategoryIcon } from '../../components/CategoryIcon'
import { Chip } from '../../components/Chip'
import { PageHeader } from '../../components/EmptyState'
import { Icon } from '../../components/Icon'
import { MonthNav } from '../../components/MonthNav'
import { Ring } from '../../components/Ring'
import { btn, btnPrimary, card, ErrorLine, Loading } from '../../components/ui'
import { monthLabel, monthName } from '../../lib/dates'
import { useMonthAndWho } from '../../lib/useMonthAndWho'
import { DARE_STATUS, dareFraction, dareText } from '../story/model'
import { StoryCard } from '../story/StoryCard'
import { type Draft, draftOf, GoalEditor } from './GoalEditor'
import { BADGES, fraction, keptHits, nothingYet, offerable, STREAKS, usd } from './model'

export function GoalsPage() {
  const { month: urlMonth, setMonth } = useMonthAndWho()
  const q = useGoals(urlMonth)
  const months = useMonths()
  const [draft, setDraft] = useState<Draft>()
  const g = q.data
  const list = months.data?.months.map((m) => m.month) ?? []

  return (
    <>
      <PageHeader title="Goals" />
      {!g ? (
        <Loading query={q} />
      ) : (
        <>
          <div className="mb-4 flex flex-wrap items-center gap-3">
            <MonthNav
              month={g.month}
              onChange={setMonth}
              min={list[0]}
              max={list[list.length - 1]}
            />
            {months.data?.months.find((m) => m.month === g.month)?.complete === false && (
              <Chip tone="warn" icon="cal">
                Month in progress
              </Chip>
            )}
            <button
              type="button"
              className={`${btn} ml-auto`}
              onClick={() =>
                setDraft({
                  kind: g.goals.some((x) => x.kind === 'kept_pct') ? 'category_cap' : 'kept_pct',
                })
              }
            >
              <Icon name="plus" className="mr-1 inline size-4 align-[-3px]" />
              New goal
            </button>
          </div>
          <div className="grid grid-cols-1 gap-4">
            <StoryCard />
            {nothingYet(g) && g.keptHistory.length === 0 && <FirstRun />}
            <KeptCard g={g} onEdit={(goal) => setDraft(draftOf(goal))} onNew={setDraft} />
            <CapsCard g={g} onEdit={(goal) => setDraft(draftOf(goal))} onNew={setDraft} />
            <DaresCard g={g} />
            <BadgesCard g={g} />
            <details className="group">
              <summary className="flex h-10 cursor-pointer list-none items-center gap-2 rounded-md px-2 text-sm font-medium text-brand hover:bg-surface-2">
                <Icon name="chevR" className="size-4 transition-transform group-open:rotate-90" />
                Streaks and month on month
              </summary>
              <div className="mt-2 grid grid-cols-1 gap-4 lg:grid-cols-2">
                <StreaksCard g={g} />
                <ChangesCard g={g} />
              </div>
            </details>
          </div>
        </>
      )}
      <GoalEditor draft={draft} goals={g?.goals ?? []} onClose={() => setDraft(undefined)} />
    </>
  )
}

function FirstRun() {
  return (
    <Banner tone="ok" title="Your first complete month starts the scoreboard">
      Streaks, month-on-month moves and badges are counted on complete months, so for now every
      badge below is waiting for you. Goals you set now start working straight away.
    </Banner>
  )
}

function CardTitle({
  icon,
  children,
  aside,
}: {
  icon: 'dollar' | 'target' | 'flame' | 'trend' | 'trophy'
  children: string
  aside?: React.ReactNode
}) {
  return (
    <h2 className="mb-3 flex items-center gap-2 font-serif text-[20px] font-semibold">
      <Icon name={icon} className="size-5 text-brand" />
      {children}
      {aside && <span className="ml-auto font-sans text-sm font-normal">{aside}</span>}
    </h2>
  )
}

/* ---------- kept % ---------- */

function KeptCard({
  g,
  onEdit,
  onNew,
}: {
  g: Goals
  onEdit: (g: Goal) => void
  onNew: (d: Draft) => void
}) {
  const goal = g.goals.find((x) => x.kind === 'kept_pct')
  const suggestion = g.suggestions.find((x) => x.kind === 'kept_pct')
  const target = goal?.targetPct
  const hits = keptHits(g.keptHistory)
  const pct = goal?.actualPct

  return (
    <section className={card} aria-label="Kept share of income">
      <CardTitle
        icon="dollar"
        aside={
          goal && (
            <button type="button" className={btn} onClick={() => onEdit(goal)}>
              Edit
            </button>
          )
        }
      >
        {target ? `Keep ${target}% of what comes in` : 'Keep a share of what comes in'}
      </CardTitle>
      <div className="flex flex-wrap items-center gap-x-8 gap-y-4">
        {goal && (
          <Ring
            value={fraction(pct, target)}
            size={120}
            stroke={12}
            label={
              pct === undefined
                ? `No income yet in ${monthLabel(g.month)}, goal ${target}%`
                : `Kept ${pct}% of income in ${monthLabel(g.month)}, goal ${target}%`
            }
          >
            <div className="text-center leading-tight">
              <b className="font-serif text-[28px]">{pct === undefined ? '–' : `${pct}%`}</b>
              <small className="block text-xs text-ink-muted">
                {monthName(g.month, 'short')} · goal {target}%
              </small>
            </div>
          </Ring>
        )}
        <div className="min-w-0 flex-1 basis-64">
          {!goal && (
            <SuggestKept
              suggestion={suggestion}
              onNew={onNew}
              hasHistory={g.keptHistory.length > 0}
            />
          )}
          {g.keptHistory.length > 0 && (
            <>
              <p className="mb-2 text-xs font-semibold uppercase tracking-wide text-ink-muted">
                Last {g.keptHistory.length} complete months
              </p>
              <ul className="flex flex-wrap gap-3">
                {g.keptHistory.map((h) => (
                  <li key={h.month} className="grid justify-items-center gap-0.5">
                    <Ring
                      value={fraction(h.pct, target ?? 100)}
                      size={44}
                      stroke={6}
                      color={
                        h.hit === undefined
                          ? 'var(--ink-muted)'
                          : h.hit
                            ? 'var(--brand)'
                            : 'var(--warn)'
                      }
                      label={`${monthLabel(h.month)}: kept ${h.pct}%${h.hit ? ', goal met' : h.hit === false ? ', goal missed' : ''}`}
                    >
                      {h.hit ? (
                        <Icon name="check" className="size-4 text-brand" />
                      ) : (
                        <span className="text-[11px] font-medium">{h.pct}</span>
                      )}
                    </Ring>
                    <span className="text-xs text-ink-muted">{monthName(h.month, 'short')}</span>
                  </li>
                ))}
              </ul>
              {goal && (
                <p className="mt-3">
                  <Chip tone={hits > 0 ? 'good' : 'plain'} icon="trophy">
                    {hits} of {g.keptHistory.length} hit
                  </Chip>
                </p>
              )}
            </>
          )}
          {g.keptHistory.length === 0 && goal && (
            <p className="text-sm text-ink-muted">
              History appears once you have a complete month. Until then, the ring shows this month
              so far.
            </p>
          )}
        </div>
      </div>
    </section>
  )
}

function SuggestKept({
  suggestion,
  onNew,
  hasHistory,
}: {
  suggestion?: GoalWrite
  onNew: (d: Draft) => void
  hasHistory: boolean
}) {
  const set = useSetGoal()
  return (
    <div className="mb-4 flex flex-col items-start gap-2">
      {suggestion ? (
        <>
          <p className="text-sm">
            Based on your last months, <strong>keeping {suggestion.targetPct}%</strong> looks
            reachable.
          </p>
          <div className="flex gap-2">
            <button
              type="button"
              className={btnPrimary}
              disabled={set.isPending}
              onClick={() => set.mutate(suggestion)}
            >
              Keep {suggestion.targetPct}%
            </button>
            <button type="button" className={btn} onClick={() => onNew({ ...suggestion })}>
              Pick my own
            </button>
          </div>
          <ErrorLine error={set.error} />
        </>
      ) : (
        <>
          <p className="text-sm text-ink-muted">
            {hasHistory
              ? 'Pick a share of income to keep each month.'
              : 'Pick a share of income to keep each month. A suggestion appears after three complete months.'}
          </p>
          <button type="button" className={btnPrimary} onClick={() => onNew({ kind: 'kept_pct' })}>
            Set a goal
          </button>
        </>
      )}
    </div>
  )
}

/* ---------- caps ---------- */

function CapsCard({
  g,
  onEdit,
  onNew,
}: {
  g: Goals
  onEdit: (g: Goal) => void
  onNew: (d: Draft) => void
}) {
  const { index } = useCategoryIndex()
  const set = useSetGoal()
  const caps = g.goals.filter((x) => x.kind === 'category_cap')
  const offers = offerable(g.suggestions, g.goals, index).filter((s) => s.kind === 'category_cap')

  return (
    <section className={card} aria-label="Category caps">
      <CardTitle
        icon="target"
        aside={
          <button type="button" className={btn} onClick={() => onNew({ kind: 'category_cap' })}>
            Add a cap
          </button>
        }
      >
        {`${monthName(g.month)} caps`}
      </CardTitle>
      {caps.length === 0 ? (
        <p className="text-sm text-ink-muted">
          No caps yet. A cap is a monthly limit for one category; the ring fills as you spend.
        </p>
      ) : (
        <ul className="grid grid-cols-[repeat(auto-fill,minmax(130px,1fr))] gap-4">
          {caps.map((c) => {
            const cat = c.categoryId ? index.byId.get(c.categoryId) : undefined
            const color = index.color(c.categoryId)
            const spent = c.actualCents ?? 0
            const cap = c.targetCents ?? 0
            const over = spent > cap
            return (
              <li key={c.id} className="grid justify-items-center gap-1.5 text-center">
                <button
                  type="button"
                  onClick={() => onEdit(c)}
                  aria-label={`${index.path(c.categoryId)}: ${usd(spent)} of ${usd(cap)}${over ? ', over the cap' : ''}. Edit`}
                  className="rounded-full"
                >
                  <Ring
                    value={fraction(spent, cap)}
                    size={96}
                    stroke={9}
                    color={over ? 'var(--warn)' : color}
                    label={`${usd(spent)} of ${usd(cap)}`}
                  >
                    <div className="grid justify-items-center leading-tight">
                      <CategoryIcon icon={cat?.icon} color={color} className="size-7" />
                      <small
                        className={`mt-0.5 text-[11px] ${over ? 'font-semibold text-warn' : 'text-ink-muted'}`}
                      >
                        {over ? `${usd(spent - cap)} over` : `${usd(cap - spent)} left`}
                      </small>
                    </div>
                  </Ring>
                </button>
                <b className="text-sm">{cat?.name ?? 'Category'}</b>
                <span className="text-xs text-ink-muted">
                  {usd(spent)} / {usd(cap)}
                </span>
              </li>
            )
          })}
        </ul>
      )}
      {offers.length > 0 && (
        <div className="mt-5 border-t border-border pt-4">
          <p className="mb-2 text-xs font-semibold uppercase tracking-wide text-ink-muted">
            Suggested from your history · one tap to add
          </p>
          <ul className="flex flex-wrap gap-2">
            {offers.map((s) => (
              <li key={s.categoryId}>
                <button
                  type="button"
                  disabled={set.isPending}
                  onClick={() => set.mutate(s)}
                  className="inline-flex h-9 items-center gap-2 rounded-full border border-dashed border-border-strong bg-surface px-3 text-sm font-medium hover:bg-surface-2 disabled:opacity-50"
                >
                  <i
                    aria-hidden="true"
                    className="size-2 rounded-full"
                    style={{ background: index.color(s.categoryId) }}
                  />
                  <Icon name="plus" className="size-3.5" />
                  {`${index.byId.get(s.categoryId ?? '')?.name ?? 'Category'} ${usd(s.targetCents ?? 0)}`}
                </button>
              </li>
            ))}
          </ul>
          <ErrorLine error={set.error} />
        </div>
      )}
    </section>
  )
}

/* ---------- streaks ---------- */

function StreaksCard({ g }: { g: Goals }) {
  const hasCap = g.goals.some((x) => x.kind === 'category_cap')
  return (
    <section className={card} aria-label="Streaks">
      <CardTitle icon="flame">Streaks</CardTitle>
      <ul className="flex flex-col gap-4">
        {g.streaks.map((s) => {
          const meta = STREAKS[s.key]
          const shown = Math.min(s.current, s.target)
          return (
            <li key={s.key} className="flex items-center gap-3">
              <div className="min-w-0 flex-1">
                <span className="flex items-center gap-1.5 text-sm font-medium">
                  <Icon name={meta.icon} className="size-4 text-ink-muted" />
                  {meta.name}
                </span>
                <span
                  role="img"
                  aria-label={`${s.current} of ${s.target} months`}
                  className="mt-1.5 flex flex-wrap gap-1"
                >
                  {Array.from({ length: s.target }, (_, i) => (
                    <i
                      // biome-ignore lint/suspicious/noArrayIndexKey: fixed-length pips
                      key={i}
                      aria-hidden="true"
                      className={`grid size-5 place-items-center rounded-full border text-brand ${
                        i < shown
                          ? 'border-brand bg-brand-soft'
                          : i === shown
                            ? 'border-dashed border-brand'
                            : 'border-border bg-surface-2'
                      }`}
                    >
                      {i < shown && <Icon name="check" className="size-3" />}
                    </i>
                  ))}
                </span>
                {s.key === 'caps_kept' && !hasCap && (
                  <span className="mt-1 block text-xs text-ink-muted">{meta.empty}</span>
                )}
              </div>
              <b className="font-serif text-2xl">{s.current}</b>
            </li>
          )
        })}
      </ul>
    </section>
  )
}

/* ---------- month on month ---------- */

function ChangesCard({ g }: { g: Goals }) {
  const { index } = useCategoryIndex()
  return (
    <section className={card} aria-label="Month on month">
      <CardTitle icon="trend">Month on month</CardTitle>
      {g.changes.length === 0 ? (
        <p className="text-sm text-ink-muted">
          Moves against last month show up once both months are complete.
        </p>
      ) : (
        <>
          <ul className="flex flex-col gap-3">
            {g.changes.map((c) => {
              const more = c.cents > 0
              const cat = index.byId.get(c.categoryId)
              return (
                <li key={c.categoryId} className="flex items-center gap-3">
                  <CategoryIcon icon={cat?.icon} color={index.color(c.categoryId)} />
                  <span className="min-w-0 flex-1 truncate text-sm">{cat?.name ?? 'Category'}</span>
                  <span
                    className={`inline-flex items-center gap-1 text-sm font-medium ${more ? '' : 'text-positive'}`}
                  >
                    <Icon name={more ? 'up' : 'down'} className="size-4" />
                    {usd(Math.abs(c.cents))} {more ? 'more' : 'less'}
                  </span>
                </li>
              )
            })}
          </ul>
          <p className="mt-3 text-xs text-ink-muted">
            {monthLabel(g.month)} against the month before, biggest moves only.
          </p>
        </>
      )}
    </section>
  )
}

/* ---------- badges ---------- */

function BadgesCard({ g }: { g: Goals }) {
  const earned = g.badges.filter((b) => b.earned).length
  return (
    <section className={card} aria-label="Badges">
      <CardTitle
        icon="trophy"
        aside={
          <Chip tone="brand">
            {earned} of {g.badges.length}
          </Chip>
        }
      >
        Badges
      </CardTitle>
      <ul className="grid grid-cols-[repeat(auto-fill,minmax(120px,1fr))] gap-3">
        {g.badges.map((b) => {
          const meta = BADGES[b.key]
          return (
            <li
              key={b.key}
              className={`grid justify-items-center gap-1 rounded-lg border p-3 text-center ${
                b.earned
                  ? 'border-border bg-surface'
                  : 'border-dashed border-border bg-surface-2/50'
              }`}
            >
              <span
                aria-hidden="true"
                className="grid size-12 place-items-center rounded-full"
                style={
                  b.earned
                    ? {
                        background: `color-mix(in srgb, ${meta.color} 22%, var(--surface))`,
                        color: `color-mix(in srgb, ${meta.color} 70%, var(--ink))`,
                        boxShadow: `inset 0 0 0 2px ${meta.color}`,
                      }
                    : { background: 'var(--surface-2)', color: 'var(--ink-muted)' }
                }
              >
                <Icon name={meta.icon} className="size-6" />
              </span>
              <b className="text-sm">{meta.name}</b>
              <span className="text-xs text-ink-muted">{meta.hint}</span>
              {b.earned ? (
                b.isNew ? (
                  <Chip tone="brand">New</Chip>
                ) : (
                  <span className="sr-only">Earned</span>
                )
              ) : (
                <span
                  role="progressbar"
                  aria-label={`${meta.name} progress`}
                  aria-valuemin={0}
                  aria-valuemax={100}
                  aria-valuenow={b.progressPct}
                  className="mt-1 h-1.5 w-full overflow-hidden rounded-full bg-surface-2"
                >
                  <i
                    className="block h-full rounded-full bg-brand"
                    style={{ width: `${b.progressPct}%` }}
                  />
                </span>
              )}
              {!b.earned && (
                <span className="text-[11px] text-ink-muted">{b.progressPct}% there</span>
              )}
            </li>
          )
        })}
      </ul>
    </section>
  )
}

/* ---------- dares ---------- */

function DaresCard({ g }: { g: Goals }) {
  const { index } = useCategoryIndex()
  const persons = usePersons().data ?? []
  if (g.dares.length === 0) return null
  return (
    <section className={card} aria-label="Dares">
      <CardTitle icon="flame">Dares this month</CardTitle>
      <ul className="grid gap-3">
        {g.dares.map((d) => (
          <li key={`${d.personId}-${d.kind}`} className="flex items-center gap-4">
            <Ring
              value={dareFraction(d)}
              size={52}
              stroke={7}
              color={d.status === 'missed' ? 'var(--warn)' : 'var(--brand)'}
              label={`${dareText(d, index)}: ${DARE_STATUS[d.status]}`}
            >
              {d.status === 'done' && <Icon name="check" className="size-5 text-brand" />}
            </Ring>
            <span className="min-w-0 flex-1">
              <b className="block">{dareText(d, index)}</b>
              <span className="text-sm text-ink-muted">
                {persons.find((p) => p.id === d.personId)?.displayName ?? 'Someone'} ·{' '}
                {DARE_STATUS[d.status]}
              </span>
            </span>
          </li>
        ))}
      </ul>
    </section>
  )
}
