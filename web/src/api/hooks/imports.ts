import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { must, mustOk } from '../../lib/api'
import { api } from '../client'
import type { components } from '../schema'
import { invalidate, K, LEDGER } from './keys'

export type Import = components['schemas']['Import']
export type ImportDetail = components['schemas']['ImportDetail']
export type ImportResolveRequest = components['schemas']['ImportResolveRequest']
export type StatementStatus = components['schemas']['StatementStatus']

/** Imports still being worked on are polled so the screen follows the job. */
const isBusy = (i?: Import) => i?.status === 'queued'

export function useImports(opts: { accountId?: string; limit?: number } = {}) {
  return useQuery({
    queryKey: [K.imports, 'list', opts],
    queryFn: async () => must(await api.GET('/imports', { params: { query: opts } })).imports,
    refetchInterval: (q) => (q.state.data?.some(isBusy) ? 2000 : false),
  })
}

export function useImport(id: string | undefined) {
  return useQuery({
    queryKey: [K.imports, 'one', id],
    enabled: !!id,
    queryFn: async () =>
      must(await api.GET('/imports/{id}', { params: { path: { id: id as string } } })),
    refetchInterval: (q) => (isBusy(q.state.data?.import) ? 2000 : false),
  })
}

export function useStatementStatus() {
  return useQuery({
    queryKey: [K.statements],
    queryFn: async () => must(await api.GET('/statements')).accounts,
  })
}

/** The file is the request body, as the Shortcut posts it. */
export function useUploadStatement() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ file, accountId }: { file: File; accountId?: string }) =>
      must(
        await api.POST('/uploads', {
          params: { query: { filename: file.name, accountId } },
          body: file as unknown as string,
          bodySerializer: (b) => b as unknown as BodyInit,
          headers: { 'Content-Type': 'application/octet-stream' },
        }),
      ),
    onSuccess: () => invalidate(qc, K.imports, K.statements),
  })
}

export function useResolveImport() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ id, ...body }: ImportResolveRequest & { id: string }) =>
      mustOk(await api.POST('/imports/{id}/resolve', { params: { path: { id } }, body })),
    onSuccess: () => invalidate(qc, ...LEDGER),
  })
}

export function useRetryImport() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (id: string) =>
      mustOk(await api.POST('/imports/{id}/retry', { params: { path: { id } } })),
    onSuccess: () => invalidate(qc, ...LEDGER),
  })
}

/** Commits an unbalanced import anyway; the reason is kept in the audit trail. */
export function useForceImport() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ id, reason }: { id: string; reason: string }) =>
      must(await api.POST('/imports/{id}/force', { params: { path: { id } }, body: { reason } })),
    onSuccess: () => invalidate(qc, ...LEDGER),
  })
}

export function useDiscardImport() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (id: string) =>
      mustOk(await api.DELETE('/imports/{id}', { params: { path: { id } } })),
    onSuccess: () => invalidate(qc, K.imports, K.statements),
  })
}

/** Plain links for downloads (the session cookie authenticates them). */
export const importFileUrl = (id: string) => `/api/imports/${id}/file`
export const importRedactedUrl = (id: string) => `/api/imports/${id}/redacted`
