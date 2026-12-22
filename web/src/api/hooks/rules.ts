import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { must, mustOk } from '../../lib/api'
import { api } from '../client'
import type { components } from '../schema'
import { invalidate, K, LEDGER } from './keys'

export type Rule = components['schemas']['Rule']
export type RuleWrite = components['schemas']['RuleWrite']

export function useRules() {
  return useQuery({
    queryKey: [K.rules],
    queryFn: async () => must(await api.GET('/rules')).rules,
  })
}

export function useCreateRule() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: RuleWrite) => must(await api.POST('/rules', { body })),
    onSuccess: () => invalidate(qc, K.rules, ...LEDGER),
  })
}

export function useUpdateRule() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ id, ...body }: RuleWrite & { id: string }) =>
      must(await api.PUT('/rules/{id}', { params: { path: { id } }, body })),
    onSuccess: () => invalidate(qc, K.rules, ...LEDGER),
  })
}

export function useDeleteRule() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (id: string) =>
      mustOk(await api.DELETE('/rules/{id}', { params: { path: { id } } })),
    onSuccess: () => invalidate(qc, K.rules, ...LEDGER),
  })
}

/** What a rule would match, without saving it. */
export function usePreviewRule() {
  return useMutation({
    mutationFn: async (body: RuleWrite) => must(await api.POST('/rules/preview', { body })),
  })
}
