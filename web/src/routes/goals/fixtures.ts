/** Made-up Goals data for tests and screenshots. Nothing here comes from a real statement. */
import type { components } from '../../api/schema'
import { ids } from '../../test/fixtures'

type S = components['schemas']

const gid = (n: number) => `00000000-0000-7000-8000-0000000007${String(n).padStart(2, '0')}`

const HISTORY: S['Goals']['keptHistory'] = [
  { month: '2026-06', pct: 18 },
  { month: '2026-07', pct: 27 },
  { month: '2026-08', pct: 31 },
  { month: '2026-09', pct: 22 },
  { month: '2026-10', pct: 29 },
  { month: '2026-11', pct: 31 },
]

/** Everything going well: a kept goal, three caps, streaks and some badges. */
export const GOALS_FULL: S['Goals'] = {
  month: '2026-11',
  goals: [
    { id: gid(1), kind: 'kept_pct', targetPct: 25, actualPct: 31 },
    {
      id: gid(2),
      kind: 'category_cap',
      categoryId: ids.food,
      targetCents: 112_000,
      actualCents: 56_000,
    },
    {
      id: gid(3),
      kind: 'category_cap',
      categoryId: ids.dining,
      targetCents: 28_000,
      actualCents: 18_000,
    },
    {
      id: gid(4),
      kind: 'category_cap',
      categoryId: ids.shopping,
      targetCents: 50_000,
      actualCents: 61_500,
    },
  ],
  suggestions: [
    { kind: 'category_cap', categoryId: ids.transport, targetCents: 21_000 },
    { kind: 'category_cap', categoryId: ids.gas, targetCents: 15_000 },
  ],
  keptHistory: HISTORY.map((h) => ({ ...h, hit: h.pct >= 25 })),
  streaks: [
    { key: 'months_under_usual', current: 4, target: 6 },
    { key: 'caps_kept', current: 3, target: 6 },
    { key: 'statements_on_time', current: 9, target: 12 },
  ],
  badges: [
    { key: 'under_usual', earned: true, isNew: false, progressPct: 100 },
    { key: 'cap_keeper', earned: true, isNew: true, progressPct: 100 },
    { key: 'keeper', earned: true, isNew: false, progressPct: 100 },
    { key: 'clean_inbox', earned: true, isNew: false, progressPct: 100 },
    { key: 'on_time', earned: true, isNew: false, progressPct: 100 },
    { key: 'sub_sleuth', earned: false, isNew: false, progressPct: 0 },
    { key: 'six_under', earned: false, isNew: false, progressPct: 67 },
    { key: 'year_of_keeping', earned: false, isNew: false, progressPct: 50 },
    { key: 'good_guess', earned: false, isNew: false, progressPct: 0 },
    { key: 'dare_done', earned: false, isNew: false, progressPct: 0 },
    { key: 'storyteller', earned: false, isNew: false, progressPct: 67 },
  ],
  dares: [],
  changes: [
    { categoryId: ids.dining, cents: -4_000 },
    { categoryId: ids.gas, cents: -2_800 },
    { categoryId: ids.shopping, cents: 9_500 },
    { categoryId: ids.groceries, cents: 3_100 },
  ],
}

/** Statements in, but no complete month yet: no goals, no history, nothing earned. */
export const GOALS_FIRST: S['Goals'] = {
  month: '2026-11',
  goals: [],
  suggestions: [],
  keptHistory: [],
  streaks: [
    { key: 'months_under_usual', current: 0, target: 6 },
    { key: 'caps_kept', current: 0, target: 6 },
    { key: 'statements_on_time', current: 0, target: 12 },
  ],
  badges: GOALS_FULL.badges.map((b) => ({ ...b, earned: false, isNew: false, progressPct: 0 })),
  changes: [],
  dares: [],
}

/** History exists but no goals are set yet: suggestions to accept, including a parent and its child. */
export const GOALS_SUGGESTED: S['Goals'] = {
  ...GOALS_FULL,
  goals: [],
  suggestions: [
    { kind: 'kept_pct', targetPct: 25 },
    { kind: 'category_cap', categoryId: ids.food, targetCents: 112_000 },
    { kind: 'category_cap', categoryId: ids.groceries, targetCents: 84_000 },
    { kind: 'category_cap', categoryId: ids.dining, targetCents: 28_000 },
  ],
  streaks: GOALS_FULL.streaks.map((s) => (s.key === 'caps_kept' ? { ...s, current: 0 } : s)),
}
