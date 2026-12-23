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

/** Tokens for Claude Desktop and Claude Code carry an MCP scope. */
export const isMcpToken = (t: DeviceToken) => t.scopes.some((s) => s.startsWith('mcp:'))

/** Mints a token for Claude: read only, or read plus proposing changes. */
export function useCreateMcpToken() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ name, write }: { name: string; write: boolean }) =>
      must(
        await api.POST('/me/device-tokens', {
          body: { name, scopes: write ? ['mcp:read', 'mcp:write'] : ['mcp:read'] },
        }),
      ),
    onSuccess: () => invalidate(qc, K.deviceTokens),
  })
}

/** Whether an admin has switched the MCP endpoint on. */
export function useMcpStatus() {
  return useQuery({
    queryKey: ['mcp-status'],
    queryFn: async () => must(await api.GET('/mcp/status')),
    staleTime: 30_000,
  })
}
