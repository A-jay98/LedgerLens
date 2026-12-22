import { describe, expect, it } from 'vitest'
import { categoryIndex } from '../../lib/categories'
import { CATEGORIES, ids } from '../../test/fixtures'
import { FLOW } from './fixtures'
import { accountGraph, focusGraph, inOutGraph, rolledUp, rowsFor, UNCATEGORISED } from './graph'

const index = categoryIndex(CATEGORIES)
const total = (g: { links: { source: string; target: string; value: number }[] }, source: string) =>
  g.links.filter((l) => l.source === source).reduce((s, l) => s + l.value, 0)

describe('flow graph', () => {
  it('rolls subcategories (and a parent’s own spend) up to the top level', () => {
    const t = rolledUp(FLOW, index)
    expect(t.get(ids.food)).toBe(95_000)
    expect(t.get(ids.home)).toBe(200_000)
    expect(t.get(ids.shopping)).toBe(-4_000)
  })

  it('lists top-level rows biggest first, uncategorised last among equals, refunds net negative', () => {
    const rows = rowsFor(FLOW, index)
    expect(rows.map((r) => r.name)).toEqual([
      'Home',
      'Food',
      'Transport',
      'Uncategorised',
      'Shopping',
    ])
    expect(rows.find((r) => r.id === UNCATEGORISED)?.cents).toBe(10_400)
  })

  it('lists a category’s children plus its own direct spend', () => {
    const rows = rowsFor(FLOW, index, ids.food)
    expect(rows.map((r) => [r.name, r.cents])).toEqual([
      ['Groceries', 60_000],
      ['Dining out', 30_000],
      ['Food (directly)', 5_000],
    ])
    expect(rowsFor(FLOW, index, ids.gas)).toEqual([])
  })

  it('in → out: income equals the hub, the hub equals categories plus Kept', () => {
    const g = inOutGraph(FLOW, index, false)
    const hubIn = g.links.filter((l) => l.target === 'hub').reduce((s, l) => s + l.value, 0)
    expect(hubIn).toBe(FLOW.incomeCents)
    // The negative Shopping link stays in the graph (layout drops and lists it); the rest balances.
    const out = g.links
      .filter((l) => l.source === 'hub' && l.value > 0)
      .reduce((s, l) => s + l.value, 0)
    expect(out).toBe(FLOW.incomeCents)
  })

  it('adds Kept when income exceeds spending and a shortfall source when it does not', () => {
    const g = inOutGraph(FLOW, index, false)
    expect(g.nodes.some((n) => n.id === 'kept')).toBe(true)
    const over = inOutGraph({ ...FLOW, income: [{ name: 'Pay', cents: 100_000 }] }, index, false)
    expect(over.nodes.some((n) => n.id === 'shortfall')).toBe(true)
    expect(over.nodes.some((n) => n.id === 'kept')).toBe(false)
    const short = over.links.find((l) => l.source === 'shortfall')
    expect(short?.value).toBe(
      FLOW.categories.filter((c) => c.cents > 0).reduce((s, c) => s + c.cents, 0) - 100_000,
    )
  })

  it('adds subcategory nodes only when asked', () => {
    expect(inOutGraph(FLOW, index, false).nodes.some((n) => n.layer === 3)).toBe(false)
    const deep = inOutGraph(FLOW, index, true)
    expect(deep.nodes.filter((n) => n.layer === 3).map((n) => n.label)).toContain('Groceries')
  })

  it('by account: accounts feed top-level categories', () => {
    const g = accountGraph(FLOW, index, (id) => (id === ids.card ? 'Card' : 'Other'))
    expect(g.nodes.find((n) => n.id === `a:${ids.card}`)?.label).toBe('Card')
    expect(
      g.links.filter((l) => l.target === `c:${ids.food}`).reduce((s, l) => s + l.value, 0),
    ).toBe(95_000)
  })

  it('focus: the category on the left, its parts on the right, summing to its total', () => {
    const g = focusGraph(FLOW, index, ids.food)
    expect(total(g, 'focus')).toBe(95_000)
    expect(g.nodes.find((n) => n.label === 'Groceries')?.drill).toBe(ids.groceries)
  })
})
