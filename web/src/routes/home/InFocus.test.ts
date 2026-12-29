import { expect, it } from 'vitest'
import { focusShare } from './InFocus'

it('is the share of spending not waiting on a person', () => {
  expect(focusShare({ spentCents: 10000, uncertainCents: 2500, autoCents: 0 })).toBe(0.75)
  expect(focusShare({ spentCents: 0, uncertainCents: 0, autoCents: 0 })).toBe(1)
  expect(focusShare({ spentCents: 100, uncertainCents: 500, autoCents: 0 })).toBe(0)
})
