import { expect, it } from 'vitest'
import { BILLS_FULL } from './fixtures'
import { calendarCells, group, headsUp, lockedShare, monogram, perYear } from './model'

it('lists only active bills and subscriptions; the rest is set aside or dropped', () => {
  const g = group(BILLS_FULL)
  expect(g.fixed.map((s) => s.name)).toEqual(['Maple Rent Co', 'Northern Hydro', 'Summit Mobile'])
  expect(g.subs.map((s) => s.name)).toEqual([
    'Fitwell Gym',
    'StreamBox',
    'Tunebox',
    'Roadside Club',
    'CloudNotes',
  ])
  expect(g.setAside.map((s) => s.name)).toEqual(['Old Gazette', 'Quiz Club'])
  // ended and income series appear nowhere
  const all = [...g.fixed, ...g.subs, ...g.setAside].map((s) => s.name)
  expect(all).not.toContain('Lapsed Mags')
  expect(all).not.toContain('Example Payroll')
})

it('orders heads-up: reactivated, missed, price moves, new', () => {
  const kinds = headsUp(group(BILLS_FULL)).map((h) => `${h.type}:${h.s.name}`)
  expect(kinds).toEqual([
    'reactivated:Tunebox',
    'missed:Fitwell Gym',
    'price:Summit Mobile',
    'price:StreamBox',
    'new:CloudNotes',
  ])
})

it('computes the locked-in share, none without income', () => {
  expect(lockedShare(BILLS_FULL)).toBeCloseTo(0.4, 2)
  expect(lockedShare({ ...BILLS_FULL, steadyIncomeCents: undefined })).toBeUndefined()
  expect(lockedShare({ ...BILLS_FULL, steadyIncomeCents: 0 })).toBeUndefined()
})

it('costs a series per year from its monthly figure', () => {
  const s = group(BILLS_FULL).subs.find((x) => x.cadence === 'yearly')
  expect(s && perYear(s)).toBe(s?.amountCents)
})

it('calendar covers the window in whole weeks starting on a Sunday', () => {
  const cells = calendarCells('2026-12-16') // a Wednesday
  expect(cells[0]?.date).toBe('2026-12-13')
  expect(cells[0]?.offset).toBe(-3)
  expect(cells.length % 7).toBe(0)
  expect(cells.some((c) => c.offset === 30)).toBe(true)
  expect(cells[cells.length - 1]?.offset).toBeGreaterThanOrEqual(30)
  expect(cells[cells.length - 1]?.offset).toBeLessThan(37)
  expect(cells.find((c) => c.date === '2027-01-01')?.day).toBe(1)
})

it('monogram skips punctuation', () => {
  expect(monogram('  "tunebox"')).toBe('T')
  expect(monogram('')).toBe('?')
})
