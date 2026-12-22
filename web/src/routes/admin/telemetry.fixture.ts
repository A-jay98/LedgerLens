export const ME = {
  id: '018f0000-0000-7000-8000-000000000001',
  displayName: 'Admin',
  email: 'a@x',
  isAdmin: true,
  theme: 'system',
  onboarding: 'none',
}

const base = new Date(2026, 2, 1)
export const DATA = {
  days: Array.from({ length: 14 }, (_, i) => {
    const d = new Date(base.getFullYear(), base.getMonth(), base.getDate() + i)
    const day = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
    const requests = i === 5 ? 0 : 20 + ((i * 7) % 15) + (i === 13 ? 60 : 0)
    return {
      day,
      requests,
      serverErrors: i === 3 ? 2 : i === 10 ? 1 : 0,
      p50Ms: 12 + i,
      p95Ms: 80 + i * 9,
      llmCalls: i % 4 === 0 ? 2 : 0,
    }
  }),
  parsers: [
    { parserId: 'amex_ca', imports: 6, committed: 4, held: 1, failed: 1, ocr: 0 },
    { parserId: 'ofx', imports: 3, committed: 3, held: 0, failed: 0, ocr: 0 },
    { parserId: 'unknown', imports: 1, committed: 0, held: 1, failed: 0, ocr: 1 },
  ],
  coverage: {
    transactions: 200,
    byRule: 100,
    byStatement: 20,
    byLlm: 20,
    byUser: 10,
    uncategorised: 50,
  },
}
