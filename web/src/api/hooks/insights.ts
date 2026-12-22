import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { must } from '../../lib/api'
import { api } from '../client'
import type { components, paths } from '../schema'
import { invalidate, K } from './keys'

export type MonthInfo = components['schemas']['MonthInfo']
export type HomeSummary = components['schemas']['HomeSummary']
export type FlowSummary = components['schemas']['FlowSummary']
export type Trends = components['schemas']['Trends']
export type Bills = components['schemas']['Bills']
export type Recurring = components['schemas']['Recurring']

/** Months with data and the default one to open. */
export function useMonths() {
  return useQuery({
    queryKey: [K.months],
    queryFn: async () => must(await api.GET('/months')),
    staleTime: 60_000,
  })
}

// `month` undefined means the server's default month. Pass `who` (a person id) to filter.

export function useHome(month?: string, who?: string) {
  return useQuery({
    queryKey: [K.insights, 'home', month, who],
    queryFn: async () =>
      must(await api.GET('/insights/home', { params: { query: { month, personId: who } } })),
    placeholderData: keepPreviousData,
  })
}

export function useFlow(month?: string, who?: string) {
  return useQuery({
    queryKey: [K.insights, 'flow', month, who],
    queryFn: async () =>
      must(await api.GET('/insights/flow', { params: { query: { month, personId: who } } })),
    placeholderData: keepPreviousData,
  })
}

export function useTrends(months?: number, who?: string) {
  return useQuery({
    queryKey: [K.insights, 'trends', months, who],
    queryFn: async () =>
      must(await api.GET('/insights/trends', { params: { query: { months, personId: who } } })),
    placeholderData: keepPreviousData,
  })
}

export function useBills(who?: string) {
  return useQuery({
    queryKey: [K.insights, 'bills', who],
    queryFn: async () =>
      must(await api.GET('/insights/bills', { params: { query: { personId: who } } })),
    placeholderData: keepPreviousData,
  })
}

type RecurringPatch = NonNullable<
  paths['/recurring/{id}']['patch']['requestBody']
>['content']['application/json']

export function useUpdateRecurring() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ id, ...body }: RecurringPatch & { id: string }) =>
      must(await api.PATCH('/recurring/{id}', { params: { path: { id } }, body })),
    onSuccess: () => invalidate(qc, K.insights),
  })
}
