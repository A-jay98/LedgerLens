import {
  type QueryClient,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { must, mustOk } from '../../lib/api'
import { api } from '../client'
import type { components, paths } from '../schema'
import { invalidate, K, LEDGER } from './keys'

export type Txn = components['schemas']['Txn']
export type TxnUpdate = components['schemas']['TxnUpdate']
export type SplitWrite = components['schemas']['SplitWrite']
export type LinkKind = components['schemas']['LinkKind']

export type TxnFilter = Omit<
  NonNullable<paths['/transactions']['get']['parameters']['query']>,
  'cursor'
>

/** Pages of transactions; `data.pages` hold the rows, the first page also has count and sum. */
export function useTransactions(filter: TxnFilter = {}, enabled = true) {
  return useInfiniteQuery({
    enabled,
    queryKey: [K.transactions, 'list', filter],
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) =>
      must(
        await api.GET('/transactions', {
          params: { query: { ...filter, cursor: pageParam } },
        }),
      ),
    getNextPageParam: (last) => last.nextCursor,
  })
}

export function useTransaction(id: string | undefined) {
  return useQuery({
    queryKey: [K.transactions, 'one', id],
    enabled: !!id,
    queryFn: async () =>
      must(await api.GET('/transactions/{id}', { params: { path: { id: id as string } } })),
  })
}

const looking = new WeakMap<QueryClient, ReturnType<typeof setTimeout>[]>()
/** Re-invalidates the ledger twice, once per query client at a time, and not at all if the cache was cleared (sign-out). */
function lookAgainSoon(qc: QueryClient) {
  looking.get(qc)?.forEach(clearTimeout)
  looking.set(
    qc,
    [1500, 5000].map((ms) =>
      setTimeout(() => {
        if (qc.getQueryCache().getAll().length > 0) invalidate(qc, ...LEDGER)
      }, ms),
    ),
  )
}

export function useUpdateTransaction() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ id, ...body }: TxnUpdate & { id: string }) =>
      must(await api.PATCH('/transactions/{id}', { params: { path: { id } }, body })),
    // A rule can recategorise others, so refresh the lists and the figures. The server applies a
    // new rule to the rest of the ledger in a background pass, so look again shortly after:
    // otherwise Review's count stays one step behind until the next refetch.
    onSuccess: (_data, vars) => {
      if (vars.rule) lookAgainSoon(qc)
      return invalidate(qc, ...LEDGER)
    },
  })
}

export function useSplitTransaction() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ id, splits }: { id: string; splits: SplitWrite[] }) =>
      must(
        await api.PUT('/transactions/{id}/splits', { params: { path: { id } }, body: { splits } }),
      ),
    onSuccess: () => invalidate(qc, ...LEDGER),
  })
}

/** Takes the estimate (parts guessed from past receipts) off a charge for good. */
export function useDeclineEstimate() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (id: string) =>
      mustOk(await api.DELETE('/transactions/{id}/estimate', { params: { path: { id } } })),
    onSuccess: () => invalidate(qc, ...LEDGER),
  })
}

/** Accepts the suggested categories for these transactions in one go. */
export function useAcceptSuggestions() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (ids: string[]) => must(await api.POST('/review/accept', { body: { ids } })),
    onSuccess: () => invalidate(qc, ...LEDGER),
  })
}

export function useCreateLink() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: { kind: LinkKind; fromId: string; toId: string }) =>
      must(await api.POST('/links', { body })),
    onSuccess: () => invalidate(qc, ...LEDGER),
  })
}

export function useDecideLink() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ id, status }: { id: string; status: 'confirmed' | 'rejected' }) =>
      mustOk(await api.PUT('/links/{id}', { params: { path: { id } }, body: { status } })),
    onSuccess: () => invalidate(qc, ...LEDGER),
  })
}

/** Link for the CSV download of the same filter. */
export function exportUrl(filter: TxnFilter): string {
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries(filter)) if (v !== undefined && v !== '') p.set(k, String(v))
  return `/api/transactions/export?${p}`
}
