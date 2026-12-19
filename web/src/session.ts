import { useQuery } from '@tanstack/react-query'
import { apiFetch } from './api/client'

/**
 * Current user. The `/api/me` contract lands with m0-3 (auth); until it is in
 * api/openapi.yaml this is hand-typed, and should then move to the generated client.
 */
export type Me = {
  displayName: string
  email: string
  avatarUrl?: string
  isAdmin: boolean
}

export function useMe() {
  return useQuery({
    queryKey: ['me'],
    queryFn: async (): Promise<Me> => {
      const res = await apiFetch(new Request(`${window.location.origin}/api/me`))
      if (!res.ok) throw new Error(`GET /api/me: ${res.status}`)
      return res.json()
    },
    retry: false,
    staleTime: 60_000,
  })
}
