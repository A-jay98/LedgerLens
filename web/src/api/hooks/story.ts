import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { must } from '../../lib/api'
import { api } from '../client'
import type { components } from '../schema'
import { invalidate, K } from './keys'

export type Story = components['schemas']['Story']
export type StoryPlayer = components['schemas']['StoryPlayer']
export type Dare = components['schemas']['Dare']
export type DareKind = components['schemas']['DareKind']
export type PersonDare = components['schemas']['PersonDare']

/** The monthly story; `month` defaults to the latest complete month. */
export function useStory(month?: string) {
  return useQuery({
    queryKey: [K.story, month],
    queryFn: async () => must(await api.GET('/story', { params: { query: { month } } })),
  })
}

export function useGuessStory(month: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (guessCents: number) =>
      must(
        await api.PUT('/story/{month}/guess', {
          params: { path: { month } },
          body: { guessCents },
        }),
      ),
    onSuccess: () => invalidate(qc, K.story),
  })
}

export function useFinishStory(month: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (dare?: DareKind) =>
      must(
        await api.POST('/story/{month}/finish', { params: { path: { month } }, body: { dare } }),
      ),
    onSuccess: () => invalidate(qc, K.story, K.goals),
  })
}
