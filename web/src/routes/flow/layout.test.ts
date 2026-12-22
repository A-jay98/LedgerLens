import { describe, expect, it } from 'vitest'
import { type LinkIn, layoutFlow, type NodeIn } from './layout'

const n = (id: string, layer: number): NodeIn => ({ id, label: id, layer, color: 'red' })
const opts = { width: 600, height: 300, nodeWidth: 10, gap: 6, minHeight: 3 }
const sum = (xs: number[]) => xs.reduce((s, v) => s + v, 0)

const nodes = [n('a', 0), n('b', 0), n('hub', 1), n('x', 2), n('y', 2), n('z', 2)]
const links: LinkIn[] = [
  { source: 'a', target: 'hub', value: 70_000 },
  { source: 'b', target: 'hub', value: 30_000 },
  { source: 'hub', target: 'x', value: 50_000 },
  { source: 'hub', target: 'y', value: 40_000 },
  { source: 'hub', target: 'z', value: 10_000 },
]

describe('layoutFlow', () => {
  it('conserves totals: what leaves a node is what it is drawn as, column by column', () => {
    const l = layoutFlow(nodes, links, opts)
    const byId = new Map(l.nodes.map((x) => [x.id, x]))
    expect(byId.get('hub')?.value).toBe(100_000)
    for (const col of [0, 1, 2]) {
      const total = sum(l.nodes.filter((x) => x.layer === col).map((x) => x.value))
      expect(total).toBe(100_000)
    }
    // Ribbon thickness out of the hub adds up to the hub's height; same on the way in.
    const hub = byId.get('hub')
    const out = sum(l.links.filter((k) => k.source === 'hub').map((k) => k.h))
    const inn = sum(l.links.filter((k) => k.target === 'hub').map((k) => k.h))
    expect(out).toBeCloseTo(hub?.h ?? 0, 6)
    expect(inn).toBeCloseTo(hub?.h ?? 0, 6)
  })

  it('keeps every column inside the height and heights proportional to value', () => {
    const l = layoutFlow(nodes, links, opts)
    for (const col of [0, 1, 2]) {
      const c = l.nodes.filter((x) => x.layer === col)
      const bottom = Math.max(...c.map((x) => x.y + x.h))
      expect(Math.min(...c.map((x) => x.y))).toBeGreaterThanOrEqual(-1e-6)
      expect(bottom).toBeLessThanOrEqual(opts.height + 1e-6)
    }
    const x = l.nodes.find((q) => q.id === 'x')
    const y = l.nodes.find((q) => q.id === 'y')
    expect((x?.h ?? 0) / (y?.h ?? 1)).toBeCloseTo(50_000 / 40_000, 6)
  })

  it('never draws a node thinner than the minimum, and still fits', () => {
    const tiny: LinkIn[] = [...links.slice(0, 4), { source: 'hub', target: 'z', value: 1 }]
    const l = layoutFlow(nodes, tiny, opts)
    const z = l.nodes.find((q) => q.id === 'z')
    expect(z?.h).toBe(3)
    for (const col of [0, 1, 2]) {
      const c = l.nodes.filter((q) => q.layer === col)
      expect(Math.max(...c.map((q) => q.y + q.h))).toBeLessThanOrEqual(opts.height + 1e-6)
    }
  })

  it('lays out many tiny nodes without overflowing', () => {
    const many = Array.from({ length: 40 }, (_, i) => n(`t${i}`, 1))
    const l = layoutFlow(
      [n('s', 0), ...many],
      many.map((m, i) => ({ source: 's', target: m.id, value: i === 0 ? 1_000_000 : 10 })),
      opts,
    )
    const col = l.nodes.filter((q) => q.layer === 1)
    expect(Math.max(...col.map((q) => q.y + q.h))).toBeLessThanOrEqual(opts.height + 1e-6)
    expect(col.every((q) => q.h >= 3)).toBe(true)
  })

  it('drops zero and negative links and the nodes they leave empty, and lists them', () => {
    const l = layoutFlow(
      [n('s', 0), n('ok', 1), n('refunded', 1), n('empty', 1)],
      [
        { source: 's', target: 'ok', value: 100 },
        { source: 's', target: 'refunded', value: -50 },
        { source: 's', target: 'empty', value: 0 },
      ],
      opts,
    )
    expect(l.nodes.map((q) => q.id).sort()).toEqual(['ok', 's'])
    expect(l.links).toHaveLength(1)
    expect(l.dropped).toEqual([
      { id: 'refunded', label: 'refunded', value: -50, reason: 'not_positive' },
      { id: 'empty', label: 'empty', value: 0, reason: 'not_positive' },
    ])
  })

  it('returns nothing to draw when nothing flows', () => {
    const l = layoutFlow([n('s', 0), n('t', 1)], [{ source: 's', target: 't', value: 0 }], opts)
    expect(l.nodes).toEqual([])
    expect(l.links).toEqual([])
  })

  it('a node keeps the larger of in and out, so a dropped child does not shrink the parent', () => {
    const l = layoutFlow(
      [n('s', 0), n('p', 1), n('c1', 2), n('c2', 2)],
      [
        { source: 's', target: 'p', value: 80 },
        { source: 'p', target: 'c1', value: 100 },
        { source: 'p', target: 'c2', value: -20 },
      ],
      opts,
    )
    expect(l.nodes.find((q) => q.id === 'p')?.value).toBe(100)
    expect(l.dropped.map((d) => d.id)).toEqual(['c2'])
  })
})
