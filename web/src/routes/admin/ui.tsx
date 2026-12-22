import type { ReactNode } from 'react'

export const card = 'rounded-lg border border-border bg-surface p-5'
export const btn =
  'h-9 rounded-md border border-border-strong px-3 text-sm font-medium hover:bg-surface-2 disabled:opacity-50'
export const input = 'h-9 rounded-md border border-border-strong bg-bg px-3 text-sm'

export function Loading({ query }: { query: { isPending: boolean; isError: boolean } }) {
  if (query.isError)
    return <p className="text-sm text-danger">Could not load this. Try again shortly.</p>
  if (query.isPending) return <p className="text-sm text-ink-muted">Loading…</p>
  return null
}

export function ErrorLine({ error }: { error: unknown }) {
  if (!error) return null
  return (
    <p role="alert" className="text-sm text-danger">
      {error instanceof Error ? error.message : 'Something went wrong'}
    </p>
  )
}

const TONES = {
  ok: 'bg-brand-soft text-brand',
  warn: 'bg-warn-soft text-warn',
  bad: 'bg-danger-soft text-danger',
  idle: 'bg-surface-2 text-ink-muted',
} as const

export function Pill({
  tone = 'idle',
  children,
}: {
  tone?: keyof typeof TONES
  children: ReactNode
}) {
  return (
    <span className={`inline-block rounded-sm px-2 py-0.5 text-xs font-semibold ${TONES[tone]}`}>
      {children}
    </span>
  )
}

export function Table({ head, children }: { head: string[]; children: ReactNode }) {
  return (
    <div className="overflow-x-auto rounded-lg border border-border bg-surface">
      <table className="w-full text-left text-sm">
        <thead className="border-b border-border text-xs uppercase tracking-wide text-ink-muted">
          <tr>
            {head.map((h) => (
              <th key={h} className="px-3 py-2 font-semibold">
                {h}
              </th>
            ))}
          </tr>
        </thead>
        <tbody className="divide-y divide-border">{children}</tbody>
      </table>
    </div>
  )
}

export const td = 'px-3 py-2 align-top'

export function when(iso?: string) {
  return iso ? new Date(iso).toLocaleString() : ''
}

export function bytes(n: number) {
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let i = 0
  let v = n
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024
    i++
  }
  return `${v.toFixed(i === 0 ? 0 : 1)} ${units[i]}`
}

export function uptime(since: string, now = Date.now()) {
  const s = Math.max(0, Math.floor((now - new Date(since).getTime()) / 1000))
  const d = Math.floor(s / 86400)
  const h = Math.floor((s % 86400) / 3600)
  const m = Math.floor((s % 3600) / 60)
  return d ? `${d}d ${h}h` : h ? `${h}h ${m}m` : `${m}m`
}
