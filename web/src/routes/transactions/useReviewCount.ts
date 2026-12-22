import { useQuery } from '@tanstack/react-query'
import { api } from '../../api/client'
import { K } from '../../api/hooks/keys'

/** How many transactions wait in Review, for the navigation. Refreshed whenever the ledger changes. */
export function useReviewCount(enabled = true) {
  return useQuery({
    queryKey: [K.transactions, 'review-count'],
    enabled,
    staleTime: 30_000,
    queryFn: async () => {
      const res = await api.GET('/transactions', { params: { query: { review: true, limit: 1 } } })
      return res.data?.count ?? 0
    },
  }).data
}
