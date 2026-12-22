import { expect, it } from 'vitest'
import { CATEGORIES, ids } from '../test/fixtures'
import { buildTree, categoryIndex, colorVar } from './categories'

it('builds the tree in sort order, children under parents', () => {
  const tree = buildTree(CATEGORIES)
  expect(tree.map((n) => n.category.name)).toEqual([
    'Home',
    'Food',
    'Transport',
    'Shopping',
    'Money in',
  ])
  expect(tree[1]?.children.map((n) => n.category.name)).toEqual(['Groceries', 'Dining out'])
})

it('hides archived categories unless asked', () => {
  const cats = CATEGORIES.map((c) => (c.id === ids.dining ? { ...c, archived: true } : c))
  expect(buildTree(cats)[1]?.children).toHaveLength(1)
  expect(buildTree(cats, { archived: true })[1]?.children).toHaveLength(2)
})

it('names paths and colours children after their top-level category', () => {
  const idx = categoryIndex(CATEGORIES)
  expect(idx.path(ids.dining)).toBe('Food › Dining out')
  expect(idx.path(undefined)).toBe('')
  expect(idx.color(ids.dining)).toBe('var(--cat-2)')
  expect(idx.color(ids.income)).toBe('var(--cat-other)')
  expect(idx.color(undefined)).toBe('var(--cat-other)')
  expect(colorVar(9)).toBe('var(--cat-other)')
})

it('rolls child totals up into the parent', () => {
  const idx = categoryIndex(CATEGORIES)
  const totals = idx.rollUp(
    new Map([
      [ids.groceries, 10_000],
      [ids.dining, 2_500],
      [ids.food, 300],
      [ids.gas, 4_000],
    ]),
  )
  expect(totals.get(ids.food)).toBe(12_800)
  expect(totals.get(ids.groceries)).toBe(10_000)
  expect(totals.get(ids.transport)).toBe(4_000)
  expect(totals.get(ids.home)).toBe(0)
})
