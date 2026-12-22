import { useState } from 'react'
import { useCategoryIndex } from '../api/hooks/categories'
import type { Category, CategoryNode } from '../lib/categories'
import { Icon, iconName } from './Icon'

/**
 * Pick a category: top level first, then its children. `onChange` fires with a leaf
 * (a child, or a top-level category that has none). `kind` limits to spend or income.
 * With `allowGroups`, a category that has children can also be picked as a whole
 * ("All Food"), for things that cover everything under it, such as a spending cap.
 */
export function CategoryPicker({
  value,
  onChange,
  kind,
  allowGroups = false,
}: {
  value?: string
  onChange: (categoryId: string) => void
  kind?: Category['kind']
  allowGroups?: boolean
}) {
  const { index } = useCategoryIndex()
  const roots = index.tree.filter((n) => !kind || n.category.kind === kind)
  const selectedRoot = value ? index.root(value)?.id : undefined
  const [openId, setOpenId] = useState<string | undefined>()
  // Until a parent is clicked, follow the value (it may arrive after categories load).
  const open = roots.find((n) => n.category.id === (openId ?? selectedRoot))

  const choose = (n: CategoryNode) => {
    if (n.children.length === 0) onChange(n.category.id)
    else setOpenId(n.category.id)
  }

  return (
    <div className="flex flex-col gap-3">
      <div>
        <p className="mb-2 text-xs font-semibold uppercase tracking-wide text-ink-muted">
          Category
        </p>
        <fieldset aria-label="Category" className="m-0 flex min-w-0 flex-wrap gap-2 border-0 p-0">
          {roots.map((n) => (
            <Option
              key={n.category.id}
              cat={n.category}
              color={index.color(n.category.id)}
              pressed={n.category.id === (open?.category.id ?? selectedRoot)}
              onClick={() => choose(n)}
            />
          ))}
        </fieldset>
      </div>
      {open && (
        <div>
          <p className="mb-2 text-xs font-semibold uppercase tracking-wide text-ink-muted">
            {open.category.name} ›
          </p>
          <fieldset
            aria-label={`${open.category.name} subcategory`}
            className="m-0 flex min-w-0 flex-wrap gap-2 border-0 p-0"
          >
            {allowGroups && (
              <Option
                cat={open.category}
                label={`All ${open.category.name}`}
                color={index.color(open.category.id)}
                pressed={open.category.id === value}
                onClick={() => onChange(open.category.id)}
              />
            )}
            {open.children.map((n) => (
              <Option
                key={n.category.id}
                cat={n.category}
                color={index.color(n.category.id)}
                pressed={n.category.id === value}
                onClick={() => onChange(n.category.id)}
              />
            ))}
          </fieldset>
        </div>
      )}
    </div>
  )
}

function Option({
  cat,
  label,
  color,
  pressed,
  onClick,
}: {
  cat: Category
  label?: string
  color: string
  pressed: boolean
  onClick: () => void
}) {
  return (
    <button
      type="button"
      aria-pressed={pressed}
      onClick={onClick}
      className={`inline-flex h-9 items-center gap-1.5 rounded-full border px-3 text-sm font-medium ${
        pressed
          ? 'border-ink bg-surface-2 ring-1 ring-ink'
          : 'border-border-strong bg-surface hover:bg-surface-2'
      }`}
    >
      <i aria-hidden="true" className="size-2 rounded-full" style={{ background: color }} />
      <Icon name={iconName(cat.icon)} className="size-4" />
      {label ?? cat.name}
    </button>
  )
}
