import { useCallback } from 'react'
import { useSearchParams } from 'react-router'

/**
 * Month and person filter live in the URL (`?month=2026-11&who=<personId>`) so a
 * view can be shared and survives a reload. `month` undefined means "the server's
 * default month"; `who` undefined means everyone.
 */
export function useMonthAndWho() {
  const [params, setParams] = useSearchParams()
  const raw = params.get('month')
  const month = raw && /^\d{4}-(0[1-9]|1[0-2])$/.test(raw) ? raw : undefined
  const who = params.get('who') || undefined

  const set = useCallback(
    (key: 'month' | 'who', value?: string) =>
      setParams(
        (prev) => {
          const next = new URLSearchParams(prev)
          if (value) next.set(key, value)
          else next.delete(key)
          return next
        },
        { replace: true },
      ),
    [setParams],
  )

  return {
    month,
    who,
    setMonth: useCallback((m?: string) => set('month', m), [set]),
    setWho: useCallback((p?: string) => set('who', p), [set]),
  }
}
