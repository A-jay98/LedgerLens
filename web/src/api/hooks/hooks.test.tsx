import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { act } from 'react'
import { MemoryRouter } from 'react-router'
import { afterEach, expect, it, vi } from 'vitest'
import { useMonthAndWho } from '../../lib/useMonthAndWho'
import { ids } from '../../test/fixtures'
import { type MockRequest, mockApi } from '../../test/mockApi'
import { useUploadStatement } from './imports'
import { useHome } from './insights'
import { useUpdateTransaction } from './transactions'

afterEach(() => vi.unstubAllGlobals())

function wrapper(path = '/') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  // biome-ignore lint/correctness/noComponentHookFactories: a per-test wrapper holding its own client
  const W = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[path]}>{children}</MemoryRouter>
    </QueryClientProvider>
  )
  return { W, qc }
}

it('sends month and person to the insight endpoints', async () => {
  const calls = mockApi({ 'GET /api/insights/home': { month: '2026-11' } })
  const { W } = wrapper()
  const { result } = renderHook(() => useHome('2026-11', ids.personB), { wrapper: W })
  await waitFor(() => expect(result.current.isSuccess).toBe(true))
  const c = calls.find((x) => x.path === '/api/insights/home')
  expect(c?.query.get('month')).toBe('2026-11')
  expect(c?.query.get('personId')).toBe(ids.personB)
})

it('refetches figures after a transaction changes', async () => {
  let homeCalls = 0
  mockApi({
    'GET /api/insights/home': () => {
      homeCalls++
      return { month: '2026-11' }
    },
    'PATCH /api/transactions/:id': { id: 'x' },
  })
  const { W } = wrapper()
  const { result } = renderHook(() => ({ home: useHome('2026-11'), upd: useUpdateTransaction() }), {
    wrapper: W,
  })
  await waitFor(() => expect(result.current.home.isSuccess).toBe(true))
  await act(() => result.current.upd.mutateAsync({ id: 'abc', categoryId: ids.food }))
  await waitFor(() => expect(homeCalls).toBe(2))
})

it('uploads the file as the raw body with its name in the query', async () => {
  let sent: { type: string; name: string | null } | undefined
  mockApi({
    'POST /api/uploads': (req: MockRequest) => {
      sent = { type: '', name: req.query.get('filename') }
      return { id: 'i1' }
    },
  })
  const { W } = wrapper()
  const { result } = renderHook(() => useUploadStatement(), { wrapper: W })
  await act(() =>
    result.current.mutateAsync({
      file: Object.assign(new Uint8Array([1]), { name: 'jan.pdf' }) as unknown as File,
      accountId: ids.card,
    }),
  )
  expect(sent?.name).toBe('jan.pdf')
})

it('keeps month and who in the URL, dropping them when cleared', () => {
  const { W } = wrapper('/?month=2026-10&who=p1&other=1')
  const { result } = renderHook(() => useMonthAndWho(), { wrapper: W })
  expect(result.current).toMatchObject({ month: '2026-10', who: 'p1' })
  act(() => result.current.setMonth('2026-11'))
  expect(result.current.month).toBe('2026-11')
  act(() => result.current.setWho(undefined))
  expect(result.current.who).toBeUndefined()
})

it('ignores a malformed month', () => {
  const { W } = wrapper('/?month=nope')
  const { result } = renderHook(() => useMonthAndWho(), { wrapper: W })
  expect(result.current.month).toBeUndefined()
})

it('keeps who when the month changes', () => {
  const { W } = wrapper('/?who=p1')
  const { result } = renderHook(() => useMonthAndWho(), { wrapper: W })
  act(() => result.current.setMonth('2026-09'))
  expect(result.current).toMatchObject({ month: '2026-09', who: 'p1' })
})
