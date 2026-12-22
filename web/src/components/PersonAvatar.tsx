import { usePersons } from '../api/hooks/household'

const initials = (name: string) =>
  name
    .trim()
    .split(/\s+/)
    .slice(0, 2)
    .map((w) => w[0]?.toUpperCase() ?? '')
    .join('')

/**
 * Initials in a circle. The first person is filled, everyone else outlined, so two people
 * stay distinguishable without colour; `joint` (shared by both) is half filled.
 */
export function PersonAvatar({
  personId,
  joint,
  className = 'size-6',
}: {
  personId?: string
  joint?: boolean
  className?: string
}) {
  const { data } = usePersons()
  const idx = data?.findIndex((p) => p.id === personId) ?? -1
  const person = idx >= 0 ? data?.[idx] : undefined
  const name = joint ? 'Joint' : (person?.displayName ?? 'Unassigned')
  const style = joint
    ? 'text-transparent shadow-[inset_0_0_0_1.5px_var(--ink)] bg-[linear-gradient(90deg,var(--ink)_50%,transparent_50%)]'
    : idx === 0
      ? 'bg-ink text-surface'
      : 'text-ink shadow-[inset_0_0_0_1.5px_var(--ink)]'
  return (
    <span
      role="img"
      aria-label={name}
      title={name}
      className={`inline-grid shrink-0 place-items-center rounded-full text-[11px] font-semibold leading-none ${style} ${className}`}
    >
      {joint ? '' : person ? initials(person.displayName) : '?'}
    </span>
  )
}
