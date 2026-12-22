import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { must } from '../../lib/api'
import { api } from '../client'
import type { components } from '../schema'
import { invalidate, K, LEDGER } from './keys'

export type Place = components['schemas']['Place']
export type PlaceFilter = 'unnamed' | 'named' | 'all'

/** Merchants with transactions, biggest spending first. */
export function usePlaces(filter: PlaceFilter, q = '') {
  return useQuery({
    queryKey: [K.places, filter, q],
    queryFn: async () =>
      must(await api.GET('/places', { params: { query: { filter, q: q || undefined } } })).places,
  })
}

/** Names a place. Another place with the same name absorbs it, so ids can change: refresh everything. */
export function useNamePlace() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({
      id,
      name,
      categoryId,
    }: {
      id: string
      name: string
      categoryId?: string
    }) =>
      must(
        await api.PATCH('/places/{id}', {
          params: { path: { id } },
          body: { name, categoryId },
        }),
      ),
    onSuccess: () => invalidate(qc, K.places, ...LEDGER),
  })
}
