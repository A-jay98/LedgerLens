import { useCategoryIndex } from '../api/hooks/categories'
import { Icon, iconName } from './Icon'

/**
 * A category as colour dot, icon and path name. `suggested` draws it dashed (not yet
 * accepted); no `categoryId` shows the empty state. Pass `onClick` to make it a button.
 */
export function CategoryPill({
  categoryId,
  suggested,
  onClick,
  emptyLabel = 'Uncategorised',
}: {
  categoryId?: string
  suggested?: boolean
  onClick?: () => void
  emptyLabel?: string
}) {
  const { index } = useCategoryIndex()
  const cat = categoryId ? index.byId.get(categoryId) : undefined
  const color = index.color(categoryId)
  const label = cat ? index.path(categoryId) : emptyLabel
  const cls = `inline-flex h-7 max-w-full items-center gap-1.5 rounded-full border px-2.5 text-[13px] font-medium ${
    cat ? 'bg-surface text-ink' : 'bg-transparent text-ink-muted'
  } ${suggested || !cat ? 'border-dashed border-border-strong' : 'border-border'} ${
    onClick ? 'cursor-pointer hover:bg-surface-2' : ''
  }`
  const inner = (
    <>
      {cat ? (
        <>
          <i
            aria-hidden="true"
            className="size-2 shrink-0 rounded-full"
            style={{ background: color }}
          />
          <Icon name={iconName(cat.icon)} className="size-3.5" />
        </>
      ) : (
        <Icon name="pencil" className="size-3.5" />
      )}
      <span className="truncate">{label}</span>
      {suggested && <span className="sr-only"> (suggested)</span>}
    </>
  )
  return onClick ? (
    <button type="button" onClick={onClick} className={cls}>
      {inner}
    </button>
  ) : (
    <span className={cls}>{inner}</span>
  )
}
