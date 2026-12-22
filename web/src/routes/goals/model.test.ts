import { expect, it } from 'vitest'
import { categoryIndex } from '../../lib/categories'
import { CATEGORIES, ids } from '../../test/fixtures'
import { GOALS_FIRST, GOALS_FULL } from './fixtures'
import { fraction, nothingYet, offerable } from './model'

const index = categoryIndex(CATEGORIES)

it('never offers a parent and its child together, biggest first', () => {
  const out = offerable(
    [
      { kind: 'category_cap', categoryId: ids.food, targetCents: 1 },
      { kind: 'category_cap', categoryId: ids.groceries, targetCents: 1 },
      { kind: 'category_cap', categoryId: ids.transport, targetCents: 1 },
      { kind: 'kept_pct', targetPct: 25 },
    ],
    [],
    index,
  )
  expect(out.map((s) => s.categoryId)).toEqual([ids.food, ids.transport, undefined])
})

it('skips a suggestion related to a cap already set', () => {
  const out = offerable(
    [{ kind: 'category_cap', categoryId: ids.groceries, targetCents: 1 }],
    [{ id: 'g', kind: 'category_cap', categoryId: ids.food, targetCents: 5 }],
    index,
  )
  expect(out).toEqual([])
})

it('knows the first-run state and handles missing figures', () => {
  expect(nothingYet(GOALS_FIRST)).toBe(true)
  expect(nothingYet(GOALS_FULL)).toBe(false)
  expect(fraction(undefined, 25)).toBe(0)
  expect(fraction(31, 25)).toBeCloseTo(1.24)
})
