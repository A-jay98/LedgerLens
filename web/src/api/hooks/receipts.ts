import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { must, mustOk } from '../../lib/api'
import { api } from '../client'
import type { components } from '../schema'
import { invalidate, K, LEDGER } from './keys'

export type Receipt = components['schemas']['Receipt']
export type ReceiptItem = components['schemas']['ReceiptItem']
export type ReceiptWrite = components['schemas']['ReceiptWrite']

const POLL_MS = 1500
const whileReading = (list: Receipt[]) =>
  list.some((r) => r.status === 'reading') ? POLL_MS : false

const refresh = (qc: ReturnType<typeof useQueryClient>) =>
  invalidate(qc, K.receipts, K.orders, ...LEDGER)

/** One receipt, asked again until it has been read. */
export function useReceipt(id: string) {
  const qc = useQueryClient()
  return useQuery({
    queryKey: [K.receipts, id],
    queryFn: async () => {
      const before = qc.getQueryData<Receipt>([K.receipts, id])
      const r = must(await api.GET('/receipts/{id}', { params: { path: { id } } }))
      // Read and accepted without anyone's help: its charge has just been split.
      if (before?.status === 'reading' && r.status === 'done') invalidate(qc, K.orders, ...LEDGER)
      return r
    },
    refetchInterval: (q) => whileReading(q.state.data ? [q.state.data] : []),
  })
}

/** Receipts that are being read or need a person. */
export function useOpenReceipts() {
  return useQuery({
    queryKey: [K.receipts, 'open'],
    queryFn: async () =>
      must(await api.GET('/receipts', { params: { query: { open: true, limit: 20 } } })).receipts,
    refetchInterval: (q) => whileReading(q.state.data ?? []),
  })
}

/** Stores a photo or PDF of a receipt, for a charge if one is named. */
export function useUploadReceipt() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ file, txnId }: { file: File; txnId?: string }) =>
      must(
        await api.POST('/receipts', {
          params: { query: { txn: txnId } },
          body: file as unknown as string,
          bodySerializer: (b) => b as unknown as BodyInit,
          headers: { 'Content-Type': 'application/octet-stream' },
        }),
      ),
    onSuccess: (r) => {
      qc.setQueryData([K.receipts, r.id], r)
      return invalidate(qc, K.receipts)
    },
  })
}

/** Accepts a receipt as it stands on the screen and splits its charge. */
export function useSaveReceipt(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: ReceiptWrite) =>
      must(await api.PUT('/receipts/{id}', { params: { path: { id } }, body })),
    onSuccess: (r) => {
      qc.setQueryData([K.receipts, id], r)
      return refresh(qc)
    },
  })
}

/** Removes a receipt and the split it made. */
export function useDeleteReceipt(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async () =>
      mustOk(await api.DELETE('/receipts/{id}', { params: { path: { id } } })),
    onSuccess: () => {
      qc.removeQueries({ queryKey: [K.receipts, id] })
      return refresh(qc)
    },
  })
}
