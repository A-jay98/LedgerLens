import { NavLink, Outlet } from 'react-router'
import { EmptyState } from '../components/EmptyState'
import { useMe } from '../session'

/** Guards everything under /admin. The server still enforces admin on every API route. */
export function AdminGuard() {
  const { data: me, isPending, isError } = useMe()
  if (isPending) return <p className="text-sm text-ink-muted">Loading…</p>
  if (isError)
    return (
      <EmptyState icon="alert" title="Can't check your access">
        Your session could not be loaded. Try again shortly.
      </EmptyState>
    )
  if (!me.isAdmin)
    return (
      <EmptyState icon="key" title="Admins only">
        Your account is not in the admin group.
      </EmptyState>
    )
  return <Outlet />
}

const TABS = [
  { to: '/admin', label: 'Overview', end: true },
  { to: '/admin/logs', label: 'Logs' },
  { to: '/admin/jobs', label: 'Jobs' },
  { to: '/admin/settings', label: 'Settings' },
  { to: '/admin/users', label: 'Users' },
  { to: '/admin/audit', label: 'Audit' },
  { to: '/admin/access', label: 'Access' },
  { to: '/admin/llm', label: 'LLM' },
  { to: '/admin/telemetry', label: 'Telemetry' },
]

/** Admin area chrome: a tab bar over the page. Separate from the user's own Profile. */
export function AdminLayout() {
  return (
    <>
      <nav aria-label="Admin" className="mb-6 flex gap-1 overflow-x-auto border-b border-border">
        {TABS.map((t) => (
          <NavLink
            key={t.to}
            to={t.to}
            end={t.end}
            className={({ isActive }) =>
              `whitespace-nowrap border-b-2 px-3 py-2 text-sm font-medium no-underline ${
                isActive
                  ? 'border-brand text-brand'
                  : 'border-transparent text-ink-muted hover:text-ink'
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
