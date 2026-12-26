import { useState } from 'react'
import { Link } from 'react-router'
import {
  useArchiveCategory,
  useCategories,
  useCategoryIndex,
  useCreateCategory,
  useSuggestAgain,
  useUpdateCategory,
} from '../../api/hooks/categories'
import { Banner } from '../../components/Banner'
import { Chip } from '../../components/Chip'
import { Icon, type IconName, iconName } from '../../components/Icon'
import { Sheet } from '../../components/Sheet'
import { btn, btnPrimary, ErrorLine, Loading } from '../../components/ui'
import type { Category, CategoryIndex, CategoryNode } from '../../lib/categories'
import { confirmBtn, control, Field, Select } from './fields'

const MAX_DEPTH = 4
const ICONS: IconName[] = [
  'home',
  'food',
  'car',
  'bag',
  'repeat',
  'heart',
  'plane',
  'bolt',
  'wallet',
  'receipt',
  'dollar',
  'flame',
  'star',
  'trophy',
  'target',
  'cal',
  'inbox',
  'cog',
  'dots',
]
const SLOTS = [1, 2, 3, 4, 5, 6, 7, 8, 0]

type Editing = { category?: Category; parentId?: string } | null

const depthOf = (index: CategoryIndex, id: string) => index.path(id).split(' › ').length

export function Categories() {
  const { index, ...query } = useCategoryIndex()
  const [editing, setEditing] = useState<Editing>(null)
  const again = useSuggestAgain()
  return (
    <section className="flex flex-col gap-4">
      <div className="flex items-center justify-between gap-3">
        <p className="text-sm text-ink-muted">
          Sub-categories share their parent's colour and type. Up to {MAX_DEPTH} levels.
        </p>
        <button
          type="button"
          className={`${btnPrimary} shrink-0 whitespace-nowrap`}
          onClick={() => setEditing({})}
        >
          <Icon name="plus" className="mr-1 inline size-4" />
          Add category
        </button>
      </div>
      <div className="flex flex-wrap items-center gap-3 text-sm text-ink-muted">
        <button
          type="button"
          className={btn}
          disabled={again.isPending}
          onClick={() => again.mutate()}
        >
          Suggest categories again
        </button>
        <span role="status">
          {again.data
            ? again.data.merchants === 0
              ? 'Nothing to ask again: every merchant without a category was asked after your last change.'
              : `Queued ${again.data.merchants} ${again.data.merchants === 1 ? 'merchant' : 'merchants'} to ask again. Anything the daily request limit holds back waits for the next run. Results show up in Review.`
            : 'After adding a category, ask the language model about merchants it could not place.'}
        </span>
        <ErrorLine error={again.error} />
      </div>
      <Loading query={query} />
      <ul className={'rounded-lg border border-border bg-surface flex flex-col'}>
        {index.tree.map((n) => (
          <Row key={n.category.id} node={n} index={index} depth={1} onEdit={setEditing} />
        ))}
      </ul>
      <Sheet
        open={!!editing}
        onClose={() => setEditing(null)}
        title={editing?.category ? 'Edit category' : 'Add category'}
      >
        {editing && (
          <CategoryForm
            key={editing.category?.id ?? `new-${editing.parentId ?? ''}`}
            category={editing.category}
            parentId={editing.parentId}
            onDone={() => setEditing(null)}
          />
        )}
      </Sheet>
    </section>
  )
}

function Row({
  node,
  index,
  depth,
  onEdit,
}: {
  node: CategoryNode
  index: CategoryIndex
  depth: number
  onEdit: (e: Editing) => void
}) {
  const c = node.category
  return (
    <li className="border-b border-border last:border-b-0">
      <div
        className="flex items-center gap-2 py-2 pr-3"
        style={{ paddingLeft: `${12 + (depth - 1) * 20}px` }}
      >
        <i
          aria-hidden="true"
          className="size-2.5 shrink-0 rounded-full"
          style={{ background: index.color(c.id) }}
        />
        <Icon name={iconName(c.icon)} className="size-4 text-ink-muted" />
        <span className="min-w-0 flex-1 truncate text-sm font-medium">{c.name}</span>
        {depth === 1 && c.kind === 'income' && <Chip tone="good">Money in</Chip>}
        <Link
          to={`/transactions?category=${c.id}&month=all`}
          className="h-8 rounded-md px-2 text-sm leading-8 text-ink-muted hover:bg-surface-2"
          aria-label={`See transactions in ${c.name}`}
        >
          View
        </Link>
        {depth < MAX_DEPTH && (
          <button
            type="button"
            className="h-8 rounded-md px-2 text-sm text-ink-muted hover:bg-surface-2"
            aria-label={`Add under ${c.name}`}
            onClick={() => onEdit({ parentId: c.id })}
          >
            + Sub
          </button>
        )}
        <button
          type="button"
          className="h-8 rounded-md px-2 text-sm font-medium hover:bg-surface-2"
          aria-label={`Edit ${c.name}`}
          onClick={() => onEdit({ category: c })}
        >
          Edit
        </button>
      </div>
      {node.children.length > 0 && (
        <ul>
          {node.children.map((ch) => (
            <Row key={ch.category.id} node={ch} index={index} depth={depth + 1} onEdit={onEdit} />
          ))}
        </ul>
      )}
    </li>
  )
}

export function CategoryForm({
  category,
  parentId: initialParent,
  onDone,
}: {
  category?: Category
  parentId?: string
  onDone: () => void
}) {
  const { index } = useCategoryIndex()
  const { data: all } = useCategories()
  const create = useCreateCategory()
  const update = useUpdateCategory()
  const archive = useArchiveCategory()
  const [name, setName] = useState(category?.name ?? '')
  const [parentId, setParentId] = useState(
    category ? (category.parentId ?? '') : (initialParent ?? ''),
  )
  const [kind, setKind] = useState<Category['kind']>(category?.kind ?? 'spend')
  const [slot, setSlot] = useState(category?.colorSlot ?? 1)
  const [icon, setIcon] = useState(category?.icon || 'dots')
  const [confirmArchive, setConfirmArchive] = useState(false)

  const parent = parentId ? index.byId.get(parentId) : undefined
  // A category can't go under itself or its own descendants, and depth stays within the limit.
  const own = new Set<string>()
  if (category) {
    const walk = (id: string) => {
      own.add(id)
      for (const ch of index.childrenOf(id)) walk(ch.id)
    }
    walk(category.id)
  }
  const subtreeHeight = (id: string): number =>
    1 +
    Math.max(
      0,
      ...index
        .childrenOf(id)
        .filter((c) => !c.archived)
        .map((c) => subtreeHeight(c.id)),
    )
  const height = category ? subtreeHeight(category.id) : 1
  const parents = (all ?? []).filter(
    (c) => !c.archived && !own.has(c.id) && depthOf(index, c.id) + height <= MAX_DEPTH,
  )

  const m = category ? update : create
  const trimmed = name.trim()
  const submit = () => {
    if (!trimmed) return
    const body = {
      name: trimmed,
      icon,
      ...(category && { sort: category.sort }),
      ...(parent ? { parentId: parent.id, kind: parent.kind } : { kind, colorSlot: slot }),
    }
    if (category) update.mutate({ id: category.id, ...body }, { onSuccess: onDone })
    else create.mutate(body, { onSuccess: onDone })
  }

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        submit()
      }}
    >
      <Field label="Name">
        {(id) => (
          <input
            id={id}
            className={control}
            value={name}
            maxLength={60}
            onChange={(e) => setName(e.target.value)}
          />
        )}
      </Field>
      <Field label="Under">
        {(id) => (
          <Select
            id={id}
            value={parentId}
            onChange={setParentId}
            options={[
              { value: '', label: 'Top level' },
              ...parents.map((c) => ({ value: c.id, label: index.path(c.id) })),
            ]}
          />
        )}
      </Field>
      {parent ? (
        <p className="text-sm text-ink-muted">
          Takes the {parent.kind === 'income' ? 'money in' : 'spending'} type and colour of{' '}
          {index.path(parent.id)}.
        </p>
      ) : (
        <>
          <fieldset className="m-0 flex min-w-0 flex-col gap-1 border-0 p-0">
            <legend className="mb-1 text-xs font-semibold uppercase tracking-wide text-ink-muted">
              Type
            </legend>
            <div className="flex gap-2">
              {(['spend', 'income'] as const).map((k) => (
                <button
                  key={k}
                  type="button"
                  aria-pressed={kind === k}
                  onClick={() => setKind(k)}
                  className={`${btn} ${kind === k ? 'bg-surface-2 ring-1 ring-ink' : ''}`}
                >
                  {k === 'spend' ? 'Spending' : 'Money in'}
                </button>
              ))}
            </div>
          </fieldset>
          <fieldset className="m-0 flex min-w-0 flex-col gap-1 border-0 p-0">
            <legend className="mb-1 text-xs font-semibold uppercase tracking-wide text-ink-muted">
              Colour
            </legend>
            <div className="flex flex-wrap gap-2">
              {SLOTS.map((s) => (
                <button
                  key={s}
                  type="button"
                  aria-pressed={slot === s}
                  aria-label={s === 0 ? 'Colour: neutral' : `Colour ${s}`}
                  onClick={() => setSlot(s)}
                  className={`grid size-9 place-items-center rounded-full text-xs font-bold text-white ${
                    slot === s ? 'ring-2 ring-ink ring-offset-2 ring-offset-surface' : ''
                  }`}
                  style={{ background: `var(--cat-${s === 0 ? 'other' : s})` }}
                >
                  {s === 0 ? '–' : s}
                </button>
              ))}
            </div>
          </fieldset>
        </>
      )}
      <fieldset className="m-0 flex min-w-0 flex-col gap-1 border-0 p-0">
        <legend className="mb-1 text-xs font-semibold uppercase tracking-wide text-ink-muted">
          Icon
        </legend>
        <div className="flex flex-wrap gap-1.5">
          {ICONS.map((n) => (
            <button
              key={n}
              type="button"
              aria-pressed={icon === n}
              aria-label={`Icon ${n}`}
              onClick={() => setIcon(n)}
              className={`grid size-9 place-items-center rounded-md border ${
                icon === n
                  ? 'border-ink bg-surface-2 ring-1 ring-ink'
                  : 'border-border hover:bg-surface-2'
              }`}
            >
              <Icon name={n} className="size-4" />
            </button>
          ))}
        </div>
      </fieldset>
      <ErrorLine error={m.error ?? archive.error} />
      {confirmArchive && (
        <Banner tone="warn" title="Archive this category?">
          Existing transactions keep it. It is refused while rules or sub-categories use it.
        </Banner>
      )}
      <div className="flex flex-wrap gap-2">
        <button type="submit" className={btnPrimary} disabled={!trimmed || m.isPending}>
          Save
        </button>
        <button type="button" className={btn} onClick={onDone}>
          Cancel
        </button>
        {category && (
          <button
            type="button"
            className={`${confirmBtn} ml-auto`}
            disabled={archive.isPending}
            onClick={() =>
              confirmArchive
                ? archive.mutate(category.id, { onSuccess: onDone })
                : setConfirmArchive(true)
            }
          >
            {confirmArchive ? 'Yes, archive' : 'Archive'}
          </button>
        )}
      </div>
    </form>
  )
}
