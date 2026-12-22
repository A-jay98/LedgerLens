import type { components } from '../../api/schema'
import { ids } from '../../test/fixtures'

type T = components['schemas']['Trends']

const months = [
  '2025-12',
  '2026-01',
  '2026-02',
  '2026-03',
  '2026-04',
  '2026-05',
  '2026-06',
  '2026-07',
  '2026-08',
  '2026-09',
  '2026-10',
  '2026-11',
]
const inSteady = [440, 440, 440, 440, 460, 460, 460, 460, 460, 460, 460, 460]
const inOneOff = [0, 0, 0, 120, 0, 0, 0, 0, 0, 0, 0, 60]
const outSteady = [350, 340, 360, 330, 340, 320, 350, 330, 340, 310, 320, 300]
const outOneOff = [0, 0, 0, 0, 0, 95, 0, 0, 0, 0, 0, 0]

/** Twelve made-up months; the last is partial, so it has no steady figures of its own. */
export const TRENDS: T = {
  months: months.map((month, i) => {
    const inC = ((inSteady[i] ?? 0) + (inOneOff[i] ?? 0)) * 1_000
    const outC = ((outSteady[i] ?? 0) + (outOneOff[i] ?? 0)) * 1_000
    const last = i === months.length - 1
    return {
      month,
      complete: !last,
      inCents: inC,
      oneOffInCents: (inOneOff[i] ?? 0) * 1_000,
      outCents: outC,
      oneOffOutCents: (outOneOff[i] ?? 0) * 1_000,
      keptCents: inC - outC,
      ...(i >= 1
        ? {
            steadyInCents: (inSteady[i] ?? 0) * 1_000,
            steadyOutCents: (outSteady[i] ?? 0) * 1_000,
          }
        : {}),
    }
  }),
  categories: [
    { categoryId: ids.home, cents: months.map(() => 200_000), usualCents: 200_000 },
    {
      categoryId: ids.food,
      cents: [90, 95, 88, 92, 101, 99, 120, 94, 90, 97, 93, 80].map((d) => d * 1_000),
      usualCents: 94_000,
    },
    {
      categoryId: ids.transport,
      cents: [30, 33, 29, 31, 35, 28, 30, 32, 29, 31, 30, 31].map((d) => d * 1_000),
      usualCents: 30_500,
    },
    {
      categoryId: ids.shopping,
      cents: [10, 0, 12, 8, 45, 9, 11, 7, 10, 12, 8, -4].map((d) => d * 1_000),
      usualCents: 1_000,
    },
    { cents: months.map((_, i) => (i % 3) * 2_000), usualCents: 2_000 },
  ],
}
