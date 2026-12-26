/** Made-up Bills data for tests and screenshots. Nothing here comes from a real statement. */
import type { components } from '../../api/schema'
import { ids } from '../../test/fixtures'

type S = components['schemas']

/** The day the fixtures are written for (a Wednesday); tests and screenshots pin the clock to it. */
export const BILLS_TODAY = '2026-12-16'

const sid = (n: number) => `00000000-0000-7000-8000-0000000008${String(n).padStart(2, '0')}`
const flat = (c: number) => Array.from({ length: 12 }, () => c)

type Seed = Partial<S['Recurring']> & Pick<S['Recurring'], 'id' | 'name' | 'amountCents' | 'nextOn'>

function series(s: Seed): S['Recurring'] {
  return {
    kind: 'bill',
    cadence: 'monthly',
    status: 'active',
    monthlyCents: s.amountCents,
    minCents: s.amountCents,
    maxCents: s.amountCents,
    lastOn: '2026-11-16',
    isNew: false,
    missed: false,
    shared: false,
    categoryId: ids.home,
    accountId: ids.card,
    personId: ids.personA,
    history: flat(s.amountCents),
    ...s,
  }
}

export const BILLS_FULL: S['Bills'] = {
  fixedMonthlyCents: 205_340,
  subscriptionsMonthlyCents: 6_972,
  steadyIncomeCents: 530_000,
  series: [
    series({
      id: sid(1),
      name: 'Maple Rent Co',
      amountCents: 185_000,
      nextOn: '2027-01-01',
      lastOn: '2026-12-01',
      accountId: ids.chequing,
      categoryId: ids.rent,
      personId: undefined,
    }),
    series({
      id: sid(2),
      name: 'Northern Hydro',
      amountCents: 11_840,
      minCents: 8_410,
      maxCents: 15_260,
      nextOn: '2026-12-28',
      lastOn: '2026-11-28',
      history: [9200, 8410, 8800, 10100, 12400, 14900, 15260, 13100, 9800, 9100, 10900, 11840],
    }),
    series({
      id: sid(3),
      name: 'Summit Mobile',
      amountCents: 8_500,
      nextOn: '2026-12-28',
      lastOn: '2026-11-28',
      changeCents: 500,
      changedOn: '2026-10-28',
      categoryId: ids.transport,
      personId: ids.personB,
      history: [...flat(8000).slice(0, 9), 8000, 8500, 8500],
    }),
    series({
      id: sid(4),
      name: 'Fitwell Gym',
      kind: 'subscription',
      amountCents: 2_400,
      monthlyCents: 2_400,
      nextOn: '2026-12-05',
      lastOn: '2026-11-05',
      missed: true,
      categoryId: ids.shopping,
    }),
    series({
      id: sid(5),
      name: 'StreamBox',
      kind: 'subscription',
      amountCents: 1_799,
      nextOn: '2026-12-18',
      lastOn: '2026-11-18',
      changeCents: 200,
      changedOn: '2026-11-18',
      categoryId: ids.shopping,
      history: [...flat(1499).slice(0, 10), 1599, 1799],
    }),
    series({
      id: sid(6),
      name: 'Tunebox',
      kind: 'subscription',
      amountCents: 1_199,
      nextOn: '2027-01-03',
      lastOn: '2026-12-03',
      reactivated: true,
      categoryId: ids.shopping,
      personId: ids.personB,
    }),
    series({
      id: sid(7),
      name: 'Roadside Club',
      kind: 'subscription',
      cadence: 'yearly',
      amountCents: 12_900,
      monthlyCents: 1_075,
      nextOn: '2027-01-09',
      lastOn: '2026-01-09',
      categoryId: ids.transport,
      history: [11900, 12900],
    }),
    series({
      id: sid(8),
      name: 'CloudNotes',
      kind: 'subscription',
      amountCents: 499,
      nextOn: '2026-12-20',
      lastOn: '2026-11-20',
      isNew: true,
      categoryId: ids.shopping,
      history: [499, 499, 499],
    }),
    // Not shown in the lists: set aside by the user (offered for undo), ended, and income.
    series({
      id: sid(9),
      name: 'Old Gazette',
      kind: 'subscription',
      status: 'cancelled',
      amountCents: 1_500,
      nextOn: '2026-09-12',
      lastOn: '2026-08-12',
    }),
    series({
      id: sid(10),
      name: 'Quiz Club',
      kind: 'subscription',
      status: 'dismissed',
      amountCents: 900,
      nextOn: '2026-12-02',
      lastOn: '2026-11-02',
    }),
    series({
      id: sid(11),
      name: 'Lapsed Mags',
      kind: 'subscription',
      status: 'ended',
      amountCents: 700,
      nextOn: '2026-06-02',
      lastOn: '2026-05-02',
    }),
    series({
      id: sid(12),
      name: 'Example Payroll',
      kind: 'income',
      cadence: 'biweekly',
      amountCents: 245_000,
      monthlyCents: 530_833,
      nextOn: '2026-12-18',
      lastOn: '2026-12-04',
      accountId: ids.chequing,
      categoryId: ids.salary,
    }),
  ],
  upcoming: [
    {
      seriesId: sid(5),
      name: 'StreamBox',
      on: '2026-12-18',
      cents: 1_799,
      categoryId: ids.shopping,
    },
    {
      seriesId: sid(8),
      name: 'CloudNotes',
      on: '2026-12-20',
      cents: 499,
      categoryId: ids.shopping,
    },
    {
      seriesId: sid(2),
      name: 'Northern Hydro',
      on: '2026-12-28',
      cents: 11_840,
      categoryId: ids.home,
    },
    {
      seriesId: sid(3),
      name: 'Summit Mobile',
      on: '2026-12-28',
      cents: 8_500,
      categoryId: ids.transport,
    },
    {
      seriesId: sid(1),
      name: 'Maple Rent Co',
      on: '2027-01-01',
      cents: 185_000,
      categoryId: ids.rent,
    },
    { seriesId: sid(6), name: 'Tunebox', on: '2027-01-03', cents: 1_199, categoryId: ids.shopping },
    {
      seriesId: sid(7),
      name: 'Roadside Club',
      on: '2027-01-09',
      cents: 12_900,
      categoryId: ids.transport,
    },
  ],
  split: {
    month: '2026-11',
    fixedCents: 205_340,
    subscriptionsCents: 6_972,
    flexibleCents: 190_000,
  },
}

/** Nothing detected yet. */
export const BILLS_EMPTY: S['Bills'] = {
  fixedMonthlyCents: 0,
  subscriptionsMonthlyCents: 0,
  series: [],
  upcoming: [],
  split: { month: '2026-11', fixedCents: 0, subscriptionsCents: 0, flexibleCents: 0 },
}
