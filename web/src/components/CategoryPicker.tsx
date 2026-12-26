import { useState } from 'react'
import { Link } from 'react-router'
import { useCategoryIndex, useCreateCategory } from '../api/hooks/categories'
import type { Category, CategoryNode } from '../lib/categories'
import { Icon, iconName } from './Icon'
import { ErrorLine } from './ui'

/**
 * Pick a category: top level first, then its children. `onChange` fires with a leaf
 * (a child, or a top-level category that has none). `kind` limits to spend or income.
 * With `allowGroups`, a category that has children can also be picked as a whole
 * ("All Food"), for things that cover everything under it, such as a spending cap.
 * A category (or sub-category of the open one) can be added in place; it is picked straight
 * away and nothing else on the screen is lost. `creatable={false}` hides that.
 */
export function CategoryPicker({
  value,
  onChange,
  kind,
  allowGroups = false,
  creatable = true,
}: {
  value?: string
  onChange: (categoryId: string) => void
  kind?: Category['kind']
  allowGroups?: boolean
  creatable?: boolean
}) {
  const { index } = useCategoryIndex()
  const roots = index.tree.filter((n) => !kind || n.category.kind === kind)
  const selectedRoot = value ? index.root(value)?.id : undefined
  const [openId, setOpenId] = useState<string | undefined>()
  // Until a parent is clicked, follow the value (it may arrive after categories load).
  const open = roots.find((n) => n.category.id === (openId ?? selectedRoot))

  const create = useCreateCategory()
  const [adding, setAdding] = useState<'root' | 'sub' | null>(null)
  const [name, setName] = useState('')
  const newKind = kind ?? 'spend'
  // A new top-level category takes the colour the fewest others use.
  const usage = new Map<number, number>()
  for (const n of index.tree)
    usage.set(n.category.colorSlot, (usage.get(n.category.colorSlot) ?? 0) + 1)
  const slot = [1, 2, 3, 4, 5, 6, 7, 8].reduce((a, b) =>
    (usage.get(b) ?? 0) < (usage.get(a) ?? 0) ? b : a,
  )
  const add = () => {
    const trimmed = name.trim()
    if (!trimmed) return
    const parent = adding === 'sub' ? open?.category : undefined
    create.mutate(
      parent
        ? { name: trimmed, parentId: parent.id, kind: parent.kind }
        : { name: trimmed, kind: newKind, colorSlot: slot },
      {
        onSuccess: (c) => {
          setName('')
          setAdding(null)
          if (!parent) setOpenId(undefined)
          onChange(c.id)
        },
      },
    )
  }
  const adder = (scope: 'root' | 'sub', label: string) =>
    adding === scope ? (
      // Not a <form>: the picker sits inside forms (rules, goals), which cannot nest.
      <div className="flex items-center gap-2">
        <input
          aria-label={label}
          // biome-ignore lint/a11y/noAutofocus: the person just asked for this field
          autoFocus
          className="h-9 min-w-0 flex-1 rounded-full border border-border-strong bg-bg px-3 text-sm"
          maxLength={60}
          placeholder="Name"
          value={name}
          onChange={(e) => setName(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') {
              e.preventDefault()
              add()
            }
          }}
        />
        <button
          type="button"
          onClick={add}
          className="h-9 rounded-full bg-ink px-3 text-sm font-medium text-bg"
          disabled={!name.trim() || create.isPending}
        >
          Add
        </button>
        <button
          type="button"
          aria-label="Cancel adding"
          className="h-9 px-2 text-sm text-ink-muted"
          onClick={() => setAdding(null)}
        >
          Cancel
        </button>
      </div>
    ) : (
      <button
        type="button"
        onClick={() => {
          setName('')
          setAdding(scope)
        }}
        className="inline-flex h-9 items-center gap-1 rounded-full border border-dashed border-border-strong px-3 text-sm text-ink-muted hover:bg-surface-2"
      >
        + {label}
      </button>
    )

  const choose = (n: CategoryNode) => {
    if (n.children.length === 0) onChange(n.category.id)
    else {
      setOpenId(n.category.id)
      if (adding === 'sub') setAdding(null)
    }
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
          {creatable && adding !== 'root' && adder('root', 'New category')}
        </fieldset>
        {creatable && adding === 'root' && (
          <div className="mt-2">{adder('root', 'New category')}</div>
        )}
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
            {creatable && adding !== 'sub' && adder('sub', 'New sub-category')}
          </fieldset>
          {creatable && adding === 'sub' && (
            <div className="mt-2">{adder('sub', 'New sub-category')}</div>
          )}
        </div>
      )}
      <ErrorLine error={create.error} />
      {creatable && (
        <Link to="/household?tab=categories" className="text-xs text-ink-muted underline">
          Manage categories
        </Link>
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
