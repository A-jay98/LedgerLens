import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useMemo } from 'react'
import { must, mustOk } from '../../lib/api'
import { categoryIndex } from '../../lib/categories'
import { api } from '../client'
import type { components } from '../schema'
import { invalidate, K, LEDGER } from './keys'

export type CategoryWrite = components['schemas']['CategoryWrite']

export function useCategories() {
  return useQuery({
    queryKey: [K.categories],
    queryFn: async () => must(await api.GET('/categories')).categories,
    staleTime: 60_000,
  })
}

/** The category tree and lookups; empty until the list loads. */
export function useCategoryIndex() {
  const { data, ...rest } = useCategories()
  const index = useMemo(() => categoryIndex(data ?? []), [data])
  return { index, ...rest }
}

export function useCreateCategory() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: CategoryWrite) => must(await api.POST('/categories', { body })),
    onSuccess: () => invalidate(qc, K.categories),
  })
}

export function useUpdateCategory() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ id, ...body }: CategoryWrite & { id: string }) =>
      must(await api.PUT('/categories/{id}', { params: { path: { id } }, body })),
    onSuccess: () => invalidate(qc, K.categories, ...LEDGER),
  })
}

export function useArchiveCategory() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (id: string) =>
      mustOk(await api.DELETE('/categories/{id}', { params: { path: { id } } })),
    onSuccess: () => invalidate(qc, K.categories, ...LEDGER),
  })
}

/** Asks the language model again about merchants it found no category for. */
export function useSuggestAgain() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async () =>
      must(await api.POST('/categories/suggest-again')) as { merchants: number },
    onSuccess: () => invalidate(qc, ...LEDGER),
  })
}
