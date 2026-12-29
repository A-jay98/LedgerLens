/** Made-up Home data for tests and screenshots. Nothing here comes from a real statement. */
import type { components } from '../../api/schema'
import { ids } from '../../test/fixtures'

type S = components['schemas']

const id = (n: number) => `00000000-0000-7000-8000-${String(n).padStart(12, '0')}`
const c = (n: number) => n * 100

const complete = (month: string): S['MonthInfo'] => ({
  month,
  complete: true,
  missingAccountIds: [],
})

export const MONTHS_FULL: S['Months'] = {
  default: '2026-10',
  months: ['2026-04', '2026-05', '2026-06', '2026-07', '2026-08', '2026-09', '2026-10'].map(
    complete,
  ),
}

/** November is incomplete: one card has not reached the end of the month. */
export const MONTHS_PARTIAL: S['Months'] = {
  default: '2026-11',
  months: [
    ...MONTHS_FULL.months,
    {
      month: '2026-11',
      complete: false,
      missingAccountIds: [ids.cardTwo],
      coveredThrough: '2026-11-18',
    },
  ],
}

/** Only one month of data: nothing to compare with yet. */
export const MONTHS_ONE: S['Months'] = {
  default: '2026-10',
  months: [complete('2026-10')],
}

export const HOME_FULL: S['HomeSummary'] = {
  month: '2026-10',
  complete: true,
  in: {
    cents: c(5810),
    usualCents: c(5400),
    history: [c(5200), c(5300), c(5400), c(5400), c(5500), c(5400), c(5810)],
  },
  out: {
    cents: c(4120),
    usualCents: c(4500),
    history: [c(4600), c(4400), c(4900), c(4500), c(4300), c(4500), c(4120)],
  },
  kept: {
    cents: c(1690),
    usualCents: c(900),
    history: [c(600), c(900), c(500), c(900), c(1200), c(900), c(1690)],
  },
  pace: {
    day: 31,
    daysInMonth: 31,
    spentCents: c(4120),
    usualMonthCents: c(4500),
  },
  categories: [
    { categoryId: ids.home, cents: c(1500), usualCents: c(1500) },
    { categoryId: ids.food, cents: c(980), usualCents: c(1150) },
    { categoryId: ids.transport, cents: c(420), usualCents: c(520) },
    { categoryId: ids.shopping, cents: c(-60), usualCents: c(300) },
    { cents: c(35) },
  ],
  upcoming: [],
  wins: [
    { categoryId: ids.food, savedCents: c(170), reason: 'streak_under_usual', months: 3 },
    { categoryId: ids.transport, savedCents: c(100), reason: 'lowest_in_months', months: 6 },
    { categoryId: ids.shopping, savedCents: c(360), reason: 'under_usual' },
  ],
  underUsualStreak: 3,
  needsYou: { review: 6, autoFiled: 0, heldImports: 0, dueStatements: 0, missedBills: 1 },
  inFocus: { spentCents: 0, uncertainCents: 0, autoCents: 0 },
}

export const HOME_PARTIAL: S['HomeSummary'] = {
  month: '2026-11',
  complete: false,
  in: {
    cents: c(2700),
    usualCents: c(5400),
    history: [c(5300), c(5400), c(5400), c(5500), c(5400), c(5810), c(2700)],
  },
  out: {
    cents: c(2650),
    usualCents: c(4500),
    history: [c(4400), c(4900), c(4500), c(4300), c(4500), c(4120), c(2650)],
  },
  kept: {
    cents: c(50),
    usualCents: c(900),
    history: [c(900), c(500), c(900), c(1200), c(900), c(1690), c(50)],
  },
  pace: {
    day: 18,
    daysInMonth: 30,
    spentCents: c(2650),
    usualByDayCents: c(2400),
    usualMonthCents: c(4500),
    projectedCents: c(4410),
  },
  categories: [
    { categoryId: ids.home, cents: c(1500), usualCents: c(1500), usualByDayCents: c(1500) },
    { categoryId: ids.food, cents: c(780), usualCents: c(1150), usualByDayCents: c(690) },
    { categoryId: ids.transport, cents: c(250), usualCents: c(520), usualByDayCents: c(310) },
    { categoryId: ids.shopping, cents: c(100), usualCents: c(300), usualByDayCents: c(180) },
  ],
  upcoming: [
    {
      seriesId: id(70),
      name: 'Example Mobile',
      on: '2026-11-20',
      cents: c(55),
      categoryId: ids.home,
    },
    {
      seriesId: id(71),
      name: 'Streamflix',
      on: '2026-11-24',
      cents: c(17),
      categoryId: ids.shopping,
    },
    {
      seriesId: id(72),
      name: 'Example Insurance',
      on: '2026-11-29',
      cents: c(124),
      categoryId: ids.transport,
    },
  ],
  wins: [],
  underUsualStreak: 3,
  needsYou: { review: 6, autoFiled: 0, heldImports: 1, dueStatements: 0, missedBills: 0 },
  inFocus: { spentCents: 0, uncertainCents: 0, autoCents: 0 },
}

/** One month: no usual, no comparison, history has only this month. */
export const HOME_ONE: S['HomeSummary'] = {
  month: '2026-10',
  complete: true,
  in: { cents: c(5810), history: [0, 0, 0, 0, 0, 0, c(5810)] },
  out: { cents: c(4120), history: [0, 0, 0, 0, 0, 0, c(4120)] },
  kept: { cents: c(1690), history: [0, 0, 0, 0, 0, 0, c(1690)] },
  pace: { day: 31, daysInMonth: 31, spentCents: c(4120) },
  categories: [
    { categoryId: ids.home, cents: c(1500) },
    { categoryId: ids.food, cents: c(980) },
  ],
  upcoming: [],
  wins: [],
  underUsualStreak: 0,
  needsYou: { review: 0, autoFiled: 0, heldImports: 0, dueStatements: 0, missedBills: 0 },
  inFocus: { spentCents: 0, uncertainCents: 0, autoCents: 0 },
}
