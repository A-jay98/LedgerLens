import type { ReactNode } from 'react'
import { Icon, type IconName } from './Icon'

export function EmptyState({
  icon,
  title,
  children,
}: {
  icon: IconName
  title: string
  children?: ReactNode
}) {
  return (
    <div className="flex flex-col items-center gap-3 rounded-lg border border-border bg-surface px-6 py-12 text-center">
      <span className="grid size-12 place-items-center rounded-full bg-brand-soft text-brand">
        <Icon name={icon} className="size-6" />
      </span>
      <h2 className="font-serif text-[22px] font-semibold leading-7">{title}</h2>
      {children && <p className="max-w-md text-sm text-ink-muted">{children}</p>}
    </div>
  )
}

export function PageHeader({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <header className="mb-6">
      <h1 className="font-serif text-[28px] font-semibold leading-[34px] tracking-tight">
        {title}
      </h1>
      {children && <p className="mt-1 text-sm text-ink-muted">{children}</p>}
    </header>
  )
}
