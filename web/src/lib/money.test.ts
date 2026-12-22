import { expect, it } from 'vitest'
import { formatDollars, formatMoney, parseMoney } from './money'

it('shows spending as a plain positive number and credits with a plus', () => {
  expect(formatMoney(-123_456)).toBe('$1,234.56')
  expect(formatMoney(123_456)).toBe('+$1,234.56')
  expect(formatMoney(0)).toBe('$0.00')
})

it('uses a true minus when asked and never signs zero', () => {
  expect(formatMoney(-5, { sign: 'signed' })).toBe('\u2212$0.05')
  expect(formatMoney(500, { sign: 'signed' })).toBe('$5.00')
  expect(formatMoney(-500, { sign: 'abs' })).toBe('$5.00')
  expect(formatMoney(0, { sign: 'signed' })).toBe('$0.00')
  expect(formatMoney(-40, { sign: 'signed', whole: true })).toBe('$0')
})

it('rounds to whole dollars', () => {
  expect(formatDollars(-123_450)).toBe('$1,235')
  expect(formatDollars(-49)).toBe('$0')
  expect(formatDollars(250_000, { sign: 'signed' })).toBe('$2,500')
})

it('parses typed amounts into cents', () => {
  expect(parseMoney('12.5')).toBe(1250)
  expect(parseMoney('$1,200')).toBe(120_000)
  expect(parseMoney('-3.07')).toBe(-307)
  expect(parseMoney('\u22123')).toBe(-300)
  expect(parseMoney('')).toBeUndefined()
  expect(parseMoney('1.234')).toBeUndefined()
  expect(parseMoney('abc')).toBeUndefined()
})
