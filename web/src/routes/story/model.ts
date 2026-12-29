import type { Dare, PersonDare, Story } from '../../api/hooks/story'
import type { CategoryIndex } from '../../lib/categories'
import { formatDollars } from '../../lib/money'

/** Whole dollars, never signed: these are amounts spent, not credits. */
export const usd = (cents: number) => formatDollars(cents, { sign: 'abs' })

/** A dare in words. */
export function dareText(d: Dare | PersonDare, cats?: CategoryIndex): string {
  switch (d.kind) {
    case 'keep_pct':
      return `Keep ${d.targetPct}% of what comes in`
    case 'under_total':
      return `Spend under ${usd(d.targetCents ?? 0)}`
    case 'category_under': {
      const name = d.categoryId ? cats?.byId.get(d.categoryId)?.name : undefined
      return `${name ?? 'Your top category'} under ${usd(d.targetCents ?? 0)}`
    }
  }
}

/** How far through a dare the month is, as a 0..1 fraction for a ring (spending dares fill up). */
export function dareFraction(d: PersonDare): number {
  if (d.kind === 'keep_pct')
    return d.actualPct === undefined || !d.targetPct ? 0 : d.actualPct / d.targetPct
  return d.actualCents === undefined || !d.targetCents ? 0 : d.actualCents / d.targetCents
}

export const DARE_STATUS: Record<PersonDare['status'], string> = {
  running: 'Under way',
  done: 'Done',
  missed: 'Missed',
  unknown: 'Not enough data',
}

/** True when a person still has a story to play: ready and not finished. */
export const storyOpen = (s?: Story) => s?.status === 'ready'

/** Who won, in one line. */
export function verdictText(s: Story): string {
  if (s.me.offCents === undefined) return ''
  const off = usd(s.me.offCents)
  switch (s.verdict) {
    case 'decided': {
      if (s.winnerPersonId === s.me.personId) return `You were closer, only ${off} off`
      const w = s.others.find((o) => o.personId === s.winnerPersonId)
      return `${w?.displayName ?? 'Your partner'} was closer`
    }
    case 'tie':
      return 'A tie. You know each other well.'
    case 'unsure':
      return 'Too close to call this month'
    default:
      return `You were ${off} off`
  }
}
