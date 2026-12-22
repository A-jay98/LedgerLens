import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '../../api/client'
import type { components, paths } from '../../api/schema'

export type Overview = components['schemas']['AdminOverview']
export type LogEntry = components['schemas']['LogEntry']
export type AccessEntry = components['schemas']['AccessEntry']
export type AuditEntry = components['schemas']['AuditEntry']
export type Job = components['schemas']['Job']
export type JobState = components['schemas']['JobState']
export type Setting = components['schemas']['Setting']
export type AdminUser = components['schemas']['AdminUser']
export type LogLevel = components['schemas']['LogLevel']

/** A problem document the server answered with. */
export class ApiError extends Error {
  constructor(
    public code: string,
    message: string,
  ) {
    super(message)
  }
}

type Result<T> = { data?: T; error?: unknown }

/** Unwraps an openapi-fetch result, turning a problem document into an ApiError. */
export function must<T>({ data, error }: Result<T>): T {
  if (error || data === undefined) {
    const p = (error ?? {}) as { code?: string; detail?: string; title?: string }
    throw new ApiError(p.code ?? 'unknown', p.detail ?? p.title ?? 'Request failed')
  }
  return data
}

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
    mutationFn: async ({ id, role }: { id: string; role: 'owner' | 'member' }) =>
      must(
        await api.POST('/admin/users/{id}/household', { params: { path: { id } }, body: { role } }),
      ),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['admin'] }),
  })
}

export function useRevokeSessions() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (id: string) => {
      const res = await api.DELETE('/admin/users/{id}/sessions', { params: { path: { id } } })
      if (res.error) must(res)
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ['admin'] }),
  })
}
