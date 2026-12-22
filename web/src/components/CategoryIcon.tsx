import { Icon, iconName } from './Icon'

/** A category's icon on a tile tinted with its colour. `color` is a CSS colour, e.g. `var(--cat-2)`. */
export function CategoryIcon({
  icon,
  color,
  className = 'size-8',
}: {
  icon?: string
  color: string
  className?: string
}) {
  return (
    <span
      aria-hidden="true"
      className={`grid shrink-0 place-items-center rounded-md ${className}`}
      style={{
        background: `color-mix(in srgb, ${color} 16%, var(--surface))`,
        color: `color-mix(in srgb, ${color} 75%, var(--ink))`,
      }}
    >
      <Icon name={iconName(icon)} className="size-[60%]" />
    </span>
  )
}
