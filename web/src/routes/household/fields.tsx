import { type ReactNode, useId } from 'react'
import { input } from '../../components/ui'

/** A labelled form control; `children` receives the id to put on the control. */
export function Field({
  label,
  hint,
  children,
}: {
  label: string
  hint?: string
  children: (id: string) => ReactNode
}) {
  const id = useId()
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <label htmlFor={id} className="text-xs font-semibold uppercase tracking-wide text-ink-muted">
        {label}
      </label>
      {children(id)}
      {hint && <p className="text-xs text-ink-muted">{hint}</p>}
    </div>
  )
}

export const control = `${input} w-full min-w-0`

export function Select({
  id,
  value,
  onChange,
  options,
}: {
  id?: string
  value: string
  onChange: (v: string) => void
  options: { value: string; label: string }[]
}) {
  return (
    <select id={id} value={value} onChange={(e) => onChange(e.target.value)} className={control}>
      {options.map((o) => (
        <option key={o.value} value={o.value}>
          {o.label}
        </option>
      ))}
    </select>
  )
}

/** Two-step delete: first click asks, second confirms. */
export const confirmBtn = 'h-9 rounded-md px-3 text-sm font-medium text-danger hover:bg-danger-soft'
