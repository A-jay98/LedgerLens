import { NavLink, Outlet } from 'react-router'

export type Tab = { to: string; label: string }

export const SPENDING_TABS: Tab[] = [
  { to: '/flow', label: 'Flow' },
  { to: '/trends', label: 'Trends' },
  { to: '/transactions', label: 'Transactions' },
]
export const PLAN_TABS: Tab[] = [
  { to: '/bills', label: 'Bills' },
  { to: '/goals', label: 'Goals' },
]

/**
 * The second level of a main section: its pages stay at their own URLs, this only puts a tab
 * bar above them so Spending and Plan each read as one place.
 */
function Tabs({ label, tabs }: { label: string; tabs: Tab[] }) {
  return (
    <>
      <nav
        aria-label={label}
        className="mb-5 inline-flex rounded-md border border-border bg-surface-2 p-0.5"
      >
        {tabs.map((t) => (
          <NavLink
            key={t.to}
            to={t.to}
            className={({ isActive }) =>
              `inline-flex h-9 items-center rounded-sm px-4 text-sm font-medium no-underline ${
                isActive
                  ? 'bg-surface text-ink ring-1 ring-border-strong'
                  : 'text-ink-muted hover:text-ink'
              }`
            }
          >
            {t.label}
          </NavLink>
        ))}
      </nav>
      <Outlet />
    </>
  )
}

export const SpendingLayout = () => <Tabs label="Spending" tabs={SPENDING_TABS} />
export const PlanLayout = () => <Tabs label="Plan" tabs={PLAN_TABS} />
