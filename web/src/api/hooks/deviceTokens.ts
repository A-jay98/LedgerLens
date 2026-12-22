import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { must, mustOk } from '../../lib/api'
import { api } from '../client'
import type { components } from '../schema'
import { invalidate, K } from './keys'

export type DeviceToken = components['schemas']['DeviceToken']

export function useDeviceTokens() {
  return useQuery({
    queryKey: [K.deviceTokens],
    queryFn: async () => must(await api.GET('/me/device-tokens')).tokens,
  })
}

/** Mints an upload-only token. The secret is in the answer once and nowhere else. */
export function useCreateDeviceToken() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (name: string) =>
      must(await api.POST('/me/device-tokens', { body: { name, scopes: ['capture'] } })),
    onSuccess: () => invalidate(qc, K.deviceTokens),
  })
}

export function useRevokeDeviceToken() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (id: string) =>
      mustOk(await api.DELETE('/me/device-tokens/{id}', { params: { path: { id } } })),
    onSuccess: () => invalidate(qc, K.deviceTokens),
  })
}
