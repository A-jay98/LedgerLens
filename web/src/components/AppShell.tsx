import { useState } from 'react'
import { Link, Outlet, useLocation } from 'react-router'
import { Onboarding } from '../routes/Onboarding'
import { useReviewCount } from '../routes/transactions/useReviewCount'
import { useMe } from '../session'
import { AccountMenu } from './AccountMenu'
import { AddSheet } from './AddSheet'
import { Icon, type IconName } from './Icon'
import { Wordmark } from './Logo'
import { PLAN_TABS, SPENDING_TABS } from './SectionTabs'
import { Loading } from './ui'

type Item = { to: string; label: string; icon: IconName; group?: string[] }

// Spending and Plan are sections: they stay highlighted on any of their pages, and their
// links go to the first one.
const HOME: Item = { to: '/', label: 'Home', icon: 'home' }
const SPENDING: Item = {
  to: '/spending',
  label: 'Spending',
  icon: 'flow',
  group: SPENDING_TABS.map((t) => t.to),
}
const PLAN: Item = { to: '/plan', label: 'Plan', icon: 'cal', group: PLAN_TABS.map((t) => t.to) }

const active = (i: Item, pathname: string) =>
  i.to === '/'
    ? pathname === '/'
    : pathname === i.to || !!i.group?.some((g) => pathname === g || pathname.startsWith(`${g}/`))

const cls = (on: boolean, base: string, onCls: string, offCls: string) =>
  `${base} ${on ? onCls : offCls}`

const sideCls = (on: boolean) =>
  cls(
    on,
    'flex h-11 items-center gap-3 rounded-md px-3 font-medium no-underline hover:bg-surface-2',
    'bg-brand-soft text-brand',
    'text-ink-muted hover:text-ink',
  )
const tabCls = (on: boolean) =>
  cls(
    on,
    'flex flex-1 flex-col items-center justify-center gap-0.5 py-2 text-[11px] font-medium no-underline',
    'text-brand',
    'text-ink-muted',
  )

const addBtn =
  'inline-flex items-center justify-center gap-2 rounded-md bg-brand font-semibold text-on-brand'

export function AppShell() {
  const meQuery = useMe()
  const me = meQuery.data
  const { pathname } = useLocation()
  const [addOpen, setAddOpen] = useState(false)
  const [menuOpen, setMenuOpen] = useState(false)
  // The admin area works before a household exists: it is how one gets set up and run.
  const onboarding =
    me && me.onboarding !== 'none' && !(me.isAdmin && pathname.startsWith('/admin')) ? me : null
  const review = useReviewCount(!!me && !onboarding)
  const ready = !!me && !onboarding
  const link = (i: Item) => (
    <Link
      key={i.to}
      to={i.to}
      aria-current={active(i, pathname) ? 'page' : undefined}
      className={sideCls(active(i, pathname))}
    >
      <Icon name={i.icon} />
      {i.label}
    </Link>
  )
  const tabLink = (i: Item) => (
    <Link
      key={i.to}
      to={i.to}
      aria-current={active(i, pathname) ? 'page' : undefined}
      className={tabCls(active(i, pathname))}
    >
      <Icon name={i.icon} />
      {i.label}
    </Link>
  )
  const accountBtn = (
    <button
      type="button"
      aria-label="Settings"
      onClick={() => setMenuOpen(true)}
      className="grid size-10 place-items-center rounded-md text-ink-muted hover:bg-surface-2"
    >
      <Icon name="user" />
    </button>
  )
  return (
    <div className="min-h-screen md:grid md:grid-cols-[224px_minmax(0,1fr)]">
      <aside className="sticky top-0 hidden h-screen flex-col gap-0.5 border-r border-border bg-surface px-3 py-5 md:flex">
        <div className="px-2.5 pb-[18px] pt-1">
          <Wordmark />
        </div>
        {ready && (
          <button
            type="button"
            onClick={() => setAddOpen(true)}
            className={`${addBtn} mb-3 h-11 w-full`}
          >
            <Icon name="plus" />
            Add
          </button>
        )}
        <nav aria-label="Main" className="flex flex-col gap-0.5">
          {[HOME, SPENDING, PLAN].map(link)}
        </nav>
        <div className="mt-auto">
          <button
            type="button"
            onClick={() => setMenuOpen(true)}
            className="flex h-11 w-full items-center gap-3 rounded-md px-3 font-medium text-ink-muted hover:bg-surface-2 hover:text-ink"
          >
            <Icon name="user" />
            Settings
          </button>
        </div>
      </aside>

      <div className="flex min-w-0 flex-col pb-[calc(64px+env(safe-area-inset-bottom))] md:pb-0">
        <header className="flex items-center justify-between border-b border-border bg-surface px-4 py-2 md:hidden">
          <Wordmark compact />
          {accountBtn}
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
        className="fixed inset-x-0 bottom-0 z-10 flex items-center border-t border-border bg-surface pb-[env(safe-area-inset-bottom)] md:hidden"
      >
        {tabLink(HOME)}
        {tabLink(SPENDING)}
        <div className="flex flex-1 justify-center">
          {ready && (
            <button
              type="button"
              aria-label="Add"
              onClick={() => setAddOpen(true)}
              className={`${addBtn} -mt-5 size-14 rounded-full shadow-[var(--shadow-pop)]`}
            >
              <Icon name="plus" className="size-6" />
            </button>
          )}
        </div>
        {tabLink(PLAN)}
      </nav>

      {ready && (
        <AddSheet open={addOpen} onClose={() => setAddOpen(false)} reviewCount={review ?? 0} />
      )}
      {me && (
        <AccountMenu open={menuOpen} onClose={() => setMenuOpen(false)} isAdmin={!!me.isAdmin} />
      )}
    </div>
  )
}
