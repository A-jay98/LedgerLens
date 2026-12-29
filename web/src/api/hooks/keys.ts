import type { QueryClient } from '@tanstack/react-query'

/** Query-key roots, one per area. Hooks invalidate by root. */
export const K = {
  me: 'me',
  persons: 'persons',
  accounts: 'accounts',
  categories: 'categories',
  rules: 'rules',
  places: 'places',
  imports: 'imports',
  statements: 'statements',
  transactions: 'transactions',
  months: 'months',
  insights: 'insights',
  goals: 'goals',
  story: 'story',
  deviceTokens: 'device-tokens',
  orders: 'orders',
  receipts: 'receipts',
} as const

type Root = (typeof K)[keyof typeof K]

export const invalidate = (qc: QueryClient, ...roots: Root[]) =>
  Promise.all(roots.map((r) => qc.invalidateQueries({ queryKey: [r] })))

/** Everything computed from transactions; changed whenever the ledger changes. */
export const LEDGER: Root[] = [
  K.transactions,
  K.insights,
  K.months,
  K.goals,
  K.story,
  K.statements,
  K.imports,
]
