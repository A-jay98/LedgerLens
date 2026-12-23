import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { must, mustOk } from '../../lib/api'
import { api } from '../client'
import type { components } from '../schema'
import { invalidate, K } from './keys'

export type Person = components['schemas']['Person']
export type PersonWrite = components['schemas']['PersonWrite']
export type DeviceToken = components['schemas']['DeviceToken']
export type DeviceTokenCreate = components['schemas']['DeviceTokenCreate']

export function usePersons() {
  return useQuery({
    queryKey: [K.persons],
    queryFn: async () => must(await api.GET('/persons')).persons,
    staleTime: 60_000,
  })
}

export function useCreatePerson() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: PersonWrite) => must(await api.POST('/persons', { body })),
    onSuccess: () => invalidate(qc, K.persons, K.me),
  })
}

export function useUpdatePerson() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ id, ...body }: PersonWrite & { id: string }) =>
      must(await api.PATCH('/persons/{id}', { params: { path: { id } }, body })),
    onSuccess: () => invalidate(qc, K.persons, K.me),
  })
}

export function useDeletePerson() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ id, reassignTo }: { id: string; reassignTo?: string }) =>
      mustOk(
        await api.DELETE('/persons/{id}', {
          params: { path: { id }, query: { reassignTo } },
        }),
      ),
    // Spending and accounts may have moved to someone else.
    onSuccess: () => qc.invalidateQueries(),
  })
}

export function useDeviceTokens() {
  return useQuery({
    queryKey: [K.deviceTokens],
    queryFn: async () => must(await api.GET('/me/device-tokens')).tokens,
  })
}

export function useCreateDeviceToken() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: DeviceTokenCreate) =>
      must(await api.POST('/me/device-tokens', { body })),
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
