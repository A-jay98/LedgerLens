import type { ReactNode } from 'react'

export type SegmentedOption<T extends string> = { value: T; label: ReactNode; ariaLabel?: string }

/** A row of mutually exclusive buttons (aria-pressed). */
export function Segmented<T extends string>({
  options,
  value,
  onChange,
  label,
  className = '',
}: {
  options: SegmentedOption<T>[]
  value: T
  onChange: (v: T) => void
  /** Accessible name of the group. */
  label: string
  className?: string
}) {
  return (
    <fieldset
      aria-label={label}
      className={`m-0 inline-flex min-w-0 rounded-md border border-border bg-surface-2 p-0.5 ${className}`}
    >
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          aria-pressed={o.value === value}
          aria-label={o.ariaLabel}
          onClick={() => onChange(o.value)}
          className={`inline-flex h-8 items-center gap-1.5 rounded-sm px-3 text-[13px] font-medium ${
            o.value === value
              ? 'bg-surface text-ink ring-1 ring-border-strong'
              : 'text-ink-muted hover:text-ink'
          }`}
        >
          {o.label}
        </button>
      ))}
    </fieldset>
  )
}
