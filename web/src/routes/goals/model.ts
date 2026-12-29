import type { Goal, Goals, GoalWrite } from '../../api/hooks/goals'
import type { IconName } from '../../components/Icon'
import type { CategoryIndex } from '../../lib/categories'
import { formatDollars } from '../../lib/money'

type BadgeKey = Goals['badges'][number]['key']
type StreakKey = Goals['streaks'][number]['key']

export const BADGES: Record<
  BadgeKey,
  { name: string; hint: string; icon: IconName; color: string }
> = {
  under_usual: {
    name: 'Under usual',
    hint: '4 months under your usual',
    icon: 'flame',
    color: 'var(--brand)',
  },
  cap_keeper: {
    name: 'Cap keeper',
    hint: '3 months with every cap met',
    icon: 'target',
    color: 'var(--cat-2)',
  },
  keeper: {
    name: 'Keeper',
    hint: 'Kept 25%+ in 3 of 12 months',
    icon: 'dollar',
    color: 'var(--positive)',
  },
  clean_inbox: {
    name: 'Clean inbox',
    hint: 'Nothing in Review over a week',
    icon: 'inbox',
    color: 'var(--cat-7)',
  },
  on_time: {
    name: 'On time',
    hint: '3 months of statements within 5 days',
    icon: 'upload',
    color: 'var(--cat-1)',
  },
  sub_sleuth: {
    name: 'Sub sleuth',
    hint: 'Ended a subscription',
    icon: 'repeat',
    color: 'var(--cat-5)',
  },
  six_under: {
    name: 'Six under',
    hint: '6 months under usual in a row',
    icon: 'flame',
    color: 'var(--brand)',
  },
  year_of_keeping: {
    name: 'Year of keeping',
    hint: '12 months in a row spending less than you earn',
    icon: 'trophy',
    color: 'var(--cat-2)',
  },
  good_guess: {
    name: 'Good guess',
    hint: 'Guessed a month within 5%',
    icon: 'target',
    color: 'var(--cat-7)',
  },
  dare_done: {
    name: 'Dare done',
    hint: 'Finished a dare from the monthly story',
    icon: 'bolt',
    color: 'var(--cat-8)',
  },
  storyteller: {
    name: 'Storyteller',
    hint: 'Played the story 3 months in a row',
    icon: 'star',
    color: 'var(--cat-3)',
  },
}

export const STREAKS: Record<StreakKey, { name: string; icon: IconName; empty?: string }> = {
  months_under_usual: { name: 'Months under usual', icon: 'flame' },
  caps_kept: { name: 'Caps kept', icon: 'target', empty: 'Set a cap to start this one.' },
  statements_on_time: { name: 'Statements on time', icon: 'upload' },
}

/** Fraction of the target reached, for a ring. Clamped by the ring itself. */
export const fraction = (actual: number | undefined, target: number | undefined) =>
  actual === undefined || !target ? 0 : actual / target

/** True when nothing has been earned and nothing is in progress: the first-run state. */
export const nothingYet = (g: Goals) =>
  g.badges.every((b) => !b.earned) && g.streaks.every((s) => s.current === 0)

/**
 * Suggested goals to offer. A parent category and its child can both be suggested, so
 * walk them biggest first and skip one that is an ancestor or descendant of one already
 * offered or already set (their spending would be counted twice).
 */
export function offerable(
  suggestions: GoalWrite[],
  goals: Goal[],
  index: Pick<CategoryIndex, 'byId'>,
): GoalWrite[] {
  const related = (a: string, b: string) => within(a, b, index) || within(b, a, index)
  const taken = goals.flatMap((g) =>
    g.kind === 'category_cap' && g.categoryId ? [g.categoryId] : [],
  )
  const out: GoalWrite[] = []
  for (const s of suggestions) {
    if (s.kind === 'kept_pct') {
      out.push(s)
      continue
    }
    const id = s.categoryId
    if (!id || taken.some((t) => related(t, id))) continue
    taken.push(id)
    out.push(s)
  }
  return out
}

/** Is `id` the category `ancestor` or somewhere below it? */
function within(id: string, ancestor: string, index: Pick<CategoryIndex, 'byId'>): boolean {
  let cur = index.byId.get(id)
  for (let hops = 0; cur && hops < 10; hops++) {
    if (cur.id === ancestor) return true
    cur = cur.parentId ? index.byId.get(cur.parentId) : undefined
  }
  return false
}

export const keptHits = (history: Goals['keptHistory']) => history.filter((h) => h.hit).length

/** Plain "$1,120" for targets and spending (never a "+", which means a credit). */
export const usd = (cents: number) => formatDollars(cents, { sign: 'abs' })
