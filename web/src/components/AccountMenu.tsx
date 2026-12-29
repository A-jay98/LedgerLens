import { Link } from 'react-router'
import { Icon, type IconName } from './Icon'
import { Sheet } from './Sheet'
import { ThemeToggle } from './ThemeToggle'

const row =
  'flex h-11 items-center gap-3 rounded-md px-3 font-medium text-ink no-underline hover:bg-surface-2'

/** Household, profile and admin live one level down, behind the avatar. */
export function AccountMenu({
  open,
  onClose,
  isAdmin,
}: {
  open: boolean
  onClose: () => void
  isAdmin: boolean
}) {
  const items: { to: string; label: string; icon: IconName }[] = [
    { to: '/household', label: 'Household', icon: 'users' },
    { to: '/profile', label: 'Profile', icon: 'user' },
    ...(isAdmin ? [{ to: '/admin', label: 'Admin', icon: 'cog' as const }] : []),
  ]
  return (
    <Sheet open={open} onClose={onClose} title="Settings">
      <nav aria-label="Settings" className="flex flex-col gap-0.5">
        {items.map((i) => (
          <Link key={i.to} to={i.to} onClick={onClose} className={row}>
            <Icon name={i.icon} />
            {i.label}
          </Link>
        ))}
        <ThemeToggle withLabel />
      </nav>
    </Sheet>
  )
}
