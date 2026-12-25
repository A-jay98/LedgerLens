import { NavLink, Outlet, useLocation } from 'react-router'
import { Onboarding } from '../routes/Onboarding'
import { useReviewCount } from '../routes/transactions/useReviewCount'
import { useMe } from '../session'
import { Icon, type IconName } from './Icon'
import { Wordmark } from './Logo'
import { ThemeToggle } from './ThemeToggle'
import { Loading } from './ui'

type Item = { to: string; label: string; icon: IconName }

const MAIN: Item[] = [
  { to: '/', label: 'Home', icon: 'home' },
  { to: '/flow', label: 'Flow', icon: 'flow' },
  { to: '/trends', label: 'Trends', icon: 'trend' },
  { to: '/bills', label: 'Bills', icon: 'receipt' },
  { to: '/goals', label: 'Goals', icon: 'trophy' },
]
const WORK: Item[] = [
  { to: '/transactions', label: 'Transactions', icon: 'list' },
  { to: '/statements', label: 'Statements', icon: 'upload' },
  { to: '/review', label: 'Review', icon: 'inbox' },
]

const side = ({ isActive }: { isActive: boolean }) =>
  `flex h-11 items-center gap-3 rounded-md px-3 font-medium no-underline hover:bg-surface-2 ${
    isActive ? 'bg-brand-soft text-brand' : 'text-ink-muted hover:text-ink'
  }`
const tab = ({ isActive }: { isActive: boolean }) =>
  `flex flex-1 flex-col items-center justify-center gap-0.5 py-2 text-[11px] font-medium no-underline ${
    isActive ? 'text-brand' : 'text-ink-muted'
  }`

function Group({ title }: { title: string }) {
  return (
    <div className="px-3 pb-1.5 pt-[18px] text-[11px] font-semibold uppercase tracking-[0.08em] text-ink-muted">
      {title}
    </div>
  )
}

export function AppShell() {
  const meQuery = useMe()
  const me = meQuery.data
  const { pathname } = useLocation()
  // The admin area works before a household exists: it is how one gets set up and run.
  const onboarding =
    me && me.onboarding !== 'none' && !(me.isAdmin && pathname.startsWith('/admin')) ? me : null
  const review = useReviewCount(!!me && !onboarding)
  const link = (i: Item) => (
    <NavLink key={i.to} to={i.to} end={i.to === '/'} className={side}>
      <Icon name={i.icon} />
      {i.label}
      {i.to === '/review' && !!review && (
        <span className="ml-auto rounded-full bg-brand-soft px-2 text-xs font-semibold text-brand">
          <span className="sr-only">, </span>
          {review}
        </span>
      )}
    </NavLink>
  )
  return (
    <div className="min-h-screen md:grid md:grid-cols-[224px_minmax(0,1fr)]">
      <aside className="sticky top-0 hidden h-screen flex-col gap-0.5 border-r border-border bg-surface px-3 py-5 md:flex">
        <div className="px-2.5 pb-[18px] pt-1">
          <Wordmark />
        </div>
        <nav aria-label="Main" className="flex flex-col gap-0.5">
          {MAIN.map(link)}
          <Group title="Work" />
          {WORK.map(link)}
        </nav>
        <nav aria-label="Account" className="mt-auto flex flex-col gap-0.5">
          {link({ to: '/household', label: 'Household', icon: 'users' })}
          {link({ to: '/profile', label: 'Profile', icon: 'user' })}
          {me?.isAdmin && link({ to: '/admin', label: 'Admin', icon: 'cog' })}
          <ThemeToggle withLabel />
        </nav>
      </aside>

      <div className="flex min-w-0 flex-col pb-[calc(64px+env(safe-area-inset-bottom))] md:pb-0">
        <header className="flex items-center justify-between border-b border-border bg-surface px-4 py-3 md:hidden">
          <Wordmark compact />
          <nav aria-label="Secondary" className="flex gap-1">
            {[
              ...WORK,
              { to: '/household', label: 'Household', icon: 'users' as const },
              { to: '/profile', label: 'Profile', icon: 'user' as const },
              ...(me?.isAdmin ? [{ to: '/admin', label: 'Admin', icon: 'cog' as const }] : []),
            ].map((i) => (
              <NavLink
                key={i.to}
                to={i.to}
                aria-label={
                  i.to === '/review' && review ? `${i.label}, ${review} waiting` : i.label
                }
                className={({ isActive }) =>
                  `relative grid size-10 place-items-center rounded-md ${isActive ? 'bg-brand-soft text-brand' : 'text-ink-muted'}`
                }
              >
                <Icon name={i.icon} />
                {i.to === '/review' && !!review && (
                  <span
                    aria-hidden="true"
                    className="absolute right-1.5 top-1.5 size-2 rounded-full bg-brand"
                  />
                )}
              </NavLink>
            ))}
            <ThemeToggle />
          </nav>
        </header>
        <main className="mx-auto w-full max-w-5xl flex-1 px-4 py-6 md:px-8 md:py-8">
          {/* Pages mount only once we know who is signed in and that they have a household:
              otherwise each would fire its queries and collect 401/403s first. */}
          {!me ? (
            <Loading query={meQuery} />
          ) : onboarding ? (
            <Onboarding me={onboarding} />
          ) : (
            <Outlet />
          )}
        </main>
      </div>

      <nav
        aria-label="Main"
        className="fixed inset-x-0 bottom-0 z-10 flex border-t border-border bg-surface pb-[env(safe-area-inset-bottom)] md:hidden"
      >
        {MAIN.map((i) => (
          <NavLink key={i.to} to={i.to} end={i.to === '/'} className={tab}>
            <Icon name={i.icon} />
            {i.label}
          </NavLink>
        ))}
      </nav>
    </div>
  )
}
