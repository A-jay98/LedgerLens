import { useState } from 'react'
import { Link, useParams } from 'react-router'
import { useCategoryIndex } from '../../api/hooks/categories'
import { type Story, useFinishStory, useGuessStory, useStory } from '../../api/hooks/story'
import { Banner } from '../../components/Banner'
import { Icon } from '../../components/Icon'
import { btn, btnPrimary, card, ErrorLine, Loading } from '../../components/ui'
import { monthName } from '../../lib/dates'
import { parseMoney } from '../../lib/money'
import { BADGES } from '../goals/model'
import { dareText, usd, verdictText } from './model'

/** Big friendly buttons; the brand-coloured steps invert them. */
const BIG = 'h-12 w-full rounded-lg text-base font-semibold disabled:opacity-50'
const onBrand = `${BIG} bg-on-brand text-brand`
const onPlain = `${BIG} bg-brand text-on-brand hover:bg-brand-strong`
const ghostBrand = 'h-11 w-full rounded-lg text-sm font-medium text-on-brand/90 hover:bg-white/10'
const ghostPlain = 'h-11 w-full rounded-lg text-sm font-medium hover:bg-surface-2'
/** Steps drawn on the brand colour, as in the mock-up. */
const HERO: readonly string[] = ['guess', 'reveal', 'done']

const STEPS = ['guess', 'reveal', 'change', 'dare', 'done'] as const
type Step = (typeof STEPS)[number]

/** The month as a short story: guess, reveal, what changed, a dare, a badge. */
export function StoryPage() {
  const { month } = useParams()
  const q = useStory(month)
  const st = q.data
  return (
    <div className="mx-auto max-w-xl">
      {!st ? <Loading query={q} /> : <Play key={st.month} st={st} />}
    </div>
  )
}

function Play({ st }: { st: Story }) {
  const name = monthName(st.month, 'long')
  const [step, setStep] = useState<Step>(
    st.status === 'finished' ? 'done' : st.me.guessed ? 'reveal' : 'guess',
  )
  if (st.status === 'not_ready') return <NotReady st={st} name={name} />
  const hero = HERO.includes(step)
  const next = () => setStep(STEPS[Math.min(STEPS.indexOf(step) + 1, STEPS.length - 1)] as Step)
  return (
    <section
      className={`${hero ? 'rounded-2xl border border-brand bg-brand text-on-brand [&_*:focus-visible]:outline-on-brand' : card} grid gap-5 p-6 md:p-8`}
      aria-label={`Your ${name}`}
    >
      <ol
        className="flex gap-1.5"
        aria-label={`Step ${STEPS.indexOf(step) + 1} of ${STEPS.length}`}
      >
        {STEPS.map((s) => {
          const on = STEPS.indexOf(s) <= STEPS.indexOf(step)
          const color = hero
            ? on
              ? 'bg-on-brand'
              : 'bg-on-brand/30'
            : on
              ? 'bg-brand'
              : 'bg-surface-2'
          return <li key={s} className={`h-1.5 flex-1 rounded-full ${color}`} />
        })}
      </ol>
      {st.approximate && (
        <div className="text-ink">
          <Banner tone="warn" title={`${name}'s numbers are about right, not exact`}>
            {st.inFocusPct}% of the spending is certain; the rest waits for an answer or is an
            estimate. So no winner is crowned and no guess badge is given this month.
          </Banner>
        </div>
      )}
      {step === 'guess' && (
        <Guess st={st} name={name} onDone={next} onSkip={() => setStep('done')} />
      )}
      {step === 'reveal' && <Reveal st={st} name={name} onNext={next} />}
      {step === 'change' && <Change st={st} name={name} onNext={next} />}
      {step === 'dare' && <DarePick st={st} name={name} onDone={next} />}
      {step === 'done' && <Done st={st} />}
    </section>
  )
}

function NotReady({ st, name }: { st: Story; name: string }) {
  return (
    <section className={`${card} grid gap-3 p-6`}>
      <h1 className="font-serif text-[26px] font-semibold">{name} is not finished yet</h1>
      <p className="text-ink-muted">
        {st.missingAccountIds.length > 0
          ? `${st.missingAccountIds.length === 1 ? 'One account has' : `${st.missingAccountIds.length} accounts have`} no statement up to the end of ${name}. The story starts as soon as it arrives, so nothing is guessed from half a month.`
          : `There is no data for ${name} yet.`}
      </p>
      <Link
        to="/statements"
        className={`${btnPrimary} grid h-11 place-items-center justify-self-start px-5 no-underline`}
      >
        Add a statement
      </Link>
    </section>
  )
}

function Title({ children, sub }: { children: string; sub?: string }) {
  return (
    <div>
      <h1 className="font-serif text-[28px] font-semibold leading-tight">{children}</h1>
      {sub && <p className="mt-1 opacity-80">{sub}</p>}
    </div>
  )
}

function Guess({
  st,
  name,
  onDone,
  onSkip,
}: {
  st: Story
  name: string
  onDone: () => void
  onSkip: () => void
}) {
  const [text, setText] = useState('')
  const guess = useGuessStory(st.month)
  const skip = useFinishStory(st.month)
  const cents = parseMoney(text)
  const waiting = st.others.filter((o) => !o.guessed)
  return (
    <form
      className="grid gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (cents !== undefined && cents >= 0) guess.mutate(cents, { onSuccess: onDone })
      }}
    >
      <Title sub="Before you look: what did the month come to, all spending, in dollars?">
        {`How much did ${name} cost?`}
      </Title>
      <label className="grid gap-1">
        <span className="sr-only">Your guess in dollars</span>
        <input
          inputMode="decimal"
          placeholder="$0"
          value={text}
          onChange={(e) => setText(e.target.value)}
          className="h-20 w-full min-w-0 rounded-xl border border-on-brand/40 bg-white/10 px-4 text-center font-serif text-[48px] text-on-brand placeholder:text-on-brand/50"
        />
      </label>
      {st.others.length > 0 && (
        <p className="text-sm opacity-80">
          {waiting.length === 0
            ? 'Everyone else has guessed. Their guesses show once you have yours in.'
            : `${waiting.map((o) => o.displayName).join(' and ')} ${waiting.length === 1 ? 'has' : 'have'} not guessed yet. Guesses stay hidden until you have both played.`}
        </p>
      )}
      <ErrorLine error={guess.error ?? skip.error} />
      <button
        type="submit"
        className={btnPrimary}
        disabled={cents === undefined || guess.isPending}
      >
        Lock it in
      </button>
      <button
        type="button"
        className={ghostBrand}
        disabled={skip.isPending}
        onClick={() => skip.mutate(undefined, { onSuccess: onSkip })}
      >
        Skip, just show me
      </button>
    </form>
  )
}

function Reveal({ st, name, onNext }: { st: Story; name: string; onNext: () => void }) {
  const actual = st.actualCents ?? 0
  const rows = [
    { who: 'You', cents: st.me.guessCents, strong: false },
    ...st.others.map((o) => ({ who: o.displayName, cents: o.guessCents, strong: false })),
    { who: 'Actual', cents: actual, strong: true },
  ]
  const max = Math.max(1, ...rows.map((r) => r.cents ?? 0))
  const waiting = st.others.filter((o) => !o.guessed)
  return (
    <div className="grid gap-4">
      <Title sub={st.approximate ? 'About, not exact.' : undefined}>
        {verdictText(st) || `${name} came to ${usd(actual)}`}
      </Title>
      <ul className="grid gap-3">
        {rows.map((r) => (
          <li key={r.who} className="grid gap-1">
            <div className="flex justify-between text-sm">
              <span className={r.strong ? 'font-semibold' : ''}>{r.who}</span>
              <span className="font-serif text-2xl">
                {r.cents === undefined
                  ? 'Not guessed'
                  : `${st.approximate && r.strong ? 'about ' : ''}${usd(r.cents)}`}
              </span>
            </div>
            <div className="h-3 rounded-full bg-on-brand/25">
              <div
                className="h-3 rounded-full bg-on-brand"
                style={{ width: `${((r.cents ?? 0) / max) * 100}%`, opacity: r.strong ? 1 : 0.55 }}
              />
            </div>
          </li>
        ))}
      </ul>
      {waiting.length > 0 && (
        <p className="text-sm opacity-80">
          {waiting.map((o) => o.displayName).join(' and ')} has not guessed yet. Their guess will be
          here when you look again.
        </p>
      )}
      <button type="button" className={onBrand} onClick={onNext}>
        Next
      </button>
    </div>
  )
}

function Change({ st, name, onNext }: { st: Story; name: string; onNext: () => void }) {
  const { index } = useCategoryIndex()
  const actual = st.actualCents ?? 0
  const diff = st.usualCents === undefined ? undefined : st.usualCents - actual
  const drop = st.topDrop ? index.byId.get(st.topDrop.categoryId)?.name : undefined
  return (
    <div className="grid gap-4">
      <Title>
        {diff === undefined
          ? `${name} in short`
          : diff >= 0
            ? `${usd(diff)} under your usual`
            : `${usd(-diff)} over your usual`}
      </Title>
      <ul className="grid gap-2 text-[17px]">
        <li>
          Spent <b>{usd(actual)}</b>
          {st.usualCents !== undefined && ` against a usual ${usd(st.usualCents)}`}.
        </li>
        {st.keptCents !== undefined && (
          <li>
            {st.keptCents >= 0 ? 'Kept' : 'Overspent by'} <b>{usd(Math.abs(st.keptCents))}</b>
            {st.keptPct !== undefined && st.keptCents >= 0 && ` (${st.keptPct}% of what came in)`}.
          </li>
        )}
        {drop && st.topDrop && (
          <li>
            Biggest drop: <b>{drop}</b>, {usd(-st.topDrop.cents)} less than the month before.
          </li>
        )}
      </ul>
      <button type="button" className={onPlain} onClick={onNext}>
        Next
      </button>
    </div>
  )
}

function DarePick({ st, name, onDone }: { st: Story; name: string; onDone: () => void }) {
  const { index } = useCategoryIndex()
  const fin = useFinishStory(st.month)
  const next = monthName(nextMonth(st.month), 'long')
  const canPick = st.me.guessed && st.offers.length > 0
  return (
    <div className="grid gap-4">
      <Title
        sub={
          canPick
            ? `A small challenge for ${next}, sized from ${name}. Optional.`
            : 'Dares are sized from your guess, so they need one first.'
        }
      >
        {`Pick a dare for ${next}`}
      </Title>
      <ErrorLine error={fin.error} />
      {canPick && (
        <ul className="grid gap-2">
          {st.offers.map((o) => (
            <li key={o.kind}>
              <button
                type="button"
                className={`${btn} h-14 w-full justify-start text-left text-[17px]`}
                disabled={fin.isPending}
                onClick={() => fin.mutate(o.kind, { onSuccess: onDone })}
              >
                <Icon name="bolt" className="mr-2 inline size-5 text-brand" />
                {dareText(o, index)}
              </button>
            </li>
          ))}
        </ul>
      )}
      <button
        type="button"
        className={ghostPlain}
        disabled={fin.isPending}
        onClick={() => fin.mutate(undefined, { onSuccess: onDone })}
      >
        No dare this month
      </button>
    </div>
  )
}

function Done({ st }: { st: Story }) {
  const { index } = useCategoryIndex()
  const badges = st.newBadges.map((k) => BADGES[k as keyof typeof BADGES]).filter(Boolean)
  const next = monthName(nextMonth(st.month), 'long')
  return (
    <div className="grid gap-5 text-center">
      <Title>
        {badges.length > 0 ? 'You earned a badge' : `${monthName(st.month, 'long')} is wrapped`}
      </Title>
      {badges.map((b) => (
        <div key={b.name} className="grid justify-items-center gap-1">
          <span
            aria-hidden="true"
            className="grid size-24 place-items-center rounded-full bg-on-brand"
            style={{
              color: b.color,
              boxShadow: `0 0 0 6px color-mix(in srgb, var(--on-brand) 30%, transparent)`,
            }}
          >
            <Icon name={b.icon} className="size-12" />
          </span>
          <b className="mt-2 font-serif text-2xl">{b.name}</b>
          <span className="text-sm opacity-80">{b.hint}</span>
        </div>
      ))}
      {st.myDare ? (
        <p className="rounded-xl bg-on-brand/15 p-4 text-left">
          <span className="block text-xs font-semibold uppercase tracking-wide opacity-80">
            Your dare for {next}
          </span>
          <span className="font-serif text-xl">{dareText(st.myDare, index)}</span>
        </p>
      ) : (
        <p className="opacity-80">No dare for {next}. You can always take one next month.</p>
      )}
      <div className="grid gap-2">
        <Link to="/goals" className={`${onBrand} grid place-items-center no-underline`}>
          See your shelf
        </Link>
        <Link to="/" className={`${ghostBrand} grid place-items-center no-underline`}>
          Home
        </Link>
      </div>
    </div>
  )
}

function nextMonth(m: string): string {
  const [y = 0, mo = 1] = m.split('-').map(Number)
  return mo === 12 ? `${y + 1}-01` : `${y}-${String(mo + 1).padStart(2, '0')}`
}
