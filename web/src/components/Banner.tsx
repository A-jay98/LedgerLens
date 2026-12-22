import type { ReactNode } from 'react'
import { Icon, type IconName } from './Icon'

const TONES = {
  info: { box: 'border-border bg-surface', icon: 'text-brand', name: 'eye' },
  warn: { box: 'border-warn/40 bg-warn-soft', icon: 'text-warn', name: 'alert' },
  bad: { box: 'border-danger/40 bg-danger-soft', icon: 'text-danger', name: 'alert' },
  ok: { box: 'border-brand/30 bg-brand-soft', icon: 'text-brand', name: 'check' },
} as const satisfies Record<string, { box: string; icon: string; name: IconName }>

/** A notice with an optional bold title and an action (button or link) on the right. */
export function Banner({
  tone = 'info',
  title,
  children,
  action,
}: {
  tone?: keyof typeof TONES
  title?: string
  children?: ReactNode
  action?: ReactNode
}) {
  const t = TONES[tone]
  return (
    <div
      role={tone === 'bad' ? 'alert' : 'status'}
      className={`flex items-start gap-3 rounded-lg border p-3 text-sm ${t.box}`}
    >
      <Icon name={t.name} className={`mt-0.5 size-5 ${t.icon}`} />
      <div className="min-w-0 flex-1">
        {title && <strong className="block font-semibold">{title}</strong>}
        {children && <div className="text-ink-muted">{children}</div>}
      </div>
      {action && <div className="shrink-0">{action}</div>}
    </div>
  )
}
