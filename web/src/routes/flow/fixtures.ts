import type { components } from '../../api/schema'
import { ids } from '../../test/fixtures'

/** Made-up November: rent, food (with its own direct spend), gas, a refund that nets Shopping below zero, one uncategorised. */
export const FLOW: components['schemas']['FlowSummary'] = {
  month: '2026-11',
  incomeCents: 521_500,
  spentCents: 332_400,
  income: [
    { name: 'Acme Payroll', categoryId: ids.salary, personId: ids.personA, cents: 460_000 },
    { name: 'Example Freelance', cents: 60_000 },
    { name: 'Interest', cents: 1_500 },
  ],
  categories: [
    { categoryId: ids.rent, cents: 200_000 },
    { categoryId: ids.groceries, cents: 60_000 },
    { categoryId: ids.dining, cents: 30_000 },
    { categoryId: ids.food, cents: 5_000 },
    { categoryId: ids.gas, cents: 31_000 },
    { categoryId: ids.shopping, cents: -4_000 },
    { cents: 10_400 },
  ],
  accounts: [
    { accountId: ids.chequing, topCategoryId: ids.home, cents: 200_000 },
    { accountId: ids.card, topCategoryId: ids.food, cents: 80_000 },
    { accountId: ids.cardTwo, topCategoryId: ids.food, cents: 15_000 },
    { accountId: ids.card, topCategoryId: ids.transport, cents: 31_000 },
    { accountId: ids.card, topCategoryId: ids.shopping, cents: -4_000 },
    { accountId: ids.card, cents: 10_400 },
  ],
}
