import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { must, mustOk } from '../../lib/api'
import { api } from '../client'
import type { components } from '../schema'
import { invalidate, K, LEDGER } from './keys'

export type OrderCharge = components['schemas']['OrderCharge']
export type OrderMatch = components['schemas']['OrderMatch']
export type Order = components['schemas']['Order']
export type OrderWrite = components['schemas']['OrderWrite']
export type OrderApply = components['schemas']['OrderApply']
/** The receipt an order was read from, if it was. */
export const receiptOf = (o: Order) =>
  o.source === 'receipt' ? o.orderRef.replace(/^receipt-/, '') : undefined
export type OrderState = 'open' | 'matched'

/** Online shops' card charges with the orders that may explain them. */
export function useOrderCharges(state: OrderState) {
  return useInfiniteQuery({
    queryKey: [K.orders, 'charges', state],
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) =>
      must(
        await api.GET('/orders/charges', {
          params: { query: { state, cursor: pageParam, limit: 50 } },
        }),
      ),
    getNextPageParam: (last) => last.nextCursor,
  })
}

/** One charge with its matches, whatever its state: for a charge opened from a transaction. */
export function useOrderCharge(txnId: string | undefined) {
  return useQuery({
    queryKey: [K.orders, 'charge', txnId],
    enabled: !!txnId,
    queryFn: async () =>
      must(await api.GET('/orders/charges', { params: { query: { txn: txnId } } })).charges[0],
  })
}

const refresh = (qc: ReturnType<typeof useQueryClient>) => invalidate(qc, K.orders, ...LEDGER)

/**
 * Splits a charge by what was in the order: writes the order, then confirms it for the charge. If
 * the second step fails the order is removed again, so a failed save leaves nothing behind.
 */
export function useSplitByOrder() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ txnId, order }: { txnId: string; order: OrderWrite }) => {
      const made = must(await api.POST('/orders', { body: order }))
      try {
        return must(
          await api.POST('/order-matches', {
            body: { txnId, orderId: made.id, apply: { mode: 'split' } },
          }),
        )
      } catch (e) {
        // Saving twice refreshes the same order. One that already explains a charge is not ours to
        // remove; only an order this save left unmatched is.
        if (!made.matches.some((m) => m.status === 'confirmed')) {
          await api.DELETE('/orders/{id}', { params: { path: { id: made.id } } }).catch(() => {})
        }
        throw e
      }
    },
    onSettled: () => refresh(qc),
  })
}

/** Confirms or rejects a proposed match; confirming can set item categories first. */
export function useDecideOrderMatch() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({
      id,
      status,
      apply,
    }: {
      id: string
      status: 'confirmed' | 'rejected'
      apply?: OrderApply
    }) =>
      must(
        await api.PUT('/order-matches/{id}', { params: { path: { id } }, body: { status, apply } }),
      ),
    onSettled: () => refresh(qc),
  })
}

/** Removes an order and the parts it wrote on the charge. */
export function useDeleteOrder() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (id: string) =>
      mustOk(await api.DELETE('/orders/{id}', { params: { path: { id } } })),
    onSettled: () => refresh(qc),
  })
}

/** Imports Amazon's "Request My Data" order-history file. */
export function useImportOrders() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (file: File) =>
      must(
        await api.POST('/orders/import', {
          params: { query: { importer: 'amazon_export' } },
          body: file as unknown as string,
          bodySerializer: (b) => b as unknown as BodyInit,
          headers: { 'Content-Type': 'application/octet-stream' },
        }),
      ),
    onSettled: () => refresh(qc),
  })
}
