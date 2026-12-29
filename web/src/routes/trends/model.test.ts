import { describe, expect, it } from 'vitest'
import { TRENDS } from './fixtures'
import {
  axisLabel,
  axisLabels,
  categorySeries,
  keptShare,
  monthTick,
  niceTicks,
  rangeLabel,
  runs,
  steadyGap,
} from './model'

describe('trends model', () => {
  it('picks ticks that cover the data and include zero when it crosses', () => {
    const t = niceTicks(-120_000, 770_000)
    expect(t.min).toBeLessThanOrEqual(-120_000)
    expect(t.max).toBeGreaterThanOrEqual(770_000)
    expect(t.ticks).toContain(0)
    expect(niceTicks(0, 0).max).toBeGreaterThan(0)
  })

  it('labels axes compactly with a true minus', () => {
    expect(axisLabel(450_000)).toBe('$4.5k')
    expect(axisLabel(45_000)).toBe('$450')
    expect(axisLabel(-200_000)).toBe('\u2212$2k')
  })

  it('names months, with the year only when asked', () => {
    expect(monthTick('2026-04')).toBe('Apr')
    expect(monthTick('2026-04', true)).toBe('Apr 2026')
  })

  it('thins and shortens axis labels as columns get narrow', () => {
    const ms = ['2026-12', '2027-01', '2027-02', '2027-03']
    expect(axisLabels(ms, 80).map((l) => l.text)).toEqual(['Dec 2026', 'Jan 2027', 'Feb', 'Mar'])
    expect(axisLabels(ms, 40).map((l) => l.text)).toEqual(['Dec', 'Jan', 'Feb', 'Mar'])
    expect(axisLabels(ms, 20).map((l) => l.index)).toEqual([0, 2])
  })

  it('describes the range', () => {
    expect(rangeLabel(['2025-12', '2026-01', '2026-11'])).toBe('Dec 2025 to Nov 2026')
    expect(rangeLabel([])).toBe('')
  })

  it('measures how the steady gap moved, from the first month that has one', () => {
    const g = steadyGap(TRENDS.months)
    expect(g?.since).toBe('2026-01')
    expect(g?.first).toBe((440 - 340) * 1_000)
    expect(g?.last).toBe((460 - 300) * 1_000)
    expect(g?.change).toBe(60 * 1_000)
    expect(
      steadyGap(TRENDS.months.slice(0, 2).map((m) => ({ ...m, steadyInCents: undefined }))),
    ).toBeUndefined()
  })

  it('breaks lines where a month has no steady figure', () => {
    expect(runs(6, (i) => i !== 2)).toEqual([
      [0, 1],
      [3, 4, 5],
    ])
    expect(runs(3, () => false)).toEqual([])
  })

  it('turns categories into month series, biggest first, padded to the window', () => {
    const s = categorySeries({
      months: TRENDS.months,
      categories: [
        { categoryId: 'a', cents: [5] },
        { categoryId: 'b', cents: Array(12).fill(10) },
      ],
    })
    expect(s.map((c) => c.categoryId)).toEqual(['b', 'a'])
    expect(s[1]?.cents).toHaveLength(12)
    expect(s[1]?.cents[11]).toBe(5)
    expect(s[1]?.cents[0]).toBe(0)
  })
})

describe('keptShare', () => {
  it('rounds kept over income, and is undefined without income', () => {
    const m = (inCents: number, keptCents: number) => ({ inCents, keptCents }) as never
    expect(keptShare([m(100_000, 20_000), m(100_000, 10_000)])).toBe(15)
    expect(keptShare([m(0, 0)])).toBeUndefined()
    expect(keptShare([m(1000, -500)])).toBe(0)
  })
})
