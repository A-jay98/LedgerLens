import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { must, mustOk } from '../../lib/api'
import { api } from '../client'
import type { components } from '../schema'
import { invalidate, K, LEDGER } from './keys'

export type Account = components['schemas']['Account']
export type AccountWrite = components['schemas']['AccountWrite']
export type CsvProfile = components['schemas']['CsvProfile']

export function useAccounts() {
  return useQuery({
    queryKey: [K.accounts],
    queryFn: async () => must(await api.GET('/accounts')).accounts,
    staleTime: 60_000,
  })
}

export function useCreateAccount() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: AccountWrite) => must(await api.POST('/accounts', { body })),
    onSuccess: () => invalidate(qc, K.accounts, K.statements),
  })
}

export function useUpdateAccount() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ id, ...body }: AccountWrite & { id: string }) =>
      must(await api.PUT('/accounts/{id}', { params: { path: { id } }, body })),
    // Holders decide who owns what, so figures can change.
    onSuccess: () => invalidate(qc, K.accounts, ...LEDGER),
  })
}

export function useArchiveAccount() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (id: string) =>
      mustOk(await api.DELETE('/accounts/{id}', { params: { path: { id } } })),
    onSuccess: () => invalidate(qc, K.accounts, ...LEDGER),
  })
}
