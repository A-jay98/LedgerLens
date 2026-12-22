import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { api } from './api/client'
import type { components } from './api/schema'
import { readPref, setPref } from './theme'

export type Me = components['schemas']['Me']
export type Household = components['schemas']['Household']

/** Current user, from GET /api/me. A 401 sends the visitor to sign in (see api/client). */
export function useMe() {
  const query = useQuery({
    queryKey: ['me'],
    queryFn: async (): Promise<Me> => {
      const { data, error } = await api.GET('/me')
      if (error || !data) throw new Error('GET /api/me failed')
      return data
    },
    retry: false,
    staleTime: 60_000,
  })
  // The server's theme follows the user to every device.
  const theme = query.data?.theme
  useEffect(() => {
    if (theme && theme !== readPref()) setPref(theme)
  }, [theme])
  return query
}

export function useUpdateMe() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: components['schemas']['ProfileUpdate']): Promise<Me> => {
      const { data, error } = await api.PATCH('/me', { body })
      if (error || !data) throw new Error('PATCH /api/me failed')
      return data
    },
    onSuccess: (me) => qc.setQueryData(['me'], me),
  })
}

export function useCreateHousehold() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (name: string): Promise<Household> => {
      const { data, error } = await api.POST('/household', { body: { name } })
      if (error || !data) throw new Error('POST /api/household failed')
      return data
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ['me'] }),
  })
}

/** Ends the session, then visits the identity provider's end-session URL when it has one. */
export function useLogout() {
  return useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST('/auth/logout')
      if (error) throw new Error('POST /api/auth/logout failed')
      window.location.assign(data?.logoutUrl ?? '/login')
    },
  })
}
