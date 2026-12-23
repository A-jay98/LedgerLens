import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '../../api/client'
import type { components, paths } from '../../api/schema'
import { must, mustOk } from '../../lib/api'

export type Overview = components['schemas']['AdminOverview']
export type LogEntry = components['schemas']['LogEntry']
export type AccessEntry = components['schemas']['AccessEntry']
export type AuditEntry = components['schemas']['AuditEntry']
export type Job = components['schemas']['Job']
export type JobState = components['schemas']['JobState']
export type Setting = components['schemas']['Setting']
export type AdminUser = components['schemas']['AdminUser']
export type LogLevel = components['schemas']['LogLevel']

const POLL = 15_000

export function useOverview() {
  return useQuery({
    queryKey: ['admin', 'overview'],
    queryFn: async () => must(await api.GET('/admin/overview')),
    refetchInterval: POLL,
  })
}

type LogQuery = NonNullable<paths['/admin/logs']['get']['parameters']['query']>
export function useLogs(query: LogQuery, live: boolean) {
  return useQuery({
    queryKey: ['admin', 'logs', query],
    queryFn: async () => must(await api.GET('/admin/logs', { params: { query } })).entries,
    refetchInterval: live ? 3000 : false,
    placeholderData: keepPreviousData,
  })
}

type AccessQuery = NonNullable<paths['/admin/access']['get']['parameters']['query']>
export function useAccess(query: AccessQuery) {
  return useQuery({
    queryKey: ['admin', 'access', query],
    queryFn: async () => must(await api.GET('/admin/access', { params: { query } })).entries,
    placeholderData: keepPreviousData,
  })
}

type AuditQuery = NonNullable<paths['/admin/audit']['get']['parameters']['query']>
export function useAudit(query: AuditQuery) {
  return useQuery({
    queryKey: ['admin', 'audit', query],
    queryFn: async () => must(await api.GET('/admin/audit', { params: { query } })).entries,
    placeholderData: keepPreviousData,
  })
}

type JobsQuery = NonNullable<paths['/admin/jobs']['get']['parameters']['query']>
export function useJobs(query: JobsQuery) {
  return useQuery({
    queryKey: ['admin', 'jobs', query],
    queryFn: async () => must(await api.GET('/admin/jobs', { params: { query } })).jobs,
    refetchInterval: 5000,
    placeholderData: keepPreviousData,
  })
}

export function useJobAction(action: 'retry' | 'cancel') {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (id: number) =>
      must(
        action === 'retry'
          ? await api.POST('/admin/jobs/{id}/retry', { params: { path: { id } } })
          : await api.POST('/admin/jobs/{id}/cancel', { params: { path: { id } } }),
      ),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['admin'] }),
  })
}

export function useSettings() {
  return useQuery({
    queryKey: ['admin', 'settings'],
    queryFn: async () => must(await api.GET('/admin/settings')).settings,
  })
}

export function useSetSetting() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ key, value }: { key: string; value: unknown }) =>
      must(await api.PUT('/admin/settings/{key}', { params: { path: { key } }, body: { value } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['admin'] }),
  })
}

export function useResetSetting() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (key: string) =>
      must(await api.DELETE('/admin/settings/{key}', { params: { path: { key } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['admin'] }),
  })
}

export function useAdminUsers() {
  return useQuery({
    queryKey: ['admin', 'users'],
    queryFn: async () => must(await api.GET('/admin/users')).users,
  })
}

export function useAddMember() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({
      id,
      role,
      personId,
    }: {
      id: string
      role: 'owner' | 'member'
      personId?: string
    }) =>
      must(
        await api.POST('/admin/users/{id}/household', {
          params: { path: { id } },
          body: { role, personId },
        }),
      ),
    onSuccess: () => qc.invalidateQueries(),
  })
}

export function useRemoveMember() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (id: string) =>
      must(await api.DELETE('/admin/users/{id}/household', { params: { path: { id } } })),
    onSuccess: () => qc.invalidateQueries(),
  })
}

export function useRevokeSessions() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (id: string) => {
      mustOk(await api.DELETE('/admin/users/{id}/sessions', { params: { path: { id } } }))
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ['admin'] }),
  })
}

export type Telemetry = components['schemas']['AdminTelemetry']

export function useTelemetry(days: number) {
  return useQuery({
    queryKey: ['admin', 'telemetry', days],
    queryFn: async () => must(await api.GET('/admin/telemetry', { params: { query: { days } } })),
    refetchInterval: 60_000,
    placeholderData: keepPreviousData,
  })
}
