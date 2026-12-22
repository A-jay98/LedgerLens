import type { ReactNode } from 'react'
import { Icon, type IconName } from './Icon'

const TONES = {
  plain: 'bg-surface-2 text-ink',
  good: 'bg-[var(--positive-soft)] text-positive',
  warn: 'bg-warn-soft text-warn',
  brand: 'bg-brand-soft text-brand',
  bad: 'bg-danger-soft text-danger',
} as const

/** Small rounded label with an optional icon. */
export function Chip({
  tone = 'plain',
  icon,
  children,
}: {
  tone?: keyof typeof TONES
  icon?: IconName
  children: ReactNode
}) {
  return (
    <span
      className={`inline-flex h-7 items-center gap-1.5 whitespace-nowrap rounded-full px-2.5 text-[13px] font-medium ${TONES[tone]}`}
    >
      {icon && <Icon name={icon} className="size-3.5" />}
      {children}
    </span>
  )
}
