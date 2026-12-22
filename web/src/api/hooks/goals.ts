import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { must, mustOk } from '../../lib/api'
import { api } from '../client'
import type { components } from '../schema'
import { invalidate, K } from './keys'

export type Goal = components['schemas']['Goal']
export type GoalWrite = components['schemas']['GoalWrite']
export type Goals = components['schemas']['Goals']

export function useGoals(month?: string) {
  return useQuery({
    queryKey: [K.goals, month],
    queryFn: async () => must(await api.GET('/goals', { params: { query: { month } } })),
  })
}

export function useSetGoal() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: GoalWrite) => must(await api.PUT('/goals', { body })),
    onSuccess: () => invalidate(qc, K.goals, K.insights),
  })
}

export function useDeleteGoal() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (id: string) =>
      mustOk(await api.DELETE('/goals/{id}', { params: { path: { id } } })),
    onSuccess: () => invalidate(qc, K.goals, K.insights),
  })
}
