import { Outlet } from 'react-router'
import { EmptyState, PageHeader } from '../components/EmptyState'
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

export function AdminHome() {
  return (
    <>
      <PageHeader title="Admin" />
      <EmptyState icon="cog" title="Nothing to administer yet">
        Overview, logs, jobs, settings and updates arrive in the admin panel.
      </EmptyState>
    </>
  )
}
