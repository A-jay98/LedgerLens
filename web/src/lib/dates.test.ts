import { expect, it } from 'vitest'
import {
  addDays,
  addMonths,
  dayHeading,
  daysBetween,
  daysInMonth,
  monthLabel,
  shortDate,
  weekday,
} from './dates'

it('names months and steps across years', () => {
  expect(monthLabel('2026-11')).toBe('November 2026')
  expect(monthLabel('2026-02', 'short')).toBe('Feb 2026')
  expect(addMonths('2026-12', 1)).toBe('2027-01')
  expect(addMonths('2026-01', -1)).toBe('2025-12')
  expect(addMonths('2026-03', -15)).toBe('2024-12')
})

it('counts days, including leap years', () => {
  expect(daysInMonth('2028-02')).toBe(29)
  expect(daysInMonth('2026-02')).toBe(28)
  expect(addDays('2026-12-31', 1)).toBe('2027-01-01')
  expect(daysBetween('2026-11-01', '2026-12-01')).toBe(30)
})

it('never shifts a calendar date, even across a daylight-saving change', () => {
  expect(weekday('2026-11-03')).toBe('Tuesday')
  expect(shortDate('2026-11-03')).toBe('Nov 3')
  expect(addDays('2026-03-08', 1)).toBe('2026-03-09')
  expect(addDays('2026-11-01', -1)).toBe('2026-10-31')
})

it('writes day headings', () => {
  expect(dayHeading('2026-11-03', '2026-11-03')).toBe('Today')
  expect(dayHeading('2026-11-02', '2026-11-03')).toBe('Yesterday')
  expect(dayHeading('2026-10-30', '2026-11-03')).toBe('Friday, Oct 30')
  expect(dayHeading('2025-12-31', '2026-11-03')).toBe('Wednesday, Dec 31, 2025')
})
